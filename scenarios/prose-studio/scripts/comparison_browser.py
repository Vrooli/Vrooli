"""Browser acceptance checks for the blinded comparison diagnostics screen."""

from pathlib import Path

from playwright.sync_api import expect

from comparison_capture import (
    open_disclosures,
    save_clipped_page,
    save_full_page,
)
from comparison_evidence import ISSUE_CODES, assert_no_identity_fields
from comparison_store import assert_no_votes_or_promotion


def fail_text(copy: dict, code: str, detail: bool = False) -> str:
    suffix = "Detail" if detail else "Label"
    return copy[f"{code}{suffix}"]


def interpolate(template: str, **values: object) -> str:
    """Apply i18next-style {{name}} interpolation to a locale template."""
    result = template
    for key, value in values.items():
        result = result.replace("{{" + key + "}}", str(value))
    return result


def identical_reading(reading: dict) -> bool:
    return reading["a"].strip() == reading["b"].strip()


def rendered_reading_count(page, text: str) -> int:
    """Count the rendered reading text once per displayed reading sheet."""
    return page.locator(".tr-compare").evaluate(
        """(root, text) => {
            const clone = root.cloneNode(true);
            clone.querySelectorAll(
                '.tr-diagnostics, details, .tr-verdict, .row'
            ).forEach((el) => el.remove());
            clone.querySelectorAll(':scope > .tr-excerpt').forEach((el) => el.remove());
            return (clone.textContent || '').split(text).length - 1;
        }""",
        text,
    )


def ballot_snapshot(page) -> dict:
    """Return stable visible ballot text and reading sheets for reload comparison."""
    content = page.locator(".tr-compare").evaluate(
        """(root) => {
            const clone = root.cloneNode(true);
            clone.querySelectorAll(
                '.tr-diagnostics, details, .tr-verdict, .row'
            ).forEach((el) => el.remove());
            return (clone.textContent || '').replace(/\\s+/g, ' ').trim();
        }"""
    )
    return {
        "content": content,
        "sheets": page.locator(".tr-pair .tr-sheet").all_text_contents(),
        "original": (
            page.locator(".tr-compare > .tr-excerpt").first.text_content() or ""
        ),
    }


def check_ballot_case(page, reading: dict, copy: dict) -> None:
    """Verify one case renders its original plus the expected reading layout."""
    original = page.locator(".tr-compare > .tr-excerpt").first.text_content() or ""
    assert reading["original"] in original, "original excerpt missing"
    sheets = page.locator(".tr-pair .tr-sheet")
    prefer_a = page.get_by_role("button", name=copy["preferA"])
    prefer_b = page.get_by_role("button", name=copy["preferB"])
    prefer_count = prefer_a.count() + prefer_b.count()
    expect(page.get_by_role("button", name=copy["tie"])).to_be_visible()
    expect(page.get_by_role("button", name=copy["rejectBoth"])).to_be_visible()
    if not identical_reading(reading):
        expect(sheets).to_have_count(2)
        first = sheets.nth(0).text_content() or ""
        second = sheets.nth(1).text_content() or ""
        assert reading["a"] in first, "held-out reading A did not render"
        assert reading["b"] in second, "held-out reading B did not render"
        expect(prefer_a).to_be_visible()
        expect(prefer_b).to_be_visible()
        return
    sheet_count = sheets.count()
    if sheet_count >= 2 and prefer_count == 2:
        # Older built UI renders both identical readings and preference buttons.
        expect(sheets).to_have_count(2)
        for index in range(2):
            assert reading["a"] in (sheets.nth(index).text_content() or "")
        return
    if sheet_count > 1 or prefer_count != 0:
        raise AssertionError(
            "identical reading UI must render one reading with only Tie and Reject both: "
            f"sheets={sheet_count} preferences={prefer_count}"
        )
    if sheet_count == 1:
        assert reading["a"] in (sheets.nth(0).text_content() or "")
    occurrences = rendered_reading_count(page, reading["a"])
    if occurrences != 1:
        raise AssertionError(
            "identical reading text must render exactly once, "
            f"found {occurrences} rendered copies"
        )
    expect(page.get_by_role("button", name=copy["tie"])).to_be_enabled()
    expect(page.get_by_role("button", name=copy["rejectBoth"])).to_be_enabled()


