#!/usr/bin/env python3
"""Exercise the classic landing page and classic operator surfaces through the
isolated production browser fixture."""
from pathlib import Path
import json
import os
import re
import subprocess
import tempfile
import time

from playwright.sync_api import expect, sync_playwright


def hold_loading(page, pattern):
    """Pause one matching request so the real loading state can be observed."""
    held = []

    def handler(route):
        if not held:
            held.append(route)
        else:
            route.continue_()

    page.route(pattern, handler)
    return held, handler


def release_loading(page, pattern, handler, held):
    deadline = time.time() + 5
    while not held and time.time() < deadline:
        page.wait_for_timeout(50)
    if not held:
        raise RuntimeError(f"No request captured for {pattern}")
    for route in held:
        route.continue_()
    page.unroute(pattern, handler)


def check_operator_surfaces(browser, base, temp):
    requests = []
    errors = []
    page = browser.new_page(locale="en-US")
    page.set_default_timeout(10000)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("request", lambda request: requests.append(request))
    try:
        # Variation Board: empty state and inline reasons on disabled controls.
        page.goto(base + "/variation")
        expect(page.get_by_test_id("page-variation")).to_be_visible()
        expect(page.get_by_role("heading", name="Variation Board")).to_be_visible()
        generate = page.get_by_role("button", name="Generate", exact=True)
        subject = page.get_by_test_id("variation-subject")
        expect(generate).to_be_disabled()
        expect(generate).to_have_attribute(
            "title", "Enter a subject before generating"
        )
        expect(page.get_by_text("Enter a subject before generating").last).to_be_visible()
        reroll = page.get_by_role("button", name="None of these — reroll")
        expect(reroll).to_be_disabled()
        expect(reroll).to_have_attribute("title", "Generate a round before rerolling")
        expect(
            page.get_by_text("Disabled until a candidate set exists.").last
        ).to_be_visible()
        expect(page.get_by_text("No candidate set yet")).to_be_visible()
        expect(page.get_by_text("Generate candidates")).to_be_visible()
        expect(page.get_by_role("button", name="Generate candidates")).to_be_disabled()

        # Missing profile reason (including whitespace-only profile).
        profile = page.get_by_label("Profile")
        profile.fill("   ")
        subject.fill("A quiet ferry crossing")
        expect(generate).to_be_disabled()
        expect(generate).to_have_attribute(
            "title", "Enter a profile before generating"
        )
        expect(page.get_by_text("Enter a profile before generating").last).to_be_visible()
        profile.fill("prose-studio/human-voice")

        # Real loading state from the production generate endpoint.
        pattern = "**/api/v1/prose/generate"
        held, handler = hold_loading(page, pattern)
        generate.click()
        expect(page.get_by_role("status").filter(
            has_text="Generating a measured candidate set…"
        ).first).to_be_visible()
        expect(generate).to_be_disabled()
        expect(generate).to_have_attribute(
            "title", "Generating a measured candidate set…"
        )
        release_loading(page, pattern, handler, held)
        expect(page.locator('[aria-label^="Candidate"]').first).to_be_visible()
        expect(page.get_by_role("button", name="None of these — reroll")).to_be_enabled()

        # Real error state from the production endpoint.
        page.unroute(pattern)
        page.route(
            pattern,
            lambda route: route.fulfill(
                status=503,
                content_type="application/json",
                body=json.dumps({"error": "generation fixture unavailable"}),
            ),
        )
        page.goto(base + "/variation")
        subject = page.get_by_test_id("variation-subject")
        subject.fill("A subject that will fail")
        page.get_by_role("button", name="Generate", exact=True).click()
        alert = page.get_by_role("alert")
        expect(alert).to_be_visible()
        expect(alert).to_contain_text("generation fixture unavailable")
        page.unroute(pattern)

        # Create a disposable local-only profile with two slots so the real API
        # returns a measured candidate set and negative reroll can be observed.
        proof_root = Path(temp) / "declarations"
        decl_dir = proof_root / ".vrooli" / "prose-studio"
        decl_dir.mkdir(parents=True, exist_ok=True)
        profile_key = "classic-proof/multi"
        (decl_dir / "multi-profile.json").write_text(
            json.dumps(
                {
                    "schema_version": "1",
                    "kind": "profile",
                    "key": profile_key,
                    "created_by": "classic-proof",
                    "record": {
                        "gateway_role": "write.default",
                        "locality": "local_only",
                        "privacy_class": "INTERNAL",
                        "selection_policy": "take_first",
                        "sampler": {
                            "kind": "direct",
                            "k": 2,
                            "temperature_stance": "role_default",
                            "max_output_tokens": 1024,
                        },
                        "budget": {
                            "max_output_tokens": 1024,
                            "max_session_cost_micros": 1000000,
                        },
                        "context_policy": {
                            "full_text_token_budget": 4096,
                            "summarize_beyond": 4096,
                            "always_full_previous": True,
                        },
                        "composition": {
                            "section_count": 1,
                            "min_sections": 1,
                            "max_sections": 1,
                            "target_section_words": 90,
                            "section_word_tolerance": 0.95,
                            "section_format": "paragraph",
                            "max_repair_rounds": 0,
                        },
                    },
                }
            )
        )
        seeded = page.request.post(
            base + "/api/v1/prose/declarations/validate",
            data={"root": str(proof_root)},
        )
        if not seeded.ok:
            raise RuntimeError("Could not index disposable profile:\n" + seeded.text())

        # Real generation: emission order, no per-card scores, one set diversity
        # number with its named basis, and a real none-of-these reroll.
        page.goto(base + "/variation")
        page.get_by_label("Profile").fill(profile_key)
        page.get_by_test_id("variation-subject").fill("A quiet ferry crossing")
        with page.expect_response(
            lambda r: r.url.endswith("/api/v1/prose/generate") and r.request.method == "POST"
        ) as pending:
            page.get_by_role("button", name="Generate", exact=True).click()
        generated = pending.value
        assert generated.ok, generated.text()
        generated_json = generated.json()
        assert [c["text"] for c in generated_json["candidates"]] == [
            "The last ferry leaves at six.",
            "The harbor lamps stay lit until the tide turns.",
        ]
        cards = page.locator('[aria-label^="Candidate"]')
        expect(cards).to_have_count(2)
        expect(cards.nth(0)).to_contain_text("The last ferry leaves at six.")
        expect(cards.nth(1)).to_contain_text(
            "The harbor lamps stay lit until the tide turns."
        )
        for index in range(2):
            card_text = cards.nth(index).inner_text()
            assert not re.search(r"\b\d+\.\d+\b", card_text), card_text
            assert "quality score" not in card_text.lower(), card_text
        diversity = page.locator('[aria-label^="Set diversity"]')
        expect(diversity).to_have_count(1)
        diversity_label = diversity.get_attribute("aria-label")
        assert diversity_label and re.fullmatch(
            r"Set diversity \d+\.\d+", diversity_label
        ), diversity_label
        expect(diversity).to_have_text(re.compile(r"^\d+\.\d\d$"))
        expect(page.get_by_text("Diversity basis")).to_be_visible()
        expect(page.get_by_text("Word frequency and shared vocabulary")).to_be_visible()
        expect(page.get_by_text("Pairs compared: 1")).to_be_visible()

        before_reroll = [c["text"] for c in generated_json["candidates"]]
        session_id = generated_json["session"]["id"]
        requests.clear()
        with page.expect_response(
            lambda r: r.url.endswith("/api/v1/prose/sessions/reroll")
            and r.request.method == "POST"
        ) as rerolled_pending:
            page.get_by_role("button", name="None of these — reroll").click()
        rerolled = rerolled_pending.value
        assert rerolled.ok, rerolled.text()
        rerolled_json = rerolled.json()
        assert rerolled_json["session"]["id"] == session_id
        assert rerolled_json["round"]["negative_context"]["rejected"] == before_reroll
        actions = [
            r
            for r in requests
            if r.url.endswith("/api/v1/prose/sessions/action")
            and r.method == "POST"
        ]
        assert len(actions) == 2, [r.url for r in actions]
        for request in actions:
            body = request.post_data_json
            assert body["action"] == "reject", body
            assert body["session_id"] == session_id, body
        expect(cards).to_have_count(2)
        expect(cards.nth(0)).to_contain_text(
            "Rain gathers along the roof while the shutters hold."
        )
        expect(cards.nth(1)).to_contain_text(
            "A fresh draft begins after the bell has rung."
        )

        # Style library: real loading, empty voices and error states.
        style_page = browser.new_page(locale="en-US")
        style_page.set_default_timeout(10000)
        try:
            pattern = "**/api/v1/prose/registry"
            held, handler = hold_loading(style_page, pattern)
            style_page.goto(base + "/styles")
            expect(style_page.get_by_test_id("page-styles")).to_be_visible()
            expect(style_page.locator("progress").first).to_be_visible()
            release_loading(style_page, pattern, handler, held)
            expect(style_page.get_by_role("heading", name="Style Library")).to_be_visible()
            expect(style_page.get_by_role("combobox")).to_be_visible()
            style_page.unroute(pattern)

            # Real empty voices state, then failure state on the same surface.
            voices_pattern = "**/api/v1/studio/voices"
            style_page.route(
                voices_pattern,
                lambda route: route.fulfill(
                    status=200,
                    content_type="application/json",
                    body="[]",
                ),
            )
            style_page.goto(base + "/styles")
            expect(style_page.get_by_text("No saved voices yet")).to_be_visible()
            style_page.unroute(voices_pattern)
            style_page.route(
                pattern,
                lambda route: route.fulfill(
                    status=503,
                    content_type="application/json",
                    body=json.dumps({"error": "registry unavailable"}),
                ),
            )
            style_page.goto(base + "/styles")
            expect(style_page.get_by_role("alert")).to_contain_text(
                "registry unavailable"
            )
        finally:
            style_page.close()

        # Document workspace: empty and disabled reasons, real loading/error/success.
        doc_page = browser.new_page(locale="en-US")
        doc_page.set_default_timeout(10000)
        try:
            doc_page.goto(base + "/document")
            expect(doc_page.get_by_test_id("page-document")).to_be_visible()
            expect(doc_page.get_by_role("heading", name="Document Workspace")).to_be_visible()
            create = doc_page.get_by_role("button", name="Create document")
            expect(create).to_be_disabled()
            expect(create).to_have_attribute(
                "title", "Enter a title before creating a document"
            )
            expect(
                doc_page.get_by_text("Enter a title before creating a document").last
            ).to_be_visible()
            expect(doc_page.get_by_text("No document selected")).to_be_visible()
            expect(
                doc_page.get_by_text(
                    "Create a document to generate a typed outline."
                )
            ).to_be_visible()
            doc_page.get_by_test_id("document-title").fill("Ferry timetable")
            doc_page.get_by_label("Profile").fill(profile_key)
            pattern = "**/api/v1/prose/documents"
            held, handler = hold_loading(doc_page, pattern)
            create.click()
            expect(
                doc_page.get_by_text("Document creation or assembly is running").last
            ).to_be_visible()
            expect(create).to_be_disabled()
            expect(create).to_have_attribute(
                "title", "Document creation or assembly is running"
            )
            release_loading(doc_page, pattern, handler, held)

            # Real creation on a clean page returns the typed outline and output.
            doc_page.unroute(pattern)
            doc_page.goto(base + "/document")
            doc_page.get_by_test_id("document-title").fill("Ferry timetable")
            doc_page.get_by_label("Profile").fill(profile_key)
            with doc_page.expect_response(
                lambda r: r.url.endswith("/api/v1/prose/documents")
                and r.request.method == "POST"
            ) as created:
                doc_page.get_by_role("button", name="Create document").click()
            assert created.value.ok, created.value.text()
            expect(doc_page.get_by_role("button", name="Re-assemble")).to_be_visible()
            body_text = doc_page.locator("main").inner_text()
            assert "Opening" in body_text, body_text
            assert any(
                line in body_text
                for line in (
                    "The last ferry leaves at six.",
                    "The harbor lamps stay lit until the tide turns.",
                )
            ), body_text

            # Real error state retains the workspace for retry.
            doc_page.route(
                pattern,
                lambda route: route.fulfill(
                    status=503,
                    content_type="application/json",
                    body=json.dumps({"error": "document fixture unavailable"}),
                ),
            )
            doc_page.goto(base + "/document")
            doc_page.get_by_test_id("document-title").fill("Fail a document")
            doc_page.get_by_label("Profile").fill(profile_key)
            doc_page.get_by_role("button", name="Create document").click()
            expect(doc_page.get_by_role("alert")).to_contain_text(
                "document fixture unavailable"
            )
            expect(doc_page.get_by_test_id("page-document")).to_be_visible()
        finally:
            doc_page.close()

        # Declaration registry: real loading/success, real retry after failure.
        decl_page = browser.new_page(locale="en-US")
        decl_page.set_default_timeout(10000)
        try:
            pattern = "**/api/v1/prose/declarations/validate"
            held, handler = hold_loading(decl_page, pattern)
            decl_page.goto(base + "/declarations")
            expect(decl_page.get_by_test_id("page-declarations")).to_be_visible()
            expect(
                decl_page.get_by_role("status").filter(
                    has_text="Checking declaration files…"
                ).last
            ).to_be_visible()
            release_loading(decl_page, pattern, handler, held)
            expect(decl_page.get_by_text("Declaration scan complete")).to_be_visible()
            expect(
                decl_page.get_by_role("button", name="Reindex files")
            ).to_be_visible()
            decl_page.unroute(pattern)
            decl_page.route(
                pattern,
                lambda route: route.fulfill(
                    status=503,
                    content_type="application/json",
                    body=json.dumps({"error": "validation unavailable"}),
                ),
            )
            decl_page.goto(base + "/declarations")
            expect(decl_page.get_by_role("alert")).to_contain_text(
                "Declaration validation failed"
            )
            with decl_page.expect_request(pattern) as retried:
                decl_page.get_by_role("button", name="Retry validation").click()
            assert retried.value.method == "POST"
            expect(decl_page.get_by_role("alert")).to_be_visible()
        finally:
            decl_page.close()

        if errors:
            raise RuntimeError(errors)
    finally:
        page.close()
    print(
        "PS-P0-029 operator surfaces passed: variation loading/error/empty, "
        "disabled reasons, emission order, no card scores, one set diversity with basis, "
        "real none-of-these reroll with negative conditioning, style, document, declaration.",
        flush=True,
    )


