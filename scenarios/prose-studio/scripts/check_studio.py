"""Repeat the V5 acceptance journey with synthetic data on a disposable server."""

import argparse
import json
import os
import subprocess
import tempfile
import time
import uuid
from itertools import product
from pathlib import Path
import requests
from playwright.sync_api import sync_playwright, expect

ROOT = Path(__file__).resolve().parents[1]


def seed(url, count):
    def post(path, body, gen=None):
        h = {"Idempotency-Key": str(uuid.uuid4())}
        if gen is not None:
            h["If-Match"] = f'"{gen}"'
        r = requests.post(url + "/api/v1/" + path, json=body, headers=h)
        assert r.ok, r.text
        return r.json()

    for project in reversed(
        json.loads((ROOT / "scripts/fixtures/writing-library.json").read_text())
    ):
        x = post("studio/projects", project)
        p = x["pieces"][-1]
        path = "studio/pieces/" + p["id"]
        if project["title"] == "The Salt Line":
            post(
                path + "/notes",
                {"text": "How old was Nell at the funeral?", "quote": "I was eleven."},
                p["generation"],
            )
        elif project["title"] in ("Foreshore letters", "Studio Mail"):

            def save(generation, changes):
                response = requests.put(
                    url + "/api/v1/" + path + "/working",
                    json=changes,
                    headers={"If-Match": f'"{generation}"'},
                )
                response.raise_for_status()
                return response.json()

            saved = save(p["generation"], {"reviewed": True})
            if project["title"] == "Foreshore letters":
                save(
                    saved["generation"],
                    {"text": saved["text"].replace("bukcet", "bucket")},
                )
    for art, name in enumerate(["Field journals", "Dispatches", "Sunday letters"]):
        c = post(
            "models/corpora",
            dict(
                art=art,
                kind=["Field notes", "Articles", "Newsletters"][art],
                name=name,
                description="Writing for the weekly coastal dispatch",
                authorId="nell",
                sourceKind="manual",
            ),
        )

    # Exercise membership and planning only. Never submit these samples for training.
    session = requests.Session()
    for n, (weather, place, thing) in enumerate(
        product(
            ["rain", "snow", "sun", "sea mist", "frost", "storm", "wind"],
            [
                "harbor",
                "pier",
                "jetty",
                "shipyard",
                "promenade",
                "station",
                "fish market",
                "bay",
            ],
            [
                "bicycle",
                "rowing boat",
                "red lantern",
                "tin pail",
                "oilskin",
                "lobster pot",
                "seabird",
                "broken clock",
            ],
        )
    ):
        if n >= count:
            break
        text = f"By the time the {weather} reached the {place}, the last ferry was gone. Someone had left a {thing} on the steps.\n\nI sat down next to it. There was still an hour of light."
        sample = dict(
            title=f"The {thing} at the {place}",
            text=text,
            sourceKind="manual",
            authorId="nell",
            sourceId=f"sunday-{n}",
            use="holdout" if n % 8 == 7 else "train",
            rights="own",
            evidence="Synthetic local test material only",
            localInference=True,
        )
        r = session.post(
            url + "/api/v1/models/corpora/" + c["id"] + "/samples",
            headers={
                "If-Match": str(c["revision"]),
                "Idempotency-Key": str(uuid.uuid4()),
            },
            json=sample,
        )
        assert r.ok, r.text
        c = r.json()
    assert c["total"] == count


