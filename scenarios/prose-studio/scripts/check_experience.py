"""Exercise declared entry states against check_studio's disposable database."""

import json
import re
import uuid
from pathlib import Path
from urllib.parse import urlencode

from playwright.sync_api import Browser, expect

ROOT = Path(__file__).resolve().parents[1]


def load(path):
    return json.loads((ROOT / path).read_text())


def check_experience(browser: Browser, base: str) -> None:
    # These states require the fresh disposable database, before any project or
    # training set exists. They are real records, not production fixture flags.
    verify_empty_library(browser, base)
    verify_empty_training(browser, base)
    for viewport, width in (("desktop", 1280), ("mobile", 390)):
        check_viewport(browser, base, viewport, width)
    verify_compact_views(browser, base)
    for width in (1280, 390):
        verify_classic_review_delivery(browser, base, width)
        verify_declaration_retry(browser, base, width)
        verify_variation_candidate(browser, base, width)


def check_viewport(browser: Browser, base: str, viewport: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 800}, locale="en-US")
    page.set_default_timeout(10000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    # The API fixture isolates manuscripts. Keep customer credit lookups
    # disconnected even when a desktop customer session is available.
    page.route("**/settings/accounts", lambda route: route.fulfill(
        status=503, json={"error": "Customer session unavailable"}
    ))
    try:
        piece_title = "Lake"
        piece_text = "The lake froze."
        project = page.request.post(
            base + "/api/v1/studio/projects",
            headers={"Idempotency-Key": "experience-project-" + viewport},
            data={
                "title": "North shore", "format": "Essay",
                "pieces": [{"title": piece_title, "format": "Essay", "text": piece_text}],
            },
            fail_on_status_code=True,
        ).json()
        piece = project["pieces"][0]
        piece_id = piece["id"]
        # States with a deterministic URL setup are checked by their declared
        # binding. States that need seeded data or an interaction are exercised
        # by the workflow checks below with real disposable records.
        seeded = {"project": {"open": "/projects/" + project["id"]},
                  "editor": {state: "/pieces/" + piece_id + "/" + view for state, view in [
                      ("open", "write"), ("brief", "brief"), ("plan", "plan"),
                      ("reader", "reader"), ("takes", "takes"), ("revise", "revise"),
                      ("versions", "versions"), ("proof", "proof"), ("export", "export")
                  ]}}
        count = 0
        for ref in load("experience/index.json")["pages"]:
            spec = load("experience/" + ref["path"])
            key = ref["id"]
            for state in spec["states"]:
                name = state["id"]
                setup = state.get("setup", {})
                path = seeded.get(key, {}).get(name) or setup.get("route")
                if name == "default" and not path:
                    path = spec["page"]["routes"][0]
                if not path:
                    continue
                if setup.get("query"):
                    path += "?" + urlencode(setup["query"])
                if not path.startswith("/") or path.startswith("//") or ":" in path:
                    raise ValueError("Expected a concrete local route for " + key)
                page.goto(base + path)
                for claim in spec["claims"]:
                    if claim["tier"] != "machine" or claim["type"] != "element-present":
                        continue
                    if viewport not in claim.get("viewports", [viewport]):
                        continue
                    if name not in claim.get("states", [name]):
                        continue
                    for item in claim["elements"]:
                        binding = spec["bindings"]["elements"][item]
                        locator = (page.get_by_test_id(binding["testid"]) if "testid" in binding
                                   else page.locator(binding["selector"]))
                        expect(locator.first, f"{key}/{name}: {item}").to_be_visible(timeout=10000)
                        count += 1
        verify_editor_states(browser, base, piece_id, piece_title, piece_text, width)
        verify_editor_conflict(browser, base, piece_id, width)
        verify_project_states(browser, base, project["id"], "North shore", width)
        verify_project_stale(browser, base, project["id"], "North shore", width)
        verify_training_tabs(browser, base, width)
        if viewport == "mobile":
            verify_classic_controls(page, base)
        verify_restore(page, base)
        if errors:
            raise RuntimeError(errors)
        print(f"PASS {viewport} {count} visible experience elements", flush=True)
    finally:
        page.close()


def verify_empty_library(browser: Browser, base: str) -> None:
    for width in (1280, 390):
        page = browser.new_page(viewport={"width": width, "height": 800}, locale="en-US")
        page.set_default_timeout(10000)
        try:
            total = page.request.get(
                base + "/api/v1/studio/projects", fail_on_status_code=True
            ).json()["total"]
            assert total == 0, "empty shelf check needs a fresh disposable library"
            page.goto(base + "/")
            expect(page.get_by_test_id("studio-library")).to_be_visible()
            expect(page.get_by_test_id("studio-new")).to_be_visible()
            expect(page.get_by_role("heading", name="A clean page")).to_be_visible()
        finally:
            page.close()
    print("PASS empty library heading and new-piece entry", flush=True)


def verify_empty_training(browser: Browser, base: str) -> None:
    page = browser.new_page(viewport={"width": 1280, "height": 800}, locale="en-US")
    page.set_default_timeout(10000)
    try:
        page.goto(base + "/training")
        expect(page.get_by_test_id("studio-training")).to_be_visible()
        expect(page.get_by_text("Create your first set", exact=True)).to_be_visible()
    finally:
        page.close()
    print("PASS empty training heading", flush=True)


def verify_editor_states(browser: Browser, base: str, piece_id: str, title: str,
                         text: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    try:
        page.goto(base + "/pieces/" + piece_id + "/write")
        body = page.get_by_role("textbox", name="Manuscript")
        expect(body).to_be_visible()
        expect(body).to_have_value(text)
        expect(body).to_be_editable()
        page.goto(base + "/pieces/" + piece_id + "/reader")
        expect(page.get_by_role("heading", name=title, exact=True)).to_be_visible()
        expect(page.locator(".edPages")).to_contain_text(text)
        expect(page.get_by_role("textbox", name="Manuscript")).to_have_count(0)
        for view in ("brief", "plan"):
            page.goto(base + "/pieces/" + piece_id + "/" + view)
            expect(page.get_by_role("textbox", name="Reader and intended effect")).to_be_visible()
        for view in ("revise", "takes", "versions"):
            page.goto(base + "/pieces/" + piece_id + "/" + view)
            expect(page.get_by_role("main").first).to_be_visible()
        page.goto(base + "/pieces/" + piece_id + "/proof")
        proof = page.get_by_role("main").first
        expect(proof).to_be_visible()
        expect(proof).to_contain_text(title)
        if errors:
            raise RuntimeError(errors)
    finally:
        page.close()
    print(f"PASS editor manuscript, reading, intent, comparison and proof {width}px", flush=True)


def verify_editor_conflict(browser: Browser, base: str, piece_id: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    try:
        page.goto(base + "/pieces/" + piece_id + "/write")
        body = page.get_by_role("textbox", name="Manuscript")
        expect(body).to_be_visible()
        current = page.request.get(
            base + "/api/v1/studio/pieces/" + piece_id, fail_on_status_code=True
        ).json()
        generation = current["generation"]
        page.request.put(
            base + "/api/v1/studio/pieces/" + piece_id + "/working",
            headers={"If-Match": f'"{generation}"', "Idempotency-Key": str(uuid.uuid4())},
            data={"text": current["text"] + " Remote edit."},
            fail_on_status_code=True,
        )
        body.fill(current["text"] + " Local edit.")
        warning = page.locator("#warning")
        expect(warning).to_be_visible()
        expect(warning).to_contain_text("Compare with the latest save")
        expect(warning.get_by_role("button", name="Load latest")).to_be_visible()
        warning.get_by_role("button", name="Load latest").click()
        expect(warning).to_have_count(0)
    finally:
        page.close()
    print(f"PASS editor concurrent save conflict {width}px", flush=True)


def verify_project_states(browser: Browser, base: str, project_id: str,
                          title: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    try:
        page.goto(base + "/projects/" + project_id)
        expect(page.get_by_role("heading", name=title, exact=True)).to_be_visible()
    finally:
        page.close()


def verify_project_stale(browser: Browser, base: str, project_id: str,
                         title: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    revised = title + " revised"
    try:
        page.goto(base + "/projects/" + project_id)
        expect(page.get_by_role("heading", name=title, exact=True)).to_be_visible()
        fresh = page.request.get(
            base + "/api/v1/studio/projects/" + project_id, fail_on_status_code=True
        ).json()
        page.request.patch(
            base + "/api/v1/studio/projects/" + project_id,
            headers={"If-Match": f'"{fresh["generation"]}"',
                     "Idempotency-Key": str(uuid.uuid4())},
            data={"title": revised},
            fail_on_status_code=True,
        )
        page.get_by_role("button", name="Archive project").click()
        alert = page.get_by_role("alert")
        expect(alert).to_be_visible()
        refresh = alert.get_by_role("button", name="Refresh project")
        expect(refresh).to_be_visible()
        refresh.click()
        expect(page.get_by_role("heading", name=revised, exact=True)).to_be_visible()
    finally:
        page.close()
    print(f"PASS project title and stale update refresh {width}px", flush=True)


def verify_training_tabs(browser: Browser, base: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    try:
        corpus = page.request.post(
            base + "/api/v1/models/corpora",
            headers={"Idempotency-Key": str(uuid.uuid4())},
            data={
                "art": 0, "kind": "Field notes",
                "name": "Experience notes " + str(width),
                "description": "Synthetic acceptance training set",
                "authorId": "nell", "sourceKind": "manual",
            },
            fail_on_status_code=True,
        ).json()
        corpus_id = corpus["id"]
        for view in ("samples", "train", "compare", "history"):
            page.goto(base + "/training/" + corpus_id + "/" + view)
            nav = page.get_by_role("navigation", name="Training set")
            expect(nav).to_be_visible()
            for label in ("Samples", "Train", "Validate", "History"):
                expect(nav.get_by_role("link", name=label, exact=True)).to_be_visible()
    finally:
        page.close()
    print(f"PASS training set tabs {width}px", flush=True)


def verify_compact_views(browser: Browser, base: str) -> None:
    for width, height in ((390, 844), (834, 1112)):
        page = browser.new_page(
            viewport={"width": width, "height": height}, locale="en-US"
        )
        page.set_default_timeout(10000)
        try:
            page.goto(base + "/")
            menu = page.get_by_test_id("studio-menu")
            expect(menu).to_be_visible()
            menu.click()
            dialog = page.get_by_role("dialog", name="Menu")
            expect(dialog).to_be_visible()
            for label in ("Library", "Training", "Settings"):
                expect(dialog.get_by_role("link", name=label, exact=True)).to_be_visible()
            page.goto(base + "/settings")
            switch = page.get_by_role("combobox", name="Settings section")
            expect(switch).to_be_visible()
            switch.select_option("integrations")
            page.wait_for_url("**/settings/integrations")
            expect(switch).to_have_value("integrations")
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        finally:
            page.close()
    print("PASS compact navigation menu and settings switch at mobile and tablet", flush=True)


def verify_classic_review_delivery(browser: Browser, base: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    copy = "The harbor closed early, and the ferry waited for the tide."
    item = {
        "deliverable_id": "delivery-sample", "version": "v1",
        "title": "Harbor copy", "kind": "article",
        "summary": "A delivery waiting for review", "number": None,
        "aspects": {}, "open": [], "can_close": True,
        "line": None, "at": None, "review_prompt": "Read the copy.", "source": None,
    }
    detail = {
        **item, "copy": copy, "copy_path": "deliverables/harbor.md",
        "sha256": None, "parts": [], "flags": [], "dismissals": [],
        "verdicts": [], "critiques": [], "dispositions": [],
    }

    def fulfill(route):
        path = route.request.url.split("?")[0]
        if path.endswith("/owners"):
            body = []
        elif path.endswith("/items"):
            body = {"owner": "local", "count": 1, "items": [item], "trust": {}}
        else:
            body = detail
        route.fulfill(status=200, content_type="application/json", body=json.dumps(body))

    page.route("**/api/v1/review/**", fulfill)
    try:
        page.goto(base + "/classic/review")
        expect(page.get_by_test_id("page-review")).to_be_visible()
        rendered = page.get_by_test_id("review-copy")
        expect(rendered).to_be_visible()
        expect(rendered).to_have_text(copy)
    finally:
        page.close()
    print(f"PASS classic review exact delivered copy {width}px", flush=True)


def verify_declaration_retry(browser: Browser, base: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    calls = []

    def fail(route):
        calls.append(route.request.url)
        route.fulfill(
            status=503, content_type="application/json",
            body='{"error":"validation unavailable"}',
        )

    page.route("**/api/v1/prose/declarations/validate", fail)
    try:
        page.goto(base + "/declarations")
        alert = page.get_by_role("alert")
        expect(alert).to_be_visible()
        retry = alert.get_by_role("button", name="Retry validation")
        expect(retry).to_be_visible()
        with page.expect_request("**/api/v1/prose/declarations/validate"):
            retry.click()
        expect(alert).to_be_visible()
        assert len(calls) >= 2
    finally:
        page.close()
    print(f"PASS declaration validation failure retry {width}px", flush=True)


def verify_variation_candidate(browser: Browser, base: str, width: int) -> None:
    page = browser.new_page(viewport={"width": width, "height": 900}, locale="en-US")
    page.set_default_timeout(10000)
    candidate = "The river carried the last light past the empty piers."
    generation = {
        "session": {"id": "session-sample", "status": "open",
                    "pinned": [], "rejected": []},
        "round": {},
        "candidates": [{
            "id": "candidate-sample", "text": candidate,
            "eligibility": {"eligible": True}, "measurements": {},
        }],
        "selected": None,
    }

    def fulfill(route):
        route.fulfill(status=200, content_type="application/json",
                      body=json.dumps(generation))

    page.route("**/api/v1/prose/generate", fulfill)
    try:
        page.goto(base + "/variation")
        subject = page.get_by_test_id("variation-subject")
        expect(subject).to_be_visible()
        subject.fill("A quiet ferry crossing")
        page.get_by_role("button", name="Generate", exact=True).click()
        card = page.locator('[aria-label^="Candidate"]').first
        expect(card).to_be_visible()
        expect(card).to_contain_text(candidate)
    finally:
        page.close()
    print(f"PASS variation candidate returned for comparison {width}px", flush=True)


def verify_restore(page, base):
    """Review the actual download, verify rollback, then confirm once."""
    projects = base + "/api/v1/studio/projects"

    def total():
        return page.request.get(projects, fail_on_status_code=True).json()["total"]

    before = total()
    page.goto(base + "/settings/backup")
    with page.expect_download() as saved:
        page.get_by_role("button", name="Back up library").click()
    page.locator("input[type=file]").set_input_files(saved.value.path())
    add = page.get_by_role("button", name="Add copies to library")
    expect(add).to_have_count(0)
    with page.expect_response("**/settings/restore-preview") as checked:
        page.get_by_role("button", name="Review restore").click()
    assert checked.value.ok
    expect(page.get_by_text(f"{before} projects ·", exact=False)).to_be_visible()
    expect(add).to_be_visible()
    assert total() == before
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    with page.expect_response("**/settings/restore") as committed:
        add.click()
    assert committed.value.ok
    assert re.fullmatch('"[0-9a-f]{64}"', committed.value.request.headers["if-match"])
    page.reload()
    assert total() == before * 2
    print("PASS rollback before confirmation and verified restore", flush=True)

def verify_classic_controls(page, base):
    """The action strip must never intercept taps on the manuscript tools."""
    page.goto(base + "/classic")
    page.get_by_test_id("page-classic").wait_for()
    controls = page.locator(
        ".studio-brand, .topbar-save, .small-select, .mobile-actionbar > button"
    )
    expect(page.locator(".small-select").first).to_be_visible()
    for control in controls.all():
        if not control.is_visible():
            continue
        box = control.bounding_box()
        assert box and min(box["width"], box["height"]) >= 44, box
        if control.is_enabled():
            control.click(trial=True)