def check() -> None:
    root = Path(__file__).resolve().parents[1]
    with tempfile.TemporaryDirectory(prefix="prose-classic-") as temp:
        marker = Path(temp) / "url"
        subprocess.run(
            ["pnpm", "exec", "vite", "build", "--outDir", str(Path(temp) / "dist")],
            env={**os.environ, "VITE_PROSE_DESK": "off"},
            cwd=root / "ui",
            check=True,
        )
        with subprocess.Popen(
            ["go", "test", "-count=1", "-timeout=3m", "-run", "^TestBrowserDesk$", "."],
            cwd=root / "api",
            env={
                **os.environ,
                "PROSE_BROWSER_TEST_DIR": temp,
                "PROSE_BROWSER_FIXTURE_GATEWAY": "1",
            },
        ) as server:
            try:
                while not marker.is_file():
                    if server.poll() is not None:
                        raise RuntimeError("Browser fixture failed to start")
                    time.sleep(0.1)
                base = marker.read_text()
                with sync_playwright() as playwright:
                    browser = playwright.chromium.launch(
                        executable_path=os.environ.get("CHROMIUM_BIN")
                    )
                    page = browser.new_page(locale="en-US")
                    requests = []
                    page.on("request", lambda request: requests.append(request.url))
                    text = "A classic story."
                    response = page.request.post(
                        base + "/api/v1/studio/save",
                        data={
                            "draft": text,
                            "message": "Classic letter",
                            "localOnly": True,
                        },
                    )
                    if not response.ok:
                        raise RuntimeError("Classic manual save failed")
                    page.goto(base, wait_until="networkidle")
                    page.reload(wait_until="networkidle")
                    page.get_by_role("button", name="Recent writing").click()
                    page.get_by_text("Classic letter", exact=True).click()
                    page.wait_for_function(
                        "text => Array.from(document.querySelectorAll('textarea')).some(e => e.value === text)",
                        arg=text,
                    )
                    if not any("/studio/runs" in r for r in requests) or any(
                        "/studio/projects" in r for r in requests
                    ):
                        raise RuntimeError(
                            "Expected classic history on the landing page"
                        )
                    page.close()
                    check_operator_surfaces(browser, base, temp)
                    browser.close()
            finally:
                marker.unlink(missing_ok=True)
            if server.wait():
                raise RuntimeError("Browser fixture failed")
        print("Classic landing page, manual save and reopen after reload passed.")


if __name__ == "__main__":
    check()
