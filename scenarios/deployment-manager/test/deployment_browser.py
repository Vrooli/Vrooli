"""Browser contract for the release workspace in TestStreetBrowser."""
import json
import re
from urllib.parse import urlsplit

from playwright.sync_api import expect


def run(browser, width, origin, tmp, out, encode):
    size = dict(width=width, height=900 if width > 700 else 844)
    page = browser.new_page(viewport=size, record_video_dir=tmp,
                            record_video_size=size, has_touch=width < 700,
                            service_workers="block")
    if width == 320:
        page.emulate_media(color_scheme="dark", reduced_motion="reduce")
        page.add_init_script('localStorage.setItem("nashira.theme", "dark")')
    page.set_default_timeout(12000)
    errors, calls = [], []
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("response", lambda r: calls.append([r.request.method, urlsplit(r.url).path, r.status]))
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin+"/") else r.abort())

    def tap(name):
        control = page.get_by_role("button", name=re.compile(name, re.I)).first
        if width < 700:
            control.tap()
        else:
            control.click()
        page.wait_for_timeout(300)

    def shot(name):
        page.wait_for_timeout(900)
        print(name, page.url, flush=True)
        assert page.locator("main").evaluate("el => el.scrollWidth <= el.clientWidth + 1"), name
        page.screenshot(path=out / f"{name}-{width}.png")

    try:
        page.goto(origin)
        expect(page.locator(".sky")).to_be_visible()
        shot("street")
        tap("^Queue")
        shot("queue")
        tap("^Deploy$")
        shot("deploy")
        tap("^Landing page")
        expect(page.get_by_role("heading", name="vrooli.com",exact=True)).to_be_visible()
        expect(page.locator(".stub")).to_contain_text("Live", timeout=21000)
        shot("website")
        tap("^Customer checks")
        shot("checks")
        tap("^Website$")
        tap("^Staging")
        shot("staging")
        tap("^Deploy$")
        tap("^Connect another website")
        page.get_by_placeholder("https://vrooli.com").fill("https://vrooli.com")
        shot("connect")
        tap("^Deploy$")
        tap("^Agent plugin")
        tap("system-monitor")
        expect(page.get_by_text("vega-snapshot",exact=False)).to_be_visible()
        shot("plugin")
        tap("^Deploy$")
        tap("^Set up stores")
        expect(page.locator(".shortcut").first).to_be_visible()
        shot("stores")
        tap("^Resolve together")
        tap("^Set up Google Play sign-in")
        expect(page.get_by_text("Sign in on the store’s site")).to_be_visible()
        page.get_by_text("Connect a private login").click()
        shot("provider")
        tap("^Hide account setup")
        tap("^Do it myself")
        tap("^Open setup")
        expect(page.get_by_role("heading", name="Developer account",exact=True)).to_be_visible()
        shot("manual")
        tap("^Store setup$")
        tap("^Deploy$")
        page.locator(".delivery-option.desktop").click()
        version = page.get_by_label("Release version")
        expect(version).to_be_editable()
        version.fill("1.4.2")
        for name in ["Linux", "Windows", "macOS", "Android", "iOS"]:
            page.get_by_role("checkbox",name=name,exact=True).check()
        shot("devices")
        tap("^Build 5 targets")
        expect(page.locator(".track")).to_have_count(6)
        expect(page.locator(".track").first).to_contain_text("Bundle")
        shot("building")
        tap("^Pause animation")
        tap("^Resume animation")
        page.locator(".track").nth(1).click()
        shot("windows")
        tap("^Back to Street")
        tap("^Building")
        page.get_by_role("button", name="Review release").wait_for(timeout=24000)
        shot("finished")
        tap("^Review release")
        expect(page.get_by_text("Integration", exact=False).first).to_be_visible()
        expect(page.get_by_role("link",name="Google Play setup")).to_be_visible()
        expect(page.get_by_role("link",name="App Store setup")).to_be_visible()
        page.get_by_text("Review desktop downloads separately").click()
        page.get_by_role("checkbox",name="Windows",exact=True).uncheck()
        page.get_by_role("checkbox",name="macOS",exact=True).uncheck()
        shot("mixed")
        tap("^Review selected downloads")
        expect(page.get_by_text("Downloads · Linux")).to_be_visible()
        expect(page.get_by_text("Integration",exact=False).first).to_be_visible()
        shot("review")
        tap("^Continue with exceptions")
        shot("exceptions")
        tap("^All checks$")
        tap("^Resolve")
        page.locator("textarea").fill("Check sign-in on Windows. Keep the release private.")
        shot("agent")
        tap("^Review access")
        shot("access")
        assert not errors, errors
        assert not [c for c in calls if c[2] >= 400], calls
        assert any(m == "POST" and path == "/api/v1/builds" and code < 300 for m,path,code in calls)
    except Exception:
        page.screenshot(path=out / f"failure-{width}.png")
        print(page.locator("body").inner_text()[:1600],errors,flush=True)
        raise
    finally:
        (out/f"requests-{width}.json").write_text(json.dumps(calls,indent=2))
        page.close()
    encode(page, f"deployment-{width}.mp4")