def journey(b, url, root, width, record):
    events = []
    size = dict(width=width, height=960 if width > 500 else 844)
    ctx = b.new_context(
        viewport=size,
        **(
            dict(record_video_dir=str(root / "films"), record_video_size=size)
            if record
            else {}
        ),
    )
    p = ctx.new_page()
    p.set_default_timeout(10000)
    p.on("console", lambda e: events.append(e.text) if e.type == "error" else None)
    p.on("pageerror", lambda e: events.append(str(e)))
    p.on(
        "response",
        lambda r: events.append(str(r.status) + r.url) if r.status >= 400 else None,
    )

    def pause(n=1):
        p.wait_for_timeout(n * (1100 if record else 230))

    def click(selector):
        l = p.locator(selector).first if isinstance(selector, str) else selector.first
        l.hover()
        p.wait_for_timeout(180 if record else 20)
        l.click()

    def shot(name):
        pause()
        p.evaluate("document.fonts.ready")
        assert p.evaluate("document.documentElement.scrollWidth<=innerWidth"), name
        p.screenshot(path=str(root / f"{width}-{name}.png"))
        print(name, flush=True)

    def text(t):
        return p.get_by_text(t, exact=True)

    try:
        p.goto(url)
        expect(p.locator(".booklet")).to_have_count(8)
        expect(p.locator(".next-thread")).to_contain_text("How old was Nell")
        shot("shelf")
        pause()
        click(".next-thread")
        p.wait_for_selector("#body")
        assert "Low water" in p.locator("h1").inner_text()
        shot("write")
        pause()
        body = p.input_value("#body")
        route = "/pieces/" + p.url.split("/pieces/")[1].split("/")[0]
        api = url + "/api/v1/studio"

        def goto(view):
            p.goto(url + route + "/" + view)

        if width > 1000:
            click(".rvLink")
            p.locator("#rvNote").press_sequentially(
                "Keep her age. Simplify the description of the plates.",
                delay=40 if record else 1,
            )
            shot("feedback")
            p.fill(
                "#rvText",
                body.replace("eleven", "nine").replace("tea towels", "cloths"),
            )
            click(".rvSheet button")
            p.wait_for_selector(".rvChange")
            shot("compare")
            click(".rvChange")
            pause()
            p.reload()
            assert p.locator(".rvChange").first.get_attribute("aria-pressed") == "false"
            pause()
            click("#rvFoot button")
            p.wait_for_selector("#body")
            assert "cloths" in p.input_value("#body") and "eleven" in p.input_value(
                "#body"
            )
            assert requests.get(api + route).json()["text"] == p.input_value("#body")
            shot("applied")
            click("#rvReceipt a")
            p.wait_for_selector("#rvDiff")
            shot("versions")
            click(".rvAll")
            pause()
            click("#rvFoot button")
            p.wait_for_selector("#body")
            assert p.input_value("#body") == body
            shot("restored")
            goto("proof?mode=Return")
            p.wait_for_selector(".pfSeal")
            shot("proof")
            click(".edRelease summary")
            p.fill("#edDecision", "Read twice. Kept the original wording.")
            click(".edRelease button")
            p.wait_for_timeout(500)
            assert (
                requests.get(api + route).json()["reviewNote"].startswith("Read twice.")
            )
            goto("export")
            shot("export")
            with p.expect_download() as dl:
                click(".page button.primary")
            assert Path(dl.value.path()).read_text() == body
            pause()
        else:
            click(".rvLink")
            p.wait_for_selector("#rvNote")
            shot("feedback")
            p.go_back()
            p.wait_for_selector("#body")
            click('a[href$="/proof"]:visible')
            shot("proof")

        def nav(name):
            if p.locator(".mast .mobile").is_visible():
                click(".mast .mobile")
                click(p.locator("dialog[open]").get_by_text(name, exact=True))
            else:
                click(p.locator(".mast").get_by_text(name, exact=True))

        nav("Training")
        p.wait_for_selector(".tx-entry")
        shot("training")
        click(text("Sunday letters"))
        p.wait_for_selector("text=Add samples")
        shot("samples")
        click(text("Train →"))
        pause()
        shot("plan")
        nav("Settings")
        p.wait_for_selector(".st-page")
        if not p.locator("#st-switch").is_visible():
            click(text("Integrations"))
        else:
            p.select_option("#st-switch", "integrations")
        shot("settings")
        if width > 1000:
            click(".mast button.wide")
        click(".mast .brand")
        expect(p.locator(".booklet")).to_have_count(8)
        expect(p.locator(".next-thread")).to_contain_text("How old was Nell")
        shot("return")
        pause()
        assert not events, events
        print("PASS", flush=True)
    finally:
        ctx.close()
        if record:
            print(p.video.path())


