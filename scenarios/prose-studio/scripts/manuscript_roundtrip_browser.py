"""Browser interaction helpers for the Prose Studio manuscript roundtrip."""

import hashlib
import json
import re
import shutil
import tempfile
from pathlib import Path

import requests
from playwright.sync_api import expect


def wait_value(page, selector: str, expected: str, timeout: int = 60000):
    page.wait_for_function(
        "({selector, expected}) => "
        "document.querySelector(selector)?.value === expected",
        arg={"selector": selector, "expected": expected},
        timeout=timeout,
    )
    actual = page.locator(selector).input_value()
    if actual != expected:
        raise AssertionError(
            f"{selector} differs: {len(actual)} chars vs {len(expected)} expected"
        )



def assert_no_document_overflow(page, label: str):
    metrics = page.evaluate(
        """() => ({
            documentScrollWidth: document.documentElement.scrollWidth,
            documentClientWidth: document.documentElement.clientWidth,
            bodyScrollWidth: document.body.scrollWidth,
            viewportWidth: window.innerWidth,
        })"""
    )
    if (
        metrics["documentScrollWidth"] > metrics["documentClientWidth"] + 1
        or metrics["bodyScrollWidth"] > metrics["viewportWidth"] + 1
    ):
        raise AssertionError(f"document overflow at {label}: {metrics}")
    return metrics


def verify_server(base: str, first_id: str, title: str, chapters: list[dict]) -> dict:
    first = requests.get(base + "/api/v1/studio/pieces/" + first_id, timeout=30)
    first.raise_for_status()
    project_id = first.json()["projectId"]
    response = requests.get(
        base + "/api/v1/studio/projects/" + project_id, timeout=30
    )
    response.raise_for_status()
    project = response.json()
    if project["title"] != title:
        raise AssertionError(f"project title {project['title']!r} != {title!r}")
    pieces = project["pieces"]
    if len(pieces) != len(chapters):
        raise AssertionError(
            f"server has {len(pieces)} pieces, expected {len(chapters)}"
        )
    saved = []
    for index, (summary, expected) in enumerate(zip(pieces, chapters)):
        if summary.get("cut"):
            raise AssertionError(f"piece {index + 1} was cut")
        if summary["title"] != expected["title"]:
            raise AssertionError(
                f"chapter {index + 1} title {summary['title']!r} != "
                f"{expected['title']!r}"
            )
        if summary["position"] != index:
            raise AssertionError(
                f"chapter {index + 1} position {summary['position']} != {index}"
            )
        piece = requests.get(
            base + "/api/v1/studio/pieces/" + summary["id"], timeout=30
        )
        piece.raise_for_status()
        body = piece.json()
        if body["text"] != expected["text"]:
            raise AssertionError(
                f"chapter {index + 1} saved text differs "
                f"({len(body['text'])} vs {len(expected['text'])} chars)"
            )
        if body["format"] != "Chapter":
            raise AssertionError(
                f"chapter {index + 1} format {body['format']!r} != 'Chapter'"
            )
        saved.append(
            {
                "id": body["id"],
                "title": body["title"],
                "text": body["text"],
                "words": body["words"],
            }
        )
    return {"id": project_id, "pieces": saved}