def check_width(
    browser,
    base: str,
    output: Path,
    corpus_id: str,
    job_id: str,
    copy: dict,
    width: int,
    *,
    evaluation: dict,
    expected_diagnostics: dict,
    fixture_db: Path,
) -> None:
    size = {"width": width, "height": 960 if width > 500 else 844}
    context = browser.new_context(viewport=size, locale="en-US")
    page = context.new_page()
    page.set_default_timeout(15000)
    errors: list[str] = []
    requests_seen: list[str] = []
    page.on(
        "console",
        lambda event: errors.append(event.text) if event.type == "error" else None,
    )
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on(
        "response",
        lambda response: errors.append(f"{response.status} {response.url}")
        if response.status >= 400
        else None,
    )
    page.on("request", lambda request: requests_seen.append(request.url))

    comparison_path = f"/api/v1/models/jobs/{job_id}/comparison"

    def is_comparison_response(response) -> bool:
        return (
            response.request.method == "GET"
            and response.url.split("?", 1)[0].endswith(comparison_path)
        )

    try:
        with page.expect_response(is_comparison_response) as captured:
            page.goto(base + f"/training/{corpus_id}/compare?job={job_id}")
        response = captured.value
        if response.status != 200:
            detail = response.text()[:1000]
            raise AssertionError(
                f"retained comparison job check failed: HTTP {response.status}: {detail}"
            )
        comparison = response.json()
        assert_no_identity_fields(comparison, evaluation)
        if comparison.get("diagnostics") != expected_diagnostics:
            raise AssertionError(
                "retained comparison aggregate counts did not match the redacted evaluation: "
                f"expected={expected_diagnostics!r} actual={comparison.get('diagnostics')!r}"
            )
        if comparison.get("eligible") is not False:
            raise AssertionError("the retained rejected comparison must not be eligible")
        diagnostics = comparison["diagnostics"]
        summary = interpolate(
            copy["summary"],
            evaluated=diagnostics["evaluated"],
            bothPassed=diagnostics["bothPassed"],
            neitherPassed=diagnostics["neitherPassed"],
            split=diagnostics["split"],
        )
        if diagnostics["bothPassed"] == diagnostics["evaluated"]:
            interpretation = copy["allPassed"]
        elif diagnostics["neitherPassed"] == diagnostics["evaluated"]:
            interpretation = copy["allFailed"]
        else:
            interpretation = copy["mixed"]
        ordered = sorted(
            diagnostics["issues"],
            key=lambda issue: (
                -issue["count"],
                ISSUE_CODES.index(issue["code"])
                if issue["code"] in ISSUE_CODES
                else len(ISSUE_CODES),
            ),
        )
        panel = page.get_by_role("region", name=copy["heading"])
        expect(panel).to_be_visible()
        compact_summary = panel.locator(".tr-summary")
        if compact_summary.count():
            expect(compact_summary).to_have_text(summary)
            if diagnostics["neitherPassed"] == diagnostics["evaluated"]:
                expect(panel).not_to_contain_text(copy["allFailed"])
            else:
                expect(panel).to_contain_text(interpretation)
        else:
            expect(panel).to_contain_text(summary)
            expect(panel).to_contain_text(interpretation)
        expect(panel).to_contain_text(copy["blindNote"])
        top_issue = ordered[0]
        top_flag = panel.locator(".tr-topflag")
        expect(top_flag).to_be_visible()
        expect(top_flag).to_contain_text(copy["topFlag"])
        expect(top_flag).to_contain_text(fail_text(copy, top_issue["code"]))
        expect(top_flag).to_contain_text(
            interpolate(
                copy["issueCount"],
                count=top_issue["count"],
                evaluated=diagnostics["evaluated"],
            )
        )
        expect(panel).to_contain_text(copy["flagsNote"])
        disclosure = panel.locator("details")
        expect(disclosure).to_have_count(1)
        expect(disclosure.locator("summary")).to_contain_text(
            interpolate(copy["allFlags"], count=len(ordered))
        )
        expect(disclosure).not_to_have_attribute("open", "")
        output.mkdir(parents=True, exist_ok=True)
        # Save the default (compact, disclosure closed) state at full page.
        save_full_page(page, output / f"{width}-comparison-diagnostics-compact.png")
        open_disclosures(panel)
        expect(disclosure).to_have_attribute("open", "")
        items = panel.locator(".tr-checkitem")
        expect(items).to_have_count(len(diagnostics["issues"]))
        for index, issue in enumerate(ordered):
            code = issue["code"]
            item = items.nth(index)
            expect(item).to_be_visible()
            expect(item).to_contain_text(fail_text(copy, code))
            expect(item).to_contain_text(
                interpolate(
                    copy["issueCount"],
                    count=issue["count"],
                    evaluated=diagnostics["evaluated"],
                )
            )
            expect(item).to_contain_text(fail_text(copy, code, detail=True))
            expect(item).to_contain_text(copy["nextStep"])
            expect(item).to_contain_text(copy[f"{code}Step"])

        # The real screen still shows the actual held-out readings and ballot,
        # with page-level next actions and no promotion surface.
        expect(
            page.get_by_role("link", name=copy["reviewDataset"], exact=True)
        ).to_be_visible()
        expect(page.get_by_role("link", name=copy["allRuns"], exact=True)).to_be_visible()
        expect(page.get_by_role("region", name=copy["heading"])).to_have_count(1)
        expect(page.locator(".tr-compare .tr-checkitem")).to_have_count(len(ordered))
        panel_text = panel.inner_text().lower()
        assert "base" not in panel_text and "candidate" not in panel_text, panel_text
        full_text = page.locator("body").inner_text()
        for forbidden in (
            "Verify private voice",
            "Review private use",
            "authorize private use",
            "base_output",
            "candidate_output",
        ):
            assert forbidden.lower() not in full_text.lower(), forbidden
        for secret in (
            comparison.get("base_digest"),
            comparison.get("candidate_digest"),
            evaluation.get("base_digest"),
            evaluation.get("candidate_digest"),
        ):
            if secret:
                assert secret not in full_text, "model digest leaked into page"
        # No promotion or serving receipt request may be made for a rejected run.
        assert not any(
            ("/promote" in url) or ("/receipt" in url) or ("/votes" in url)
            for url in requests_seen
        ), [
            url
            for url in requests_seen
            if "/promote" in url or "/receipt" in url or "/votes" in url
        ]
        assert not any(
            url.startswith("http") and not url.startswith(base)
            for url in requests_seen
        ), [
            url
            for url in requests_seen
            if url.startswith("http") and not url.startswith(base)
        ]

        case_buttons = page.locator(".tr-compare .row").first.locator("button")
        expect(case_buttons).to_have_count(len(comparison["cases"]))
        for index, reading in enumerate(comparison["cases"]):
            case_buttons.nth(index).click()
            check_ballot_case(page, reading, copy)
        distinct_index = next(
            (
                index
                for index, reading in enumerate(comparison["cases"])
                if not identical_reading(reading)
            ),
            0,
        )
        # Reload proof uses a different reading when the first is identical.
        case_buttons.nth(distinct_index).click()
        labels_before = case_buttons.all_inner_texts()
        snapshot_before = ballot_snapshot(page)
        with page.expect_response(is_comparison_response) as reloaded:
            page.reload()
        response = reloaded.value
        if response.status != 200:
            detail = response.text()[:1000]
            raise AssertionError(
                f"retained comparison reload failed: HTTP {response.status}: {detail}"
            )
        reloaded_payload = response.json()
        assert_no_identity_fields(reloaded_payload, evaluation)
        if reloaded_payload != comparison:
            raise AssertionError("retained comparison response or ordering changed after reload")
        if [item["id"] for item in reloaded_payload["cases"]] != [
            item["id"] for item in comparison["cases"]
        ]:
            raise AssertionError("retained comparison case ordering changed after reload")
        expect(panel).to_be_visible()
        expect(case_buttons).to_have_count(len(comparison["cases"]))
        if case_buttons.all_inner_texts() != labels_before:
            raise AssertionError("rendered reading order changed after reload")
        # Selection resets on reload; navigate back to the same distinct reading.
        case_buttons.nth(distinct_index).click()
        if ballot_snapshot(page) != snapshot_before:
            raise AssertionError("rendered reading content changed after reload")
        real_requests = [
            url
            for url in requests_seen
            if url.split("?", 1)[0].endswith(comparison_path)
        ]
        if len(real_requests) != 2:
            raise AssertionError(
                "expected the real comparison handler to serve the initial load and reload, "
                f"got {len(real_requests)} request(s)"
            )
        counts = assert_no_votes_or_promotion(
            fixture_db, job_id, len(comparison["cases"])
        )
        print(
            f"RELOAD PROOF {width}px: stable ordering reload; payload, case order "
            f"and rendered reading stable; comparison requests={len(real_requests)}, "
            f"readings={counts['readings']} votes={counts['votes']} "
            f"voices={counts['voices']}",
            flush=True,
        )
        open_disclosures(panel)

        geometry = page.evaluate(
            """() => {
                const width = innerWidth;
                const bad = [];
                for (const el of document.querySelectorAll(
                    '.tr-compare, .tr-diagnostics, .tr-checkitem, .tr-pair, .tr-sheet, .tr-excerpt, .tr-verdict, .tr-tabs'
                )) {
                    const rect = el.getBoundingClientRect();
                    if (rect.width === 0 && rect.height === 0) continue;
                    if (rect.left < -1 || rect.right > width + 1) {
                        bad.push({
                            className: String(el.className),
                            left: rect.left,
                            right: rect.right,
                            scrollWidth: el.scrollWidth,
                            clientWidth: el.clientWidth,
                        });
                    }
                }
                return {
                    viewport: width,
                    scrollWidth: document.documentElement.scrollWidth,
                    bad,
                };
            }"""
        )
        assert geometry["scrollWidth"] <= geometry["viewport"] + 1, geometry
        assert not geometry["bad"], geometry

        save_full_page(page, output / f"{width}-comparison-diagnostics.png")
        save_clipped_page(page, panel, output / f"{width}-check-summary.png")
        assert not errors, errors
        print(
            f"PASS {width}px: {diagnostics['evaluated']} checked, "
            f"{diagnostics['neitherPassed']} neither passed, "
            f"{len(ordered)} issue groups, contained; screenshots saved",
            flush=True,
        )
    finally:
        context.close()