def restricted_storage(browser, base):
    # 1440 x 960 at 200% page zoom has a 720 x 480 CSS viewport.
    ctx = browser.new_context(
        viewport=dict(width=720, height=480), device_scale_factor=2
    )
    ctx.add_init_script("""
        for (const key of ["localStorage", "sessionStorage"]) {
            Object.defineProperty(window, key, {get() {throw new DOMException("Denied", "SecurityError")}});
        }
    """)
    p = ctx.new_page()
    errors = []
    p.on("pageerror", lambda e: errors.append(str(e)))
    p.set_default_timeout(10000)
    try:
        p.goto(base)
        p.locator(".next-thread").click()
        field = p.locator("#body")
        field.wait_for()
        assert p.evaluate("document.documentElement.scrollWidth<=innerWidth")
        sample = "The harbour was quiet. A boat crossed the bay. " * 500
        field.fill(sample)
        field.evaluate("""el => {
            window.timings = [];
            el.addEventListener("input", e => {
                const start = e.timeStamp;
                requestAnimationFrame(() => requestAnimationFrame(() =>
                    timings.push(performance.now() - start)));
            });
        }""")
        suffix = "The ferry leaves on time, even in fog. "
        field.press_sequentially(suffix, delay=45)
        p.wait_for_function("n => timings.length >= n", arg=len(suffix))
        times = sorted(p.evaluate("timings"))
        print(
            "Input to second frame, ms p95",
            round(times[int(len(times) * 0.95)], 1),
            "keys",
            len(times),
            "characters",
            len(sample),
        )
        assert field.input_value() == sample + suffix
        p.wait_for_timeout(2000)
        p.reload()
        expect(field).to_have_value(sample + suffix)
        assert not errors, errors
        print("PASS restricted storage and zoom")
    finally:
        ctx.close()


def settings_landscape(browser, base):
    """The section switch must survive rotation into a short, wide viewport."""
    page = browser.new_page(viewport={"width": 844, "height": 390}, locale="en-US", has_touch=True)
    try:
        page.goto(base + "/settings")
        switch = page.get_by_role("combobox", name="Settings section")
        expect(switch).to_be_visible()
        assert switch.bounding_box()["height"] >= 44
        switch.select_option("integrations")
        page.wait_for_url("**/settings/integrations")
        expect(switch).to_have_value("integrations")
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    finally:
        page.close()


def legacy_theme_select(browser, base):
    """The AppShell theme Select must not clip its value on a coarse pointer."""
    ctx = browser.new_context(
        viewport={"width": 390, "height": 844},
        locale="en-US",
        has_touch=True,
        is_mobile=True,
    )
    page = ctx.new_page()
    try:
        page.goto(base + "/overview")
        value = page.get_by_test_id("theme-select").locator(
            "[data-rcl-select-value]"
        )
        expect(value).to_be_visible()
        geometry = value.evaluate(
            """el => {
                const style = getComputedStyle(el);
                return {
                    client: el.clientHeight,
                    scroll: el.scrollHeight,
                    font: parseFloat(style.fontSize),
                    line: parseFloat(style.lineHeight),
                };
            }"""
        )
        assert geometry["scroll"] <= geometry["client"], geometry
        assert geometry["line"] >= geometry["font"], geometry
    finally:
        ctx.close()
    print("PASS coarse-pointer theme select", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dist", type=Path)
    parser.add_argument("output", type=Path)
    modes = parser.add_mutually_exclusive_group()
    modes.add_argument("--record", action="store_true")
    modes.add_argument(
        "--experience", action="store_true",
        help="Check declared page states instead of recording a journey",
    )
    args = parser.parse_args()
    args.output.mkdir(parents=True, exist_ok=True)
    dist = args.dist
    root = Path(__file__).resolve().parents[1]
    with tempfile.TemporaryDirectory(prefix="prose-editor-") as folder:
        (Path(folder) / "dist").symlink_to(
            dist.resolve(strict=True), target_is_directory=True
        )
        marker = Path(folder) / "url"
        with subprocess.Popen(
            [
                "go",
                "test",
                "-count=1",
                "-timeout=10m",
                "-run",
                "^TestBrowserDesk$",
                ".",
            ],
            cwd=root / "api",
            env={**os.environ, "PROSE_BROWSER_TEST_DIR": folder},
        ) as server:
            try:
                while not marker.is_file():
                    if server.poll() is not None:
                        raise RuntimeError("Browser fixture failed to start")
                    time.sleep(0.1)
                base = marker.read_text()
                if not args.experience:
                    seed(base, 448 if args.record else 16)
                with sync_playwright() as playwright:
                    browser = playwright.chromium.launch(
                        executable_path=os.environ.get("CHROMIUM_BIN")
                    )
                    settings_landscape(browser, base)
                    legacy_theme_select(browser, base)
                    if args.experience:
                        from check_experience import check_experience

                        check_experience(browser, base)
                    else:
                        for width in (1440, 390, 320, 820):
                            journey(
                                browser,
                                base,
                                args.output,
                                width,
                                args.record and width in (1440, 390),
                            )
                        restricted_storage(browser, base)
                    browser.close()
            finally:
                marker.unlink(missing_ok=True)
            if server.wait():
                raise RuntimeError("Browser fixture failed")


if __name__ == "__main__":
    main()
