"""Run the built review UI against the authenticated Go/Python fixture server."""

from hashlib import file_digest, sha256
import json
import os
import re
from subprocess import check_output
from pathlib import Path
import sys
from time import perf_counter
from zipfile import ZipFile

from playwright.sync_api import expect, sync_playwright


def main() -> None:
    url, root_path, revision_id, comic_id, fixed_base, fixed_candidate, long_book_id, publisher_id, promote, build = sys.argv[1:]
    root = Path(root_path)
    inventory = json.loads((root / "studio-intake-fixtures.json").read_bytes())
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(channel="chrome")
        public = browser.new_page(
            viewport={"width": 390, "height": 844}, locale="en-US", service_workers="block"
        )
        public.goto(url)
        expect(public.get_by_role("alert")).to_contain_text("Sign in with access")
        attempts = []

        def fixture_mfa(route):
            payload = route.request.post_data_json
            attempts.append(payload)
            if len(attempts) == 1:
                route.fulfill(status=200, json={"mfa_challenge": "isolated-browser-challenge"})
            else:
                route.fulfill(status=401)

        public.route("**/api/session", fixture_mfa)
        public.get_by_role("textbox", name="Email", exact=True).fill("reviewer@example.test")
        public.get_by_label("Password", exact=True).fill("isolated-password")
        public.get_by_role("button", name="Sign in", exact=True).click()
        public.get_by_label("Verification code", exact=True).fill("123456")
        public.get_by_role("button", name="Verify and sign in", exact=True).click()
        expect(public.get_by_text("Sign-in was declined.", exact=False)).to_be_visible()
        assert len(attempts) == 2 and attempts[1]["mfa_challenge"] == "isolated-browser-challenge"
        assert attempts[1]["totp_code"] == "123456"
        public.close()

        page = browser.new_page(
            viewport={"width": 390, "height": 844}, locale="en-US",
            extra_http_headers={"X-Vrooli-Local-Session": "isolated-review-fixture"},
        )
        page.context.grant_permissions(["clipboard-read", "clipboard-write"])
        page.goto(url)
        selector = page.get_by_role("combobox", name="Edition", exact=True)
        default_edition = next(item for item in inventory["fixtures"] if item["kind"] == "editable")
        expect(selector).to_have_value(default_edition["manifest_sha256"])
        expect(selector.locator("option:checked")).to_contain_text("A Season We Can Hold · 0.7.5 · Current")
        fixed = next(item for item in inventory["fixtures"] if item["kind"] == "fixed-layout")
        page.goto(f'{url}?edition={fixed["manifest_sha256"]}&page=22')
        expect(selector).to_have_value(fixed["manifest_sha256"])
        expect(page.get_by_role("combobox", name="Page", exact=True)).to_have_value("22")
        page.get_by_role("button", name="Copy review link", exact=True).click()
        expect(page.get_by_text("Review link copied", exact=True)).to_be_visible()
        link = page.evaluate("navigator.clipboard.readText()")
        assert link == f'{url}/?edition={fixed["manifest_sha256"]}&page=22'
        page.goto(link)
        expect(selector).to_have_value(fixed["manifest_sha256"])
        expect(page.get_by_role("combobox", name="Page", exact=True)).to_have_value("22")
        page.goto(f'{url}?edition={fixed["manifest_sha256"]}&page=999')
        expect(page.get_by_role("combobox", name="Page", exact=True)).to_have_value("1")
        page.goto(url)
        expect(selector).to_have_value(default_edition["manifest_sha256"])
        if revision_id:
            selector.select_option(revision_id)
            expect(selector.locator("option:checked")).not_to_contain_text("Current")
            changes = page.get_by_role("region", name="Changed logical pages")
            expect(changes.get_by_role("listitem")).to_have_count(1)
            base_id = default_edition["manifest_sha256"]
            expect(changes.get_by_role("link", name="Open base proof for page 3")).to_have_attribute(
                "href", re.compile(rf"/api/editions/{base_id}/proof/pdf\?view=inline#page=3$")
            )
            changes.get_by_text("Compare wording", exact=True).click()
            expect(changes.get_by_text("Choose one small moment you want to make time for this season.")).to_be_visible()
            changes.get_by_role("button", name="Page 3", exact=True).click()
            expect(page.get_by_role("combobox", name="Page", exact=True)).to_have_value("3")
            expect(page.get_by_role("link", name="Open proof")).to_have_attribute(
                "href", re.compile(rf"/api/editions/{revision_id}/proof/pdf\?view=inline#page=3$")
            )
            page.get_by_role("button", name="Open base edition", exact=False).click()
            expect(selector).to_have_value(default_edition["manifest_sha256"])
            expect(selector.locator("option:checked")).to_contain_text("Current")
            expect(page.get_by_role("button", name="Open base edition", exact=False)).to_have_count(0)
            print("Chrome opened the exact selected base edition from its retained revision.")
        for fixture in inventory["fixtures"]:
            edition = fixture["manifest_sha256"]
            editable = fixture["kind"] == "editable"
            number = 1 if editable else 22
            page.get_by_role("combobox", name="Edition", exact=True).select_option(edition)
            page.get_by_role("combobox", name="Page", exact=True).select_option(str(number))
            if editable:
                page.get_by_role("combobox", name="Block", exact=True).select_option(
                    "frontmatter/sheet-001/block-01"
                )
            proof_href = page.get_by_role("link", name="Open proof").get_attribute("href")
            assert proof_href and proof_href.endswith(f"/proof/pdf?view=inline#page={number}")

            note = f"Browser note on {fixture['kind']} page {number}."
            notes_url = f"{url}/api/editions/{edition}/notes"
            page.get_by_role("textbox", name="Note", exact=True).fill(note)
            with page.expect_response(lambda response: response.url == notes_url and response.request.method == "POST") as saved:
                page.get_by_role("button", name="Save note").click()
            assert saved.value.ok, f"Note save returned HTTP {saved.value.status}"
            note_id = saved.value.json()["id"]
            expect(page.get_by_text(note, exact=True)).to_be_visible()
            with page.expect_response(lambda response: response.url == notes_url and response.request.method == "GET") as history:
                page.goto(f"{url}/?edition={edition}&page={number}")
            assert history.value.ok, f"Edition history returned HTTP {history.value.status}"
            assert any(item["id"] == note_id and item["text"] == note for item in history.value.json())
            expect(selector).to_have_value(edition)
            expect(page.get_by_text(note, exact=True)).to_be_visible()

            manifest = json.loads((root / fixture["manifest"]).read_bytes())
            files = manifest["files" if editable else "files_sha256"]
            stem = "interior" if editable else "read-aloud-review"
            for extension in ("pdf", "epub"):
                with page.expect_download() as pending:
                    page.get_by_role("link", name=f"Download {extension.upper()}").click()
                with pending.value.path().open("rb") as stream:
                    assert file_digest(stream, "sha256").hexdigest() == files[f"{stem}.{extension}"]
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        if publisher_id:
            selector.select_option(publisher_id)
            expect(selector).to_have_value(publisher_id)
            manifest = Path(os.environ["BOOK_STUDIO_PUBLISHER_MANIFEST"])
            document = json.loads(manifest.read_bytes())
            files = document.get("files", document.get("files_sha256"))
            with page.expect_download() as pending:
                page.get_by_role("link", name="Download publisher EPUB", exact=True).click()
            with pending.value.path().open("rb") as stream:
                assert file_digest(stream, "sha256").hexdigest() == files["publisher.epub"]
            if {"reader-sample.pdf", "reader-sample-receipt.json"} <= files.keys():
                with page.expect_download() as sample:
                    page.get_by_role("link", name="Download reader sample", exact=True).click()
                with sample.value.path().open("rb") as stream:
                    assert file_digest(stream, "sha256").hexdigest() == files["reader-sample.pdf"]
                print("Chrome downloaded the exact verified reader sample at 390 pixels.")
            if "publisher-listing.md" in files:
                with page.expect_download() as listing:
                    page.get_by_role("link", name="Download listing draft", exact=True).click()
                with listing.value.path().open("rb") as stream:
                    assert file_digest(stream, "sha256").hexdigest() == files["publisher-listing.md"]
                with page.expect_download() as bundled:
                    page.get_by_role("link", name="Download publisher packet", exact=True).click()
                with ZipFile(bundled.value.path()) as packet:
                    data = json.loads(packet.read("manifest.json"))
                    assert data["edition_id"] == publisher_id
                    pdf_name = next(name for name in ("interior.pdf", "read-aloud-review.pdf", "issue-print.pdf")
                                    if name in files)
                    expected = {"print-interior.pdf": files[pdf_name], "publisher.epub": files["publisher.epub"],
                                "listing-draft.md": files["publisher-listing.md"],
                                "epubcheck.txt": files["publisher-epubcheck.txt"]}
                    for member, source, receipt in (
                        ("print-cover.pdf", "press-cover.pdf", "press-cover-receipt.json"),
                        ("reader-sample.pdf", "reader-sample.pdf", "reader-sample-receipt.json"),
                    ):
                        if source in files and receipt in files:
                            expected[member] = files[source]
                            expected[receipt] = files[receipt]
                    assert data["files_sha256"] == expected
                    assert all(sha256(packet.read(name)).hexdigest() == digest for name, digest in expected.items())
                if trusted := os.environ.get("BOOK_STUDIO_PUBLISHER_ARCHIVE"):
                    assert sha256(bundled.value.path().read_bytes()).digest() == sha256(Path(trusted).read_bytes()).digest()
                print("Chrome downloaded the publisher packet with the exact retained member hashes.")
            print("Chrome downloaded the exact publisher EPUB from its labeled proof link.")
            if "source.json" in files:
                source = json.loads((manifest.parent / "source.json").read_bytes())
                projected = {
                    f"chapter-{chapter_number}/section-{section_number}"
                    for chapter_number, chapter in enumerate(source.get("chapters", []), 1)
                    for section_number, section in enumerate(chapter.get("sections", []), 1)
                    if section.get("type") == "paragraph" and section.get("epub_text")
                }
                if projected:
                    response = page.request.get(f"{url}/api/editions/{publisher_id}/anchors")
                    assert response.ok
                    anchor, block = next(
                        (anchor["page"], block["id"]) for anchor in response.json()
                        for block in anchor["blocks"] if block["id"] in projected
                    )
                    page.get_by_role("combobox", name="Page", exact=True).select_option(str(anchor))
                    page.get_by_role("combobox", name="Block", exact=True).select_option(block)
                    note = "Check the replacement scope for this paragraph."
                    page.get_by_role("textbox", name="Note", exact=True).fill(note)
                    page.get_by_role("button", name="Save note").click()
                    editor = page.get_by_role("listitem").filter(has_text=note)
                    editor.get_by_text("Draft a replacement", exact=True).click()
                    expect(editor.get_by_role("textbox", name="Replacement text", exact=True)).to_have_accessible_description(
                        "This paragraph has separate EPUB wording. The replacement applies to the print proof."
                    )
                    print(f"Chrome verified the print-only revision hint on {block}.")
        if print_page_manifest := os.environ.get("BOOK_STUDIO_PRINT_PAGE_MANIFEST"):
            manifest = Path(print_page_manifest)
            edition = sha256(manifest.read_bytes()).hexdigest()
            mapping = json.loads((manifest.parent / "pdf-page-map.json").read_bytes())
            block = next(item for item in mapping["block_anchors"]
                         if item["block_id"] == "chapter-1/section-2")
            logical = block["logical_page"]
            physical = 4
            assert logical == 3 and physical in block["pdf_pages"]
            page.goto(f"{url}/?edition={edition}&page={logical}&print_page={physical}")
            print_pages = page.get_by_role("combobox", name="Print page", exact=True)
            expect(print_pages).to_have_value(str(physical))
            expect(print_pages.locator("option")).to_have_count(2)
            proof = page.get_by_role("link", name="Open proof", exact=True)
            expect(proof).to_have_attribute("href", re.compile(r"/proof/pdf\?view=inline#page=4$"))
            page.get_by_role("button", name="Copy review link", exact=True).click()
            expect(page.get_by_text("Review link copied", exact=True)).to_be_visible()
            assert page.evaluate("navigator.clipboard.readText()").endswith("&page=3&print_page=4")
            print_pages.select_option("3")
            expect(proof).to_have_attribute("href", re.compile(r"/proof/pdf\?view=inline#page=3$"))
            print("Chrome opened and copied the exact workbook worked-table link on print page 4.")
        if long_book_id:
            fixture = Path(os.environ["BOOK_STUDIO_LONG_BOOK_MANIFEST"])
            files = json.loads(fixture.read_bytes())["files"]
            start = perf_counter()
            page.goto(f"{url}?edition={long_book_id}&page=1")
            expect(selector).to_have_value(long_book_id)
            pages = page.get_by_role("combobox", name="Page", exact=True)
            expect(pages.locator("option")).to_have_count(100)
            open_ms = round((perf_counter() - start) * 1000)
            times = []
            for number in (100, 50, 1, 100):
                start = perf_counter()
                pages.select_option(str(number))
                expect(pages).to_have_value(str(number))
                times.append(round((perf_counter() - start) * 1000))
            start = perf_counter()
            with page.expect_download() as pending:
                page.get_by_role("link", name="Download PDF").click()
            with pending.value.path().open("rb") as stream:
                assert file_digest(stream, "sha256").hexdigest() == files["interior.pdf"]
            download_ms = round((perf_counter() - start) * 1000)
            mapped_jumps = []
            if "pdf-page-map.json" in files:
                mapping = json.loads((fixture.parent / "pdf-page-map.json").read_bytes())
                mapped = [row for row in mapping["logical_pages"] if row["physical_pages"]]
                if len(mapped) == len(mapping["logical_pages"]):
                    checkpoints = (mapped[0], mapped[22], mapped[50], mapped[-1])
                else:
                    checkpoints = (mapped[0], mapped[-1])
                for row in checkpoints:
                    logical, physical = row["logical_page"], row["physical_pages"][0]
                    pages.select_option(str(logical))
                    expect(page.get_by_role("link", name="Open proof")).to_have_attribute(
                        "href", re.compile(rf"/api/editions/{long_book_id}/proof/pdf\?view=inline#page={physical}$")
                    )
                    mapped_jumps.append([logical, physical])
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
            print("Long illustrated fixture replay: " + json.dumps({
                "browser": browser.version, "viewport": [390, 844],
                "edition_id": long_book_id, "logical_pages": 100,
                "open_to_page_controls_ms": open_ms, "navigation_ms": times,
                "download_and_hash_ms": download_ms, "device": "desktop Chrome", "mapped_jumps": mapped_jumps,
            }))
        if fixed_candidate:
            selector.select_option(fixed_candidate)
            changes = page.get_by_role("region", name="Changed logical pages")
            expect(changes.get_by_role("listitem")).to_have_count(1)
            expect(changes.get_by_role("link", name="Open base proof for page 7")).to_have_attribute(
                "href", re.compile(rf"/api/editions/{fixed_base}/proof/pdf\?view=inline#page=7$")
            )
            changes.get_by_text("Compare wording", exact=True).click()
            expect(changes.get_by_text("Something was knocking from the other side.")).to_be_visible()
            expect(changes.get_by_text("Bea leaned closer.")).to_be_visible()
            changes.get_by_role("button", name="Page 7", exact=True).click()
            expect(page.get_by_role("combobox", name="Page", exact=True)).to_have_value("7")
            expect(page.get_by_role("link", name="Open proof")).to_have_attribute(
                "href", re.compile(rf"/api/editions/{fixed_candidate}/proof/pdf\?view=inline#page=7$")
            )
            page.get_by_role("button", name="Open base edition", exact=False).click()
            expect(selector).to_have_value(fixed_base)
            print("Chrome compared the exact fixed-layout base and candidate on page 7.")
        if comic_id:
            comic_manifest = Path(os.environ["BOOK_STUDIO_COMIC_MANIFEST"])
            panel_id = "story-6/panel-3"
            print_page = json.loads(comic_manifest.read_text())["anchors"][panel_id]["page"]
            selector.select_option(comic_id)
            page.get_by_role("combobox", name="Page", exact=True).select_option(str(print_page))
            expect(page.get_by_role("link", name="Open proof")).to_have_attribute(
                "href", re.compile(rf"/api/editions/{comic_id}/proof/pdf\?view=inline#page={print_page}$")
            )
            page.get_by_role("combobox", name="Panel", exact=True).select_option(panel_id)
            note = "Check lettering beside the falling drop."
            page.get_by_role("textbox", name="Note", exact=True).fill(note)
            page.get_by_role("button", name="Save note").click()
            expect(page.get_by_role("listitem").filter(has_text=note)).to_contain_text(f"Page {print_page} · Panel 3")
            page.reload()
            selector.select_option(comic_id)
            expect(page.get_by_text(note, exact=True)).to_be_visible()
            selector.select_option(default_edition["manifest_sha256"])
            expect(page.get_by_text(note, exact=True)).to_have_count(0)
            print(f"Chrome saved and reopened the note at comic {panel_id}, physical page {print_page}.")
        if promote == "true":
            selector.select_option(default_edition["manifest_sha256"])
            original_note = page.get_by_role("listitem").filter(has_text="Make the opening instruction more direct.")
            original_note.get_by_text("Draft a replacement", exact=True).click()
            text = "Choose one event you want to protect this week."
            original_note.get_by_label("Replacement text").fill(text)
            with page.expect_download() as pending:
                original_note.get_by_role("button", name="Download manuscript draft").click()
            draft = json.loads(pending.value.path().read_bytes())
            assert draft["edition_id"] == default_edition["manifest_sha256"]
            assert draft["source_anchor"] == "chapter-1/section-1"
            assert draft["manuscript"]["chapters"][0]["sections"][0]["text"] == text
            candidate = revision_id
            if build == "true":
                original_note.get_by_label("Revision version").fill("0.7.9")
                with page.expect_response("**/notes/*/build", timeout=30000) as pending_build:
                    original_note.get_by_role("button", name="Build revision proof").click()
                response = pending_build.value
                assert response.status == 201, response.text()
                candidate = response.json()["edition_id"]
                expect(selector).to_have_value(candidate)
                expect(selector.locator("option:checked")).to_contain_text("0.7.9")
                expect(selector.locator("option:checked")).not_to_contain_text("Current")
                expect(selector.locator(f'option[value="{default_edition["manifest_sha256"]}"]')).to_contain_text("Current")
                base_id = default_edition["manifest_sha256"]
                base_source = (root / default_edition["manifest"]).with_name("source.json")
                before = json.loads(base_source.read_bytes())["chapters"][0]["sections"][0]["text"]
                changes = page.get_by_role("region", name="Changed logical pages")
                expect(changes.get_by_role("listitem")).to_have_count(1)
                changes.get_by_text("Compare wording", exact=True).click()
                expect(changes.get_by_text(before, exact=True)).to_be_visible()
                expect(changes.get_by_text(text, exact=True)).to_be_visible()
                expect(changes.get_by_role("link", name="Open base proof for page 3")).to_have_attribute(
                    "href", re.compile(rf"/api/editions/{base_id}/proof/pdf\?view=inline#page=3$")
                )
                changes.get_by_role("button", name="Page 3", exact=True).click()
                expect(page.get_by_role("link", name="Open proof")).to_have_attribute(
                    "href", re.compile(rf"/api/editions/{candidate}/proof/pdf\?view=inline#page=3$")
                )
                for format in ("PDF", "EPUB"):
                    with page.expect_download() as pending_proof:
                        page.get_by_role("link", name=f"Download {format}").click()
                    proof_path = pending_proof.value.path()
                    if format == "PDF":
                        proof_text = check_output(["pdftotext", str(proof_path), "-"], text=True)
                    else:
                        with ZipFile(proof_path) as archive:
                            proof_text = " ".join(
                                archive.read(name).decode("utf-8")
                                for name in archive.namelist()
                                if name.endswith(".xhtml")
                            )
                    normalized_text = " ".join(proof_text.split())
                    assert text in normalized_text, format
                    assert before not in normalized_text, format
                print("Chrome verified the fresh wording comparison, both exact page links, and both downloaded proofs.")
            else:
                expect(original_note.get_by_text("The proof renderer is unavailable.", exact=True)).to_be_visible()
                expect(original_note.get_by_role("button", name="Build revision proof")).to_have_count(0)
            selector.select_option(candidate)
            action = page.get_by_role("button", name="Set as current", exact=True)
            action.click()
            page.get_by_role("button", name="Cancel", exact=True).click()
            expect(selector.locator("option:checked")).not_to_contain_text("Current")
            action.click()
            page.get_by_role("button", name="Confirm selection", exact=True).click()
            expect(selector.locator("option:checked")).to_contain_text("Current")
            page.reload()
            expect(selector).to_have_value(candidate)
            expect(selector.locator("option:checked")).to_contain_text("Current")
            print("Chrome confirmed planner revision promotion and reopened the selected proof after reload.")
            if build == "true":
                stale = page.request.post(
                    f"{url}/api/editions/{revision_id}/promote",
                    data={"base_edition_id": default_edition["manifest_sha256"]},
                )
                assert stale.status == 422, stale.text()
                page.reload()
                expect(selector).to_have_value(candidate)
                expect(selector.locator("option:checked")).to_contain_text("Current")
                print("A competing promotion against the stale base was rejected and the winning revision stayed current.")
        browser.close()
    print("Chrome at 390 px passed anonymous denial, both edition notes and all four exact downloads.")


if __name__ == "__main__":
    main()