def run_browser(
    browser,
    base: str,
    input_path: Path,
    source_title: str,
    chapters: list[dict],
    evidence: Path,
    log: list[str],
    video: bool = False,
    plan_path: Path | None = None,
    plan_chapters: int | None = None,
):
    size = dict(width=1440, height=960)
    count = len(chapters)
    last = count - 1
    video_dir = None
    context_options = {"viewport": size, "accept_downloads": True}
    if video:
        video_dir = Path(tempfile.mkdtemp(prefix=".manuscript-video-", dir=evidence))
        context_options.update(
            record_video_dir=str(video_dir), record_video_size=size
        )
    ctx = browser.new_context(**context_options)
    page = ctx.new_page()
    page.set_default_timeout(30000)

    def hold():
        if video:
            page.wait_for_timeout(2500)
    errors = []
    page.on("console", lambda e: errors.append(e.text) if e.type == "error" else None)
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on(
        "response",
        lambda r: errors.append(f"{r.status} {r.url}") if r.status >= 400 else None,
    )
    semantic_posts: list[str] = []
    page.on(
        "request",
        lambda r: semantic_posts.append(f"{r.method} {r.url}")
        if r.method == "POST" and "/api/v1/studio/manuscript/audit" in r.url
        else None,
    )

    def shot(name: str, full: bool = False):
        page.evaluate("document.fonts.ready")
        page.screenshot(path=str(evidence / name), full_page=full)
        log.append(f"screenshot: {name}")

    try:
        page.goto(base)
        expect(page.get_by_test_id("studio-library")).to_be_visible()
        hold()
        page.get_by_role("link", name="Import", exact=True).click()
        expect(page.get_by_test_id("studio-intake")).to_be_visible()
        page.get_by_test_id("intake-file").set_input_files(str(input_path))
        page.get_by_role("button", name="Read file", exact=True).click()
        wait_value(
            page,
            '[data-testid="intake-draft"]',
            input_path.read_text(encoding="utf-8"),
        )
        expect(page.locator("#newtitle")).to_have_value(source_title)
        page.locator("select").filter(
            has=page.locator("option", has_text=re.compile(r"^Chapter$"))
        ).select_option("Chapter")
        page.get_by_label("Split at headings", exact=True).check()
        add = page.get_by_role("button", name=f"Add {count} pieces", exact=True)
        expect(add).to_be_visible()
        for chapter in chapters:
            expect(
                page.get_by_role("checkbox", name=chapter["title"], exact=True)
            ).to_be_checked()
        shot("01-import-review.png", full=True)
        hold()

        add.click()
        page.wait_for_url(re.compile(r"/pieces/[^/]+/write$"))
        first_id = page.url.split("/pieces/")[1].split("/")[0]
        expect(page.locator("#body")).to_be_visible()
        wait_value(page, "#body", chapters[0]["text"])
        hold()

        saved = verify_server(base, first_id, source_title, chapters)
        log.append(
            f"server project: {saved['id']}, {len(saved['pieces'])} chapters exact"
        )
        log.append(f"server word count: {sum(p['words'] for p in saved['pieces'])}")
        log.append(
            "server content sha256: "
            + hashlib.sha256(
                json.dumps(
                    [(p["title"], p["text"]) for p in saved["pieces"]],
                    ensure_ascii=False,
                ).encode()
            ).hexdigest()
        )

        page.reload()
        expect(page.locator("#body")).to_be_visible()
        wait_value(page, "#body", chapters[0]["text"])
        log.append("reload first chapter: exact match")

        if plan_path is not None:
            semantic_marker = len(semantic_posts)
            page.goto(base + "/pieces/" + first_id + "/proof?mode=Continuity")
            expect(page.locator("#pfNav a[aria-current='page']")).to_have_text(
                re.compile(r"^Continuity$")
            )
            open_plan = page.get_by_role(
                "button", name="Check against a plan", exact=True
            )
            expect(open_plan).to_be_visible()
            open_plan.click()
            panel = page.locator(".pfPlanAudit")
            expect(panel).to_be_visible()
            panel.get_by_label("Plan JSON file", exact=False).set_input_files(
                str(plan_path)
            )
            check_plan = panel.get_by_role("button", name="Check plan", exact=True)
            local = panel.locator(".pfPlanLocal")
            expect(local).to_be_visible(timeout=60000)
            expect(check_plan).to_be_enabled(timeout=60000)
            expect(panel.locator("[role='alert']")).to_have_count(0)
            summary = local.locator(".pfPlanLocalSummary")
            expect(summary).to_be_visible(timeout=60000)
            counts = re.search(
                r"(\d+) planned chapters · (\d+) active manuscript chapters",
                summary.inner_text(),
            )
            if not counts:
                raise AssertionError("plan comparison totals missing")
            planned, found = int(counts.group(1)), int(counts.group(2))
            if planned != plan_chapters or found != count:
                raise AssertionError(
                    "plan comparison totals differ: "
                    f"{planned} planned / {found} found; "
                    f"expected {plan_chapters} planned / {count} found"
                )
            if len(semantic_posts) != semantic_marker:
                raise AssertionError(
                    "automatic semantic POST: "
                    + "; ".join(semantic_posts[semantic_marker:][:5])
                )
            log.append(
                "plan panel: instant comparison visible with totals "
                f"{planned} planned / {found} active manuscript chapters; "
                "Check plan enabled for numbered chapter 1 against unnumbered "
                "plan; no automatic semantic POST"
            )

            def assert_plan_comparison_in_viewport(label: str):
                local.evaluate(
                    "el => el.scrollIntoView({block: 'start', inline: 'nearest'})"
                )
                page.wait_for_timeout(150)
                box = local.bounding_box()
                summary_box = summary.bounding_box()
                viewport = page.viewport_size
                if box is None or summary_box is None or not viewport:
                    raise AssertionError(f"plan comparison has no box at {label}")
                if (
                    box["x"] < -1
                    or box["x"] + box["width"] > viewport["width"] + 1
                    or box["y"] < -1
                    or box["y"] >= viewport["height"]
                ):
                    raise AssertionError(
                        f"plan comparison out of viewport at {label}: "
                        f"{box} in {viewport}"
                    )
                if (
                    summary_box["y"] < -1
                    or summary_box["y"] + summary_box["height"]
                    > viewport["height"] + 1
                ):
                    raise AssertionError(
                        f"plan comparison totals out of viewport at {label}: "
                        f"{summary_box} in {viewport}"
                    )

            assert_plan_comparison_in_viewport("desktop")
            desktop_overflow = assert_no_document_overflow(page, "desktop")
            shot("07-plan-panel-desktop.png")
            hold()
            page.set_viewport_size({"width": 320, "height": 900})
            if not page.locator(".pfDesk").evaluate(
                "el => el.classList.contains('pfShow')"
            ) and page.locator(".pfTests").is_hidden():
                page.locator(".pfFoot button").first.click()
            expect(page.locator(".pfTests")).to_be_visible()
            expect(panel).to_be_visible()
            expect(local).to_be_visible()
            expect(check_plan).to_be_enabled()
            expect(summary).to_be_visible()
            assert_plan_comparison_in_viewport("320px")
            narrow_overflow = assert_no_document_overflow(page, "320px")
            log.append(
                "plan panel overflow widths: desktop "
                f"{desktop_overflow['documentScrollWidth']}/"
                f"{desktop_overflow['documentClientWidth']}, 320px "
                f"{narrow_overflow['documentScrollWidth']}/"
                f"{narrow_overflow['documentClientWidth']}"
            )
            shot("08-plan-panel-320.png")
            hold()
            if len(semantic_posts) != semantic_marker:
                raise AssertionError(
                    "automatic semantic POST: "
                    + "; ".join(semantic_posts[semantic_marker:][:5])
                )
            page.set_viewport_size(size)

        project_id = saved["id"]
        page.goto(base + "/projects/" + project_id)
        expect(page.get_by_test_id("studio-project")).to_have_text(source_title)
        expect(page.locator(".outline-piece")).to_have_count(len(chapters))
        outline_titles = page.locator(".outline-piece .list > div").evaluate_all(
            "els => els.map(e => e.firstChild.textContent.trim())"
        )
        if outline_titles != [c["title"] for c in chapters]:
            raise AssertionError("project outline order or titles differ")
        log.append(f"project outline: {count} titles in exact order")
        shot("02-project-outline.png", full=True)
        hold()

        page.locator(".outline-piece .list").last.click()
        page.wait_for_url(re.compile(r"/pieces/[^/]+/write$"))
        wait_value(page, "#body", chapters[-1]["text"])
        shot("03-last-chapter-write.png")
        hold()
        log.append("last chapter editor: exact full text")

        page.goto(base + "/projects/" + project_id)
        page.get_by_role("link", name="Read all", exact=True).click()
        expect(page.locator(".edPages article.chapter")).to_have_count(count)
        reader = page.locator(".edPages article.chapter")
        for index, chapter in enumerate(chapters):
            article = reader.nth(index)
            expect(article.locator("h1")).to_have_text(chapter["title"])
            actual = article.locator(".prose").evaluate("el => el.textContent")
            if actual != chapter["text"]:
                raise AssertionError(
                    f"reader chapter {index + 1} text differs "
                    f"({len(actual)} vs {len(chapter['text'])} chars)"
                )
        last_article = reader.nth(last)
        last_article.scroll_into_view_if_needed()
        page.evaluate("window.scrollTo(0, document.documentElement.scrollHeight)")
        page.wait_for_timeout(200)
        ending = next(
            line.strip()
            for line in reversed(chapters[-1]["text"].splitlines())
            if line.strip()
        )
        if not last_article.inner_text().rstrip().endswith(ending):
            raise AssertionError("last chapter ending is not visible in reader")
        shot("04-reader-last-chapter-end.png")
        hold()
        log.append(f"reader: {count}/{count} chapters exact, last chapter ending visible")

        page.goto(base + "/projects/" + project_id)
        page.get_by_role("link", name="Export all", exact=True).click()
        expect(page.locator("#output")).to_be_visible()
        expected_clean = "\n\n⁂\n\n".join(
            chapter["title"] + "\n\n" + chapter["text"] for chapter in chapters
        )
        wait_value(page, "#output", expected_clean)
        expect(
            page.locator("select").filter(has=page.locator("option[value='project']"))
        ).to_have_value("project")
        shot("05-export-preview.png")
        hold()
        log.append(
            f"export preview: exact {len(expected_clean)} chars, "
            f"sha256 {hashlib.sha256(expected_clean.encode()).hexdigest()}"
        )

        with page.expect_download(timeout=60000) as info:
            page.get_by_role("button", name="Download text", exact=True).click()
        download = info.value
        exported = evidence / "load-rating-export.txt"
        download.save_as(str(exported))
        data = exported.read_bytes()
        if data.decode("utf-8") != expected_clean:
            raise AssertionError(
                f"downloaded txt differs from preview ({len(data)} bytes)"
            )
        if download.suggested_filename != source_title + ".txt":
            raise AssertionError(
                f"download filename {download.suggested_filename!r} differs"
            )
        log.append(f"export download: {len(data)} bytes exact match")
        if errors:
            raise AssertionError("browser errors: " + "; ".join(errors[:5]))
        shot("06-export-complete.png")
        hold()
    finally:
        video_handle = page.video if video else None
        ctx.close()
        if video_handle is not None:
            try:
                video_handle.save_as(str(evidence / "manuscript.webm"))
                log.append("video: manuscript.webm")
            finally:
                if video_dir is not None:
                    shutil.rmtree(video_dir, ignore_errors=True)


