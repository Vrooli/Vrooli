"""Exercise the built UI against TestStreetBrowser's private HTTP server."""
from pathlib import Path
from datetime import date, timedelta
from tempfile import TemporaryDirectory
from urllib.parse import urlsplit
import json
import os
import re
import subprocess
import sys

from playwright.sync_api import expect, sync_playwright

origin = sys.argv[1]
assert urlsplit(origin).hostname == "127.0.0.1"
out = Path(sys.argv[2])
out.mkdir(parents=True, exist_ok=True)
caption = "Plan dinner and shop for the week"
store_caption = "Plan a week of dinners"


def walk(browser, width, height, temp):
    size = dict(width=width, height=height)
    page = browser.new_page(viewport=size, record_video_dir=temp, record_video_size=size,
                            service_workers="block", has_touch=width < 600)
    page.set_default_timeout(12000)
    errors = []
    calls = []
    page.on("pageerror", lambda e: errors.append(str(e)))

    def response(r):
        path = urlsplit(r.url).path
        if path.startswith("/assets/"):
            return
        calls.append([r.request.method, path, r.status])
        if r.status >= 400:
            errors.append([path, r.status])

    page.on("response", response)
    page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin + "/") else r.abort())

    def shot(name):
        page.wait_for_timeout(600)
        assert page.locator("#app").bounding_box()["width"] <= width
        assert page.locator("main").evaluate("e=>e.scrollWidth<=e.clientWidth+1")
        page.screenshot(path=out / f"{name}-{width}.png")

    def tap(locator):
        if width < 600:
            locator.tap()
        else:
            locator.click()
        page.wait_for_timeout(290)

    def hold(control):
        if width < 600:
            touch = page.context.new_cdp_session(page)
            box = control.bounding_box()
            point = dict(x=box['x']+box['width']/2, y=box['y']+box['height']/2)
            touch.send("Input.dispatchTouchEvent", dict(type="touchStart", touchPoints=[point]))
            page.wait_for_timeout(1250)
            touch.send("Input.dispatchTouchEvent", dict(type="touchEnd", touchPoints=[]))
        else:
            control.hover()
            page.mouse.down()
            page.wait_for_timeout(1250)
            page.mouse.up()

    def button(name):
        return page.get_by_role("button", name=name, exact=True)

    def tab(name):
        tap(page.get_by_role("navigation").get_by_role("button", name=name, exact=True))

    try:
        stores = os.getenv("NASHIRA_BROWSER_STORES") and os.getenv("NASHIRA_BROWSER_REVIEW")
        if stores:
            page.goto(origin + "/?page=stores&app=nutrition-planner&profile=nooch&shop=play")
        else:
            page.goto(origin)
            expect(page.get_by_test_id("shop-door")).to_have_count(9)
        if stores:
            from store_tracking import exercise_tracking
            exercise_tracking(page, tap, button, shot)
        elif os.getenv("NASHIRA_BROWSER_PLUGIN"):
            tap(button("AI directories Add"))
            expect(page.get_by_test_id("shop-heading")).to_have_text("AI directories")
            tap(page.get_by_role("link",name="Review package"))
            expect(button("Make local package")).to_be_enabled()
            shot("plugin-setup")
            revision=page.locator("#plugin-revision")
            revision.fill("not-a-commit")
            expect(button("Make release package")).to_be_disabled()
            revision.fill("")
            if width < 600:
                tap(button("Make local package"))
            else:
                button("Make local package").press("Enter")
            expect(page.get_by_text("Installed twice.",exact=False)).to_be_visible()
            page.reload()
            expect(page.get_by_text("fedcba9876543210", exact=True)).to_be_visible()
            assert not any(r[1].endswith("/open") for r in calls)
            shot("plugin-private")
            page.evaluate("localStorage.setItem('nashira.theme','dark')")
            page.reload()
            expect(page.get_by_text("fedcba9876543210", exact=True)).to_be_visible()
            tap(page.get_by_text("Try it in an assistant"))
            expect(page.get_by_text("scenario-to-plugin package show fedcba9876543210")).to_be_visible()
            shot("plugin-private-dark")
            with page.expect_download() as saved:
                tap(page.get_by_role("link", name="Download private package"))
            assert saved.value.suggested_filename == "plugin-fedcba9876543210.tar.gz"
            assert saved.value.path().read_bytes() == b"private test package"
            tap(page.get_by_role("link",name="View AI directories"))
            tap(button("Check requirements"))
            expect(page.get_by_text("The saved package matches.",exact=False)).to_be_visible()
            publish = button("Hold to open")
            publish.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
            expect(page.locator(".terms")).to_contain_text("registry.example/v2/team/nooch/manifests/stable")
            shot("package")
            tap(publish)
            assert not any(r[1].endswith("/open") for r in calls)
            with page.expect_response(lambda r:urlsplit(r.url).path=="/api/v1/shops/dir/open") as changed:
                hold(publish)
            assert changed.value.json()["state"]=="waiting", changed.value.text()
            expect(publish).to_have_count(0)
            expect(page.locator(".ft")).to_contain_text("Waiting")
            shot("waiting")
            tap(button("Check the public copy"))
            expect(page.locator(".ft")).to_contain_text("Listed")
            expect(page.locator(".bigfac .tag")).to_contain_text("LISTED")
            page.reload()
            expect(page.locator(".ft")).to_contain_text("Listed")
            expect(page.locator(".bigfac .tag")).to_contain_text("LISTED")
            expect(publish).to_have_count(0)
            expect(button("Hold to close")).to_have_count(0)
            panel = page.get_by_role("region", name="Agent plugin")
            for text in ("Registry listing confirmed", "Install the listed package", "Find the tool", "Verify a result"):
                expect(panel.get_by_text(text, exact=True)).to_be_visible()
            expect(page.get_by_text("Pays", exact=True)).to_have_count(0)
            expect(page.get_by_text("separate test checkout", exact=False)).to_have_count(0)
            assert not any(r[1].endswith("/shopper/walk") for r in calls), calls
            shot("listed")
            panel.evaluate("e=>e.scrollIntoView({block:'start',behavior:'instant'})")
            shot("assistant-checks")
            tap(button("The street"))
            expect(button("AI directories Listed")).to_be_visible()
            shot("listing-street")
        elif os.getenv("NASHIRA_BROWSER_REVIEW"):
            tap(button("Chrome Ready to send"))
            submit=button("Hold to send for review")
            publish=button("Hold to open")
            expect(submit).to_be_enabled()
            expect(publish).to_have_count(0)
            decision=page.locator(".store-review")
            decision.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
            shot("send-to-store")
            tap(submit)
            assert not any(r[1].endswith("/submit") for r in calls)
            def decide(control, action, expected):
                control.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
                with page.expect_response(lambda r:urlsplit(r.url).path=="/api/v1/shops/chrome/"+action) as changed:
                    hold(control)
                assert changed.value.json()["state"]==expected, changed.value.text()
            decide(submit,"submit","in_review")
            expect(decision).to_contain_text("With Google for review")
            expect(publish).to_have_count(0)
            shot("in-review")
            page.reload()
            expect(decision).to_contain_text("With Google for review")
            tap(button("Check the public copy"))
            expect(publish).to_be_enabled()
            expect(submit).to_have_count(0)
            decision.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
            shot("ready")
            decide(publish,"open","waiting")
            expect(decision).to_contain_text("Waiting for the public listing")
            expect(publish).to_have_count(0)
            tap(button("Check the public copy"))
            expect(page.locator(".install-check")).to_be_visible()
            expect(page.locator(".ft")).to_contain_text("Listed")
            expect(page.locator(".bigfac .tag")).to_contain_text("LISTED")
            shot("listed")
        elif os.getenv("NASHIRA_BROWSER_ACTIVITY"):
            heading = page.get_by_test_id("street-heading")

            def expect_aquila(open_shops):
                if os.getenv("NASHIRA_BROWSER_CAPTURES") == "1":
                    expect(heading).to_have_text(f"Aquila is open in {open_shops} shops")
                else:
                    # Without the captured Linux walk, each open shop still
                    # needs a first walk. Show the count under that warning.
                    expect(heading).to_have_text("No shopper walk for Aquila")
                    expect(page.locator(".hd p")).to_contain_text(f"Open in {open_shops} shops.")

            expect(heading).to_have_text("shop.example is live")
            sales = button("$39.21 after fees this month")
            expect(sales).to_be_visible()
            expect(page.get_by_text("Nooch 1.4.0 stopped itself", exact=True)).to_be_visible()
            shot("busy")
            tap(button("See why"))
            expect(page.get_by_role("heading", name="1.4.0 is stopped", exact=True)).to_be_visible()
            expect(page.get_by_text("The stable version is 1.3.0.")).to_be_visible()
            expect(page.get_by_text("Check the repair")).to_be_visible()
            assert "profile=nooch" in page.url
            assert ["GET", "/api/v1/shops/linux/trial", 200] in calls
            assert all(method == "GET" for method, path, _ in calls if "/shops/" in path)
            shot("trial-stopped")
            tab("Street")
            tap(page.get_by_test_id("app-tray").get_by_role("button", name="Nooch"))
            tap(page.get_by_role("button", name=re.compile("^Downloads Ready")))
            expect(page.locator(".walk-report")).to_contain_text("The website lists 1.3.0 as stable.")
            expect(page.get_by_label("Website updates")).to_contain_text("2 of 10")
            expect(button("Hold to open")).to_have_count(0)
            shot("website-back")
            tap(button("Review versions"))
            assert "profile=nooch" in page.url
            notes = page.get_by_label("Release notes")
            changes = "Move a meal by dragging it.\nKeep your shopping list offline.\nOpen your saved week again."
            notes.fill(changes)
            tap(button("Preview update"))
            expect(page.get_by_role("heading", name="Nooch 1.5.0 is ready")).to_be_focused()
            expect(page.locator(".version-preview li")).to_have_count(3)
            expect(page.get_by_text("Original group of 10",exact=False)).to_be_visible()
            send = button("Hold to send the fix")
            expect(send).to_be_disabled()
            shot("version-ready")
            tap(page.get_by_text("Check the file",exact=True))
            expect(page.locator(".version-review-actions code")).to_have_text("sha256:" + "a"*64)
            tap(button("Edit notes"))
            expect(notes).to_have_value(changes)
            tap(page.get_by_role("checkbox",name=re.compile("The stable app")))
            expect(send).to_be_enabled()
            expect(button("Everyone")).to_have_count(0)
            assert all(method == "GET" for method, path, _ in calls if "/shops/" in path)
            tap(page.get_by_role("group", name="Apps").get_by_role("button", name="Aquila"))
            expect(page.get_by_role("heading", name="1.3.0 is with the first group")).to_be_visible()
            progress = page.get_by_role("group", name="Trial progress")
            for value in ("8 of 10", "6 of 8", "2 pending", "On hold"):
                expect(progress.get_by_text(value, exact=True)).to_be_visible()
            expect(button("Hold to stop the trial")).to_be_visible()
            expect(button("Hold to send to everyone")).to_have_count(0)
            expect(page.get_by_text("Current stable version")).to_be_visible()
            expect(page.get_by_text("No recorded releases.")).to_have_count(0)
            expect(page.get_by_text("1.2.0 available now").first).to_be_visible()
            shot("trial-active")
            tab("Street")
            tap(page.get_by_test_id("app-tray").get_by_role("button", name="All apps"))
            tap(page.locator(".need").filter(has_text="Nooch · 2 messages need an answer").get_by_role("button", name="Read messages"))
            expect(page.get_by_role("heading", name="2 messages need an answer")).to_be_visible()
            assert "app=nutrition-planner" in page.url
            expect(page.get_by_text("Refund · Nooch", exact=True)).to_be_visible()
            refusal = page.get_by_text("Before asking for another review")
            expect(refusal).to_be_visible()
            shot("messages")
            refusal.scroll_into_view_if_needed()
            shot("refusal")
            tap(page.get_by_role("link", name="Open App Store refusal"))
            expect(page.get_by_test_id("shop-heading")).to_have_text("App Store")
            expect(button("Read store refusal ↓")).to_be_visible()
            expect(page.get_by_text("Refund · Nooch", exact=True)).to_have_count(0)
            expect(page.locator(".ft")).to_contain_text("Last shop status · Stuck")
            shot("apple-said-no")
            tap(button("Read store refusal ↓"))
            expect(page.get_by_role("heading",name="What the reviewer said")).to_be_focused()
            draft = page.get_by_label("Your answer to review", exact=True)
            reply = "We’re checking access with the reviewer account on the submitted build."
            draft.fill(reply)
            card = page.get_by_role("article").filter(has=draft)
            tap(card.get_by_label("Reply options"))
            with page.expect_response(lambda r: r.url.endswith("/business/people") and r.request.method == "PUT") as saved:
                tap(card.get_by_role("button", name="Save draft"))
            assert saved.value.ok
            page.reload()
            expect(draft).to_have_value(reply)
            tap(button("Read store refusal ↓"))
            expect(page.locator(".ft")).to_contain_text("Last shop status · Stuck")
            expect(draft).to_be_in_viewport()
            shot("shop-reply")
            tap(page.get_by_text("Check reviewer sign-in", exact=True))
            tap(button("I signed in on 1.2.0"))
            expect(button("Review reply ↓")).to_be_visible()
            page.reload()
            expect(page.locator(".walk-report")).to_contain_text("Manual sign-in confirmed")
            expect(page.locator(".ft")).to_contain_text("Last shop status · Stuck")
            shot("apple-fixed")
            tap(button("Review reply ↓"))
            expect(draft).to_have_value(reply)
            reply = "We signed in with the reviewer account on version 1.2.0. Could you try again with the details in App Store Connect?"
            draft.fill(reply)
            tap(card.get_by_label("Reply options"))
            tap(card.get_by_role("button", name="Save draft"))
            expect(card.get_by_text("Save draft",exact=True)).to_have_count(0)
            # The report belongs to a different workspace member and cannot
            # remove the App Store refusal or grant release authority.
            tap(page.get_by_text("Check on an iPhone", exact=True))
            page.get_by_label("Build version", exact=True).fill("1.2.0")
            page.get_by_label("Build SHA-256", exact=True).fill("f"*64)
            tap(button("Create check link"))
            link = page.get_by_role("link", name="View check")
            expect(link).to_be_visible()
            address = link.get_attribute("href")
            assert urlsplit(address).netloc == urlsplit(origin).netloc
            assert "page=device-check" in address and "f"*64 not in address
            tap(link)
            expect(page.get_by_text("Another workspace member", exact=False)).to_be_visible()
            expect(button("Save my observations")).to_have_count(0)
            page.set_extra_http_headers({"X-Test-Device-Observer":"second"})
            page.goto(address)
            page.get_by_label("Your display name").fill("Rosa")
            page.get_by_label("Phone OS version").fill("iOS 18")
            for key in ("install","launch","access","update"):
                page.locator(f'select[name="{key}"]').select_option("passed")
            page.locator('select[name="retained"]').select_option("failed")
            page.get_by_label("Version before updating").fill("1.1.0")
            tap(button("Save my observations"))
            expect(page.get_by_role("heading",name="Checked by Rosa")).to_be_visible()
            expect(page.locator("dd.failed")).to_have_text("Failed")
            page.set_extra_http_headers({})
            page.reload()
            expect(page.get_by_role("heading",name="Checked by Rosa")).to_be_visible()
            expect(button("Save my observations")).to_have_count(0)
            expect(page.locator("dd.failed")).to_have_text("Failed")
            shot("phone-observation")
            tap(button("← Back to shop"))
            expect(page.locator(".ft")).to_contain_text("Last shop status · Stuck")
            tap(page.get_by_text("Check on an iPhone",exact=True))
            page.get_by_label("Build version",exact=True).fill("1.2.1")
            page.get_by_label("Build SHA-256",exact=True).fill("e"*64)
            page.get_by_label("Compare with an earlier failure").select_option(index=1)
            tap(button("Create check link"))
            expect(link).to_have_count(2)
            page.set_extra_http_headers({"X-Test-Device-Observer":"second"})
            tap(link.first)
            expect(page.get_by_role("heading",name="Repair check")).to_be_visible()
            page.get_by_label("Your display name").fill("Rosa")
            page.get_by_label("Phone OS version").fill("iOS 18")
            page.locator('select[name="update"]').select_option("passed")
            page.get_by_label("Version before updating").fill("1.1.0")
            page.locator('select[name="retained"]').select_option("passed")
            tap(button("Save my observations"))
            expect(page.get_by_text("Failed → Worked",exact=True)).to_be_visible()
            page.set_extra_http_headers({})
            page.reload()
            comparison = page.get_by_text("Failed → Worked",exact=True)
            expect(comparison).to_be_visible()
            comparison.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
            shot("repair-check")
            tap(page.get_by_role("link",name="Original report · 1.2.0"))
            expect(page.locator("dd.failed")).to_have_text("Failed")
            tap(button("← Back to shop"))
            expect(page.locator(".ft")).to_contain_text("Last shop status · Stuck")
            assert calls.count(["POST","/api/v1/shopper/device-checks/report",200])==2
            tab("People")
            expect(draft).to_have_value(reply)
            tap(card.get_by_label("Reply options"))
            tap(card.get_by_role("button", name="Mark answered"))
            expect(page.get_by_text("Marked answered", exact=True)).to_be_visible()
            expect(page.get_by_role("heading", name="One message needs an answer")).to_be_visible()
            tab("Street")
            expect(page.get_by_text("Nooch · One message needs an answer", exact=True)).to_be_visible()
            tap(page.get_by_test_id("app-tray").get_by_role("button", name="All apps"))
            tap(sales)
            expect(page.get_by_role("heading", name="$39.21", exact=True)).to_be_visible()
            expect(page.get_by_text("$41.00 gross less $1.79 in processing fees", exact=True)).to_be_visible()
            expect(button("Aquila").locator("img")).to_be_visible()
            expect(button("Nooch")).to_be_visible()
            expect(page.locator(".fun")).to_contain_text("Aquila")
            expect(page.locator(".fun")).not_to_contain_text("web-console")
            shot("sales")
            tap(button("Test"))
            expect(page.get_by_role("heading", name="$99.00", exact=True)).to_be_visible()
            shot("test-payments")
            tap(button("Live"))
            tap(button("Aquila"))
            expect(page.get_by_role("heading", name="$27.86", exact=True)).to_be_visible()
            tab("People")
            expect(button("Aquila")).to_have_attribute("aria-pressed", "true")
            expect(page.get_by_role("img", name="2 out of 5 stars")).to_be_visible()
            expect(page.get_by_role("img", name="5 out of 5 stars")).to_be_visible()
            expect(page.get_by_text("Dana",exact=True)).to_be_visible()
            for rating in (2, 5):
                stars = page.get_by_role("img", name=f"{rating} out of 5 stars")
                colors = stars.locator("svg").evaluate_all("nodes => nodes.map(node => getComputedStyle(node).fill)")
                assert colors == ["rgb(224, 138, 0)"] * rating + ["rgb(224, 227, 242)"] * (5 - rating), colors
            expect(page.get_by_text("Share a dashboard with teammates", exact=True)).to_be_visible()
            shot("reviews")
            tap(button("Plan it"))
            title = "Aquila · Share a dashboard with teammates"
            expect(page.get_by_label("Plan title", exact=True)).to_have_value(title)
            if os.getenv("NASHIRA_PLANNER_DIST"):
                link = page.get_by_role("link", name="Open Plan Manager")
                expect(link).to_be_visible()
                target = urlsplit(link.get_attribute("href"))
                assert target.hostname == "127.0.0.1" and target.path == "/authoring"
                assert target.fragment == "title=Aquila%20%C2%B7%20Share%20a%20dashboard%20with%20teammates"
                expect(link).to_be_in_viewport(ratio=1)
                assert link.bounding_box()["y"] + link.bounding_box()["height"] <= height - (62 if width < 600 else 0)
                shot("plan-request")
                with page.expect_popup() as opened:
                    tap(link)
                planner = opened.value
                expect(planner.get_by_test_id("authoring-title-input")).to_have_value(title)
                planner.screenshot(path=out / f"plan-title-{width}.png")
                planner.close()
            else:
                expect(page.get_by_text("Plan Manager is unavailable.", exact=False)).to_be_visible()
            tap(button("Close"))
            page.locator("main").evaluate("e=>e.scrollTop=0")
            tap(button("Add a message"))
            expect(page.locator('select[name="app"]')).to_have_value("web-console")
            shot("compose")
            tap(button("Cancel"))
            tab("Street")
            expect_aquila(3)
            expect(button("$27.86 after fees this month")).to_be_visible()
            shot("aquila")
            tap(button("AI directories Building"))
            expect(page.locator(".siteW .pin")).to_have_count(6)
            expect(page.locator(".bh")).to_contain_text("checks passed")
            shot("building")
            tap(button("Letterbox. Needs you"))
            post = page.locator("#work-post")
            expect(post).to_be_focused()
            expect(post).to_be_in_viewport(ratio=1)
            assert post.bounding_box()["y"] >= 52
            expect(post).to_have_attribute("aria-expanded","true")
            expect(page.locator(".part.open")).to_contain_text("Add privacy")
            shot("building-letterbox")
            tap(button("Review listing"))
            expect(button("Answers")).to_have_attribute("aria-pressed","true")
            assert "app=web-console" in page.url
            page.go_back()
            expect(page.locator(".siteW .pin")).to_have_count(6)
            tap(button("The street"))
            tap(button("Chrome Listed"))
            expect(page.locator(".plate")).to_have_count(0)
            check = page.locator(".install-check")
            expect(check).to_contain_text("Version 1.2.0")
            expect(page.locator(".under h2").first).to_contain_text("Confirm installation")
            expect(page.get_by_role("heading", name="Before the next update")).to_be_visible()
            expect(check.locator("a")).to_have_attribute(
                "href", "https://chromewebstore.google.com/detail/" + "abcdefghijklmnop" * 2
            )
            check.evaluate("e => e.scrollIntoView({block:'center',behavior:'instant'})")
            expect(check).to_be_in_viewport(ratio=1)
            shot("chrome-install")
            tap(button("The street"))
            tap(page.get_by_role("button",name=re.compile("^Mac Stuck")))
            expect(page.get_by_test_id("shop-heading")).to_have_text("Mac")
            report = {"schema":"vrooli.desktop-package.v1","app":"web-console","shop":"mac","version":"1.2.0",
                      "status":"gatekeeper_refused","file":"main-executable","bytes":1024,"sha256":"9"*64,
                      "identity":"org.example.aquila","architecture":"arm64","created_at":"2026-01-01T00:00:00Z",
                      "checks":["bundle_identity","arm64","developer_id","hardened_runtime"]}
            page.get_by_label("Desktop package report").set_input_files({
                "name":"refusal.json","mimeType":"application/json","buffer":json.dumps(report).encode()})
            expect(page.get_by_text("Review before importing",exact=False)).to_be_visible()
            expect(button("See what to fix")).to_have_count(0)
            tap(button("Import report"))
            expect(button("See what to fix")).to_be_visible()
            page.reload()
            expect(page.locator(".walk-report")).to_contain_text("Gatekeeper refused the local build of 1.2.0.")
            shot("mac-refused")
            tap(button("See what to fix"))
            package = page.get_by_role("region",name="Desktop package")
            expect(package).to_be_focused()
            expect(package).to_contain_text("No ZIP was produced")
            expect(package).to_contain_text("notarization ticket")
            shot("mac-report")
            tap(page.get_by_text("Check on a Mac",exact=True))
            expect(page.get_by_text("Import a completed desktop package report",exact=False)).to_be_visible()
            expect(button("Create check link")).to_have_count(0)
            report.update(status="local_only",file="package.zip",sha256="8"*64,created_at="2026-02-01T00:00:00Z")
            report["checks"].extend(["stapled","gatekeeper"])
            page.get_by_label("Desktop package report").set_input_files({
                "name":"receipt.json","mimeType":"application/json","buffer":json.dumps(report).encode()})
            tap(button("Import report"))
            fingerprint = page.get_by_label("Build SHA-256",exact=True)
            expect(fingerprint).to_have_value("8"*64)
            expect(fingerprint).not_to_be_editable()
            tap(button("Create check link"))
            check = page.get_by_role("link",name="View check")
            expect(check).to_be_visible()
            page.set_extra_http_headers({"X-Test-Device-Observer":"second"})
            tap(check)
            page.get_by_label("Your display name").fill("Rowan")
            page.get_by_label("Computer OS version").fill("macOS 15")
            for key in ("clean_start","identity","integrity","install"):
                page.locator(f'select[name="{key}"]').select_option("passed")
            for key in ("no_warning","launch"):
                page.locator(f'select[name="{key}"]').select_option("failed")
            tap(button("Save my observations"))
            expect(page.get_by_role("heading",name="Checked by Rowan")).to_be_visible()
            page.set_extra_http_headers({})
            page.reload()
            expect(page.get_by_text("Warning shown",exact=True)).to_be_visible()
            expect(button("Save my observations")).to_have_count(0)
            expect(page.locator("dd.unchecked")).to_have_count(4)
            summary = page.locator(".device-check article dl")
            summary.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
            expect(summary).to_be_in_viewport(ratio=1)
            shot("desktop-observation")
            # One tester repeats the launch on a different OS. Only launch recurs.
            tap(button("← Back to shop"))
            tap(page.get_by_text("Check on a Mac",exact=True))
            expect(check).to_have_count(1)
            expect(page.get_by_text("Recurring issues",exact=True)).to_have_count(0)
            tap(button("Create check link"))
            expect(check).to_have_count(2)
            page.set_extra_http_headers({"X-Test-Device-Observer":"second"})
            tap(check.first)
            page.get_by_label("Your display name").fill("Rowan")
            page.get_by_label("Computer OS version").fill("macOS 14")
            page.locator('select[name="install"]').select_option("passed")
            page.locator('select[name="launch"]').select_option("failed")
            tap(button("Save my observations"))
            expect(page.get_by_role("heading",name="Checked by Rowan")).to_be_visible()
            page.set_extra_http_headers({})
            tap(button("← Back to shop"))
            tap(page.get_by_text("Check on a Mac",exact=True))
            issues = page.get_by_role("region",name="Recurring issues")
            expect(issues.locator("summary")).to_have_count(1)
            expect(issues).to_contain_text("App didn’t open · 2 reports")
            tap(issues.locator("summary"))
            issues.evaluate("e=>e.scrollIntoView({block:'center',behavior:'instant'})")
            expect(issues).to_be_in_viewport(ratio=1)
            shot("recurring")
            tap(issues.get_by_role("link",name="Rowan · macOS 15"))
            expect(page.get_by_text("Warning shown",exact=True)).to_be_visible()
            assert calls.count(["POST","/api/v1/shopper/device-checks/report",200])==4
            tap(button("← Back to shop"))
            tap(button("The street"))
            tap(button("Downloads Open · No shopper walk"))
            expect(page.get_by_test_id("shop-heading")).to_have_text("Your website")
            shot("open")
            cohort = page.get_by_role("region",name="Website checkout results")
            expect(cohort).to_contain_text("1 of 5")
            bars = page.get_by_role("img",name="5 checkout starts, 1 paid within 24 hours")
            expect(bars).to_be_visible()
            assert bars.locator(".checkout-bars").evaluate("e=>e.scrollHeight<=e.clientHeight+1")
            assert bars.locator("i").evaluate_all("rows=>Math.abs(rows[1].offsetWidth / rows[0].offsetWidth - 0.2)<0.01")
            expect(page.locator(".payment-gap")).to_contain_text("4 of 5 without payment evidence at 24h")
            expect(page.locator(".strip .step-count",has_text="Not counted")).to_have_count(3)
            expect(page.locator(".payment-gap")).to_be_in_viewport()
            cohort.evaluate("e=>e.scrollIntoView({block:'end',behavior:'instant'})")
            shot("leak")
            tap(cohort.locator("summary"))
            expect(cohort).to_contain_text("Each session counts once.")
            close = button("Hold to close")
            close.evaluate("e => e.scrollIntoView({block:'center',behavior:'instant'})")
            tap(close)
            shot("cancel")
            path = "/api/v1/shops/website/withdraw"
            assert not any(c[1] == path for c in calls)
            with page.expect_response(lambda r: urlsplit(r.url).path == path) as changed:
                hold(close)
            assert changed.value.json()["state"] == "closed"
            receipt = page.locator(".operation-receipt[role=status]")
            expect(receipt).to_contain_text("withdrawn")
            expect(receipt).to_be_focused()
            expect(receipt).to_be_in_viewport(ratio=1)
            shot("withdrawn")
            page.reload()
            expect(page.locator(".ft p",has_text="Closed")).to_be_visible()
            tap(button("The street"))
            expect_aquila(2)
            shot("after")
            if os.getenv("NASHIRA_BROWSER_CAPTURES") == "1":
                tap(button("Linux Open"))
                opens = button("Opens it. Got through")
                expect(opens.locator("img")).to_be_visible()
                tap(opens)
                gallery = page.get_by_role("region", name="App captures")
                image = gallery.get_by_role("img", name="Redacted app capture")
                def verify_frame(name):
                    import hashlib
                    import base64
                    src = image.get_attribute("src")
                    assert src.startswith("data:image/png;base64,")
                    receipt = json.loads((Path(__file__).resolve().parents[3] / ".vrooli/work/deployment-manager-redesign/audit/shopper/b79c052c-3104-471c-8f33-dfde77b199db/receipt.json").read_text())
                    assert hashlib.sha256(base64.b64decode(src.split(",")[1])).hexdigest() == receipt["captures"][name]
                    assert image.evaluate("async e=>{await e.decode();return e.naturalWidth===1280}")
                verify_frame("session")
                shot("app-session")
                expect(button("Next picture")).to_have_attribute("aria-disabled","true")
                tap(button("Previous picture"))
                expect(button("Previous picture")).to_have_attribute("aria-disabled","true")
                button("Previous picture").press("ArrowRight")
                verify_frame("session")
                button("Next picture").press("ArrowLeft")
                expect(gallery).to_contain_text("1 of 2")
                verify_frame("opens")
                shot("app-launch")
                tap(button("Actual size"))
                assert image.evaluate("e=>e.clientWidth===1280")
                tap(button("Fit picture"))
                page.keyboard.press("Escape")
                tap(button("The street"))
            tap(page.get_by_test_id("app-tray").get_by_role("button", name="Nooch"))
            tap(button("Linux Stuck"))
            warning = button("Opens it. The device showed a warning.")
            expect(warning).to_be_in_viewport(ratio=1)
            expect(warning).to_contain_text("missing permission")
            expect(page.locator(".walk-report")).to_contain_text("The device showed a warning.")
            shot("turned-back")
            tap(button("See what happened"))
            detail = page.get_by_role("dialog")
            expect(detail).to_contain_text("Meal added")
            expect(detail).to_contain_text("Linux guest")
            shot("warning-detail")
            repair = detail.get_by_role("region", name="Repair")
            tap(repair.get_by_role("button", name="Fix this"))
            expect(repair).to_contain_text("repair-092")
            expect(repair).to_contain_text("No run started")
            expect(repair.get_by_role("button")).to_have_count(0)
            repair.scroll_into_view_if_needed()
            shot("repair-task")
            page.keyboard.press("Escape")
            tap(button("See what happened"))
            expect(repair).to_contain_text("repair-092")
            assert calls.count(["POST", "/api/v1/shopper/repair", 200]) == 1
            if width < 600:
                assert detail.bounding_box()["width"] == width
            tap(detail.get_by_text("File and captures"))
            expect(detail.get_by_text("Downloaded fingerprint")).to_be_visible()
            expect(detail).to_contain_text("device-control://opens-after")
            page.keyboard.press("Escape")
            tap(button("Finds it. Got through"))
            expect(detail).to_contain_text("USD 4.00 per month")
            expect(detail).to_contain_text("7-day trial")
            shot("offer-detail")
            tap(detail.get_by_role("button", name="Close"))
            tap(button("The street"))
            tab("Listing")
            tap(button("Icon"))
            expect(page.get_by_text("The desktop icon won’t build")).to_be_visible()
            expect(page.locator(".rejected-icon")).to_have_count(3)
            expect(page.locator(".cuts img")).to_have_count(4)
            shot("icon-grey")
            tap(button("Check again"))
            expect(page.get_by_text("Desktop icon still rejected")).to_be_visible()
            tap(button("Answers"))
            tap(page.get_by_text("Addresses seen during the walk", exact=True))
            notes = page.locator(".contact-notes")
            expect(notes).to_contain_text("No addresses could be attributed to the app.")
            expect(notes).to_contain_text("nooch.invalid")
            expect(notes.get_by_role("status")).to_contain_text("Some addresses couldn’t be verified")
            expect(notes).not_to_contain_text("invalid host entry")
            expect(notes).not_to_contain_text("aquila.invalid")
            notes.evaluate("e => e.scrollIntoView({block:'center',behavior:'instant'})")
            shot("privacy-log")
            # Link a report to the exact failed launch. Preparing a task
            # cannot turn the failure into a pass or answer the customer.
            tab("People")
            tap(button("Add a message"))
            form = page.locator("form.compose")
            form.locator('[name="kind"]').select_option("Request")
            form.locator('[name="shop"]').fill("Linux")
            form.locator('[name="key"]').fill("linux-start")
            form.locator('[name="body"]').fill("Nooch shows a permission warning when I open it.")
            form.locator('[name="wish"]').fill("Open without a warning")
            tap(button("Add to inbox"))
            message = page.locator("article.voice").filter(has_text="Nooch shows a permission warning")
            tap(message.get_by_label("Reply options"))
            picker = message.get_by_label("Failed shopper check")
            expect(picker.locator("option")).to_have_count(2)
            walk = picker.select_option(index=1)[0]
            assert walk
            with page.expect_response(lambda r: r.url.endswith("/business/people") and r.request.method=="PUT") as linked:
                tap(message.get_by_role("button",name="Save draft"))
            assert linked.value.ok
            page.reload()
            proof = message.locator(".repair-evidence")
            expect(proof).to_contain_text("Still failing")
            tap(proof.locator("summary"))
            expect(proof).to_contain_text(walk)
            expect(proof).to_contain_text("repair-092")
            expect(message.get_by_label("Your answer to linux-start")).to_be_visible()
            expect(page.locator(".wish-evidence")).to_contain_text("1 still failing")
            proof.evaluate("e => e.scrollIntoView({block:'center',behavior:'instant'})")
            shot("support-check")
            assert calls.count(["POST", "/api/v1/shopper/repair", 200]) == 1
            tap(button("Office"))
            tap(button("Diary"))
            diary = page.locator(".diary")
            expect(diary.get_by_role("heading", name="Today")).to_be_visible()
            failure = diary.get_by_role("button").filter(has_text="Nooch 1.2.0 · Turned back at Linux")
            expect(failure).to_be_visible()
            expect(diary).to_contain_text("Aquila 1.2.0 · Download closed")
            shot("diary")
            tap(button("Dark street"))
            tap(failure)
            expect(page.get_by_role("heading", name="Linux", exact=True)).to_be_visible()
            expect(page.locator("#app.dark .walk-report")).to_contain_text("The device showed a warning.")
            shot("night-shop")
            assert "app=nutrition-planner" in page.url
            assert sum(c[1] == path for c in calls) == 1
        else:
            if width > 600:
                expect(page.get_by_test_id("street-heading")).to_have_text("shop.example is live")
                shot("first-day")
                for name in ("Aquila", "Nooch"):
                    tap(page.get_by_test_id("add-app"))
                    tap(button("All apps and deployments"))
                    page.get_by_test_id("app-search").press_sequentially(name, delay=90)
                    tap(page.locator(".arow").filter(has_text=name).first)
                    tap(page.get_by_text("Choose shops", exact=True))
                    expect(page.locator(".destinations button")).to_have_count(9)
                    tap(page.locator(".destinations button").last)
                    expect(page.locator(".destinations [aria-pressed=true]")).to_have_count(8)
                    if name == "Aquila":
                        shot("add")
                        papers = page.locator(".plan-papers")
                        tap(papers)
                        requirements = page.locator("#plan-requirements")
                        expect(requirements).to_be_visible()
                        expect(requirements).to_contain_text("Web address")
                        expect(requirements).to_contain_text("Your website")
                        assert requirements.locator("li").count() == int(papers.inner_text().split()[0])
                        shot("paperwork")
                        tap(papers)
                    with page.expect_response(lambda r: r.url.endswith("/CreateProfile")) as created:
                        tap(button("Save opening plan"))
                    assert created.value.ok
                    expect(page.get_by_test_id("street-heading")).to_contain_text(name)
                tap(button("All apps"))
            expect(button("Nooch")).to_be_visible()
            expect(button("Aquila")).to_be_visible()
            shot("street")
            tap(button("Queue"))
            tap(page.get_by_text("All destinations", exact=True))
            expect(page.locator("table.grid tbody tr")).to_have_count(2)
            # The app name remains readable while scrolling destinations.
            assert page.locator("table.grid tbody th button").evaluate_all(
                "buttons => buttons.every(b => b.clientHeight <= 48)"
            )
            shot("portfolio")
            tap(page.get_by_role("group", name="Show as").get_by_role("button", name="Street view"))
            tap(button("Nooch"))
            if width > 600:
                tap(button("Choose"))
                expect(page.get_by_text("Who’s selling?", exact=True)).to_be_visible()
                expect(page.get_by_text("12 testers for 14 days", exact=False)).to_be_visible()
                shot("seller")
                tap(button("Just me"))
                page.get_by_label("Seller name").fill("Robin Vale")
                page.get_by_label("Public email").fill("robin@example.invalid")
                with page.expect_response(lambda r: r.url.endswith("/office") and r.request.method == "PUT") as saved:
                    tap(button("Save seller"))
                assert saved.value.ok
                expect(page.get_by_test_id("street-heading")).to_contain_text("Nooch")
            if width < 600:
                tap(button("Edit opening plan"))
                expect(page.locator(".destinations [aria-pressed=true]")).to_have_count(8)
                papers = page.locator(".plan-papers")
                tap(papers)
                expect(page.locator("#plan-requirements")).to_contain_text("Web address")
                expect(button("Save opening plan")).to_be_in_viewport(ratio=1)
                shot("paperwork")
                tap(papers)
                tap(page.locator(".destinations button").last)
                with page.expect_response(lambda r: r.url.endswith("/UpdateProfile")) as updated:
                    tap(button("Save opening plan"))
                assert updated.value.ok
                expect(button("Edit opening plan")).to_be_visible()
                # Replay a stale edit through Connect without the browser UI.
                change = updated.value.request.post_data_json
                assert change["expectedVersion"] == 1 and "settings" not in change
                change["openingPlan"]["shopIds"] = ["website"]
                replay = page.request.post(updated.value.url, data=change, headers={
                    "Connect-Protocol-Version":"1", "Sec-Fetch-Site":"same-origin","Origin":origin,
                })
                assert replay.status == 409 and replay.json()["code"] == "aborted", replay.text()
                page.reload()
                tap(button("Edit opening plan"))
                expect(page.locator(".destinations [aria-pressed=true]")).to_have_count(9)
                tap(button("The street"))
            calendar = page.locator(".opn")
            expect(calendar.locator(".dr")).to_have_count(8 if width>600 else 9)
            expect(calendar.locator(".dr").filter(has_text="Google Play")).to_have_attribute("aria-label", re.compile("Closed test"))
            calendar.evaluate("node=>node.scrollIntoView({block:'center'})")
            shot("opening-days")
            tap(calendar.locator(".dr").filter(has_text="App Store"))
            expect(page.get_by_role("heading", name="App Store", exact=True)).to_be_visible()
            shot("not-here")
            tap(button("See the opening checklist"))
            expect(page.locator(".siteW .pin")).to_have_count(6)
            expect(page.locator(".bh")).to_contain_text("Estimated opening")
            expect(button("Window. Needs you")).to_be_visible()
            shot("ios-plan")
            tap(button("Forms. Needs you"))
            tap(button("Review Apple membership"))
            expect(page.get_by_role("combobox", name="Status")).to_have_value("missing")
            expect(page.get_by_role("link", name="Check Apple enrollment")).to_have_attribute("href", "https://developer.apple.com/programs/enroll/")
            shot("turn-paper")
            tap(button("Back to shop"))
            tap(button("Window. Needs you"))
            expect(page.locator("#work-window")).to_be_focused()
            expect(page.locator(".part.open")).to_contain_text("versioned pictures")
            tap(button("The street"))
            tap(button("Start"))
            question = page.locator(".turn .tcard h1")
            if width > 600:
                expect(question).to_have_text("What should Nooch cost?")
                tap(button("More"))
                tap(page.get_by_role("button",name=re.compile("^Enter monthly price")))
                field = page.get_by_label("Monthly price in US dollars")
                field.fill("8.999")
                expect(button("Use amount")).to_be_disabled()
                field.fill("8")
                tap(button("Use amount"))
                shot("turn-price")
                # Inspect the same pending task in a separate touch context.
                # Its local selection must not save or change the desktop draft.
                phone = browser.new_page(viewport={"width":390,"height":844},has_touch=True,service_workers="block")
                try:
                    phone.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin + "/") else r.abort())
                    phone.goto(page.url)
                    expect(phone.get_by_role("heading",name="What should Nooch cost?")).to_be_visible()
                    phone.get_by_role("button",name="More",exact=True).tap()
                    phone.get_by_role("button",name=re.compile("^Enter monthly price")).tap()
                    phone.get_by_label("Monthly price in US dollars").fill("12")
                    phone.get_by_role("button",name="Use amount",exact=True).tap()
                    expect(phone.get_by_role("button",name="That’s the price")).to_be_enabled()
                    phone.screenshot(path=out/"turn-price-390.png")
                finally:
                    phone.close()
                with page.expect_response(lambda r:r.url.endswith("/shops/listing") and r.request.method=="PUT") as priced:
                    tap(button("That’s the price"))
                assert priced.value.json()["price"]["monthly_cents"]==800
                expect(page.get_by_label("Your answer")).to_be_visible()
                first_question=question.inner_text()
                assert first_question=="What information does the app collect?"
                page.get_by_label("Your answer").fill("Meal plans and shopping lists entered by the user.")
                shot("turn-answer")
                with page.expect_response(lambda r:r.url.endswith("/shops/listing") and r.request.method=="PUT") as answered:
                    tap(button("Save answer"))
                assert answered.value.json()["facts"]["collect"]["source"]=="operator"
                expect(question).not_to_have_text(first_question)
                (out/"resume-question.txt").write_text(question.inner_text())
            else:
                expect(question).to_have_text((out/"resume-question.txt").read_text())
                expect(page.get_by_label("Your answer")).to_have_value("")
                expect(page.locator(".prior-answer")).to_contain_text("Meal plans and shopping lists entered by the user.")
                shot("turn-answer")
            tap(button("Stop for now"))
            tab("Street")
            expect(page.get_by_test_id("street-heading")).to_contain_text("Nooch")
            tap(page.get_by_test_id("shop-door").first)
            expect(page.get_by_test_id("shop-heading")).to_have_text("Your website")
            with page.expect_response(lambda r: urlsplit(r.url).path == "/api/v1/shops/website/check") as checked:
                tap(button("Check requirements"))
            refused = checked.value.json()
            assert refused["state"] == "refused" and "Web address" in refused["message"], refused
            receipt = page.locator(".operation-receipt[role=alert]")
            expect(receipt).to_contain_text(refused["message"])
            expect(receipt).to_be_focused()
            expect(receipt).to_be_in_viewport(ratio=1)
            shot("shop")
            tap(button("Edit listing"))
            expect(page.locator(".posters figure").first).to_be_visible()
            shot("pictures")
            tap(button("Icon"))
            expect(page.locator(".cuts figure")).to_have_count(7)
            expect(page.locator(".cuts img")).to_have_count(7)
            assert page.locator(".cuts img").evaluate_all("async images=>{await Promise.all(images.map(i=>i.decode()));return images.every(i=>i.naturalWidth===512)}")
            shot("icon")
            tap(button("Price"))
            expect(page.locator(".price strong")).to_have_text("$8")
            if width>600:
                tap(button("7 days"))
                tax=page.get_by_label("Include a 4.2% sales tax service fee in the estimate")
                if not tax.is_checked():
                    tap(page.locator("label.sw"))
                tap(button("Save draft"))
                expect(page.get_by_text("Draft saved", exact=True)).to_be_visible()
            expect(button("7 days")).to_have_attribute("aria-pressed","true")
            expect(page.locator(".keep")).to_contain_text("$7.13")
            expect(page.locator(".keep")).to_contain_text("$6.80")
            expect(page.locator(".keep tr")).to_have_count(6)
            expect(page.locator(".keep tr").filter(has_text="Windows")).to_contain_text("$7.13")
            shot("price")
            tap(button("More"))
            expect(page.get_by_role("heading",name="Who pays $9?")).to_be_visible()
            expect(button("New people")).to_have_attribute("aria-pressed","true")
            shot("price-change")
            tap(button("Everyone"))
            expect(page.get_by_text("Check notice and consent",exact=False)).to_be_visible()
            tap(button("Leave it"))
            expect(page.locator(".price strong")).to_have_text("$8")
            expect(button("Save draft")).to_have_count(0)
            tap(button("Answers"))
            expect(page.get_by_label("What information does the app collect?",exact=True)).to_have_value("Meal plans and shopping lists entered by the user.")
            shot("answers")
            tap(button("Words"))
            line = page.locator('[data-in="line"]')
            store_line = page.locator('[data-in="short"][data-shop="ios"]')
            if width > 600:
                line.fill("")
                line.press_sequentially(caption, delay=55)
                # Review the shorter App Store line before saving both versions.
                expect(store_line).to_be_visible()
                expect(store_line).to_have_value("Plan dinner and shop for the")
                store_line.fill("")
                store_line.press_sequentially(store_caption, delay=45)
                tap(button("Save draft"))
                expect(page.get_by_text("Draft saved", exact=True)).to_be_visible()
            expect(line).to_have_value(caption)
            expect(store_line).to_have_value(store_caption)
            expect(button("Use suggested line for App Store")).to_be_visible()
            shot("words")
            tab("Street")
            remaining = 2 if width > 600 else 1
            notice = page.locator(".need").filter(has_text=f"Nooch · App Store · {remaining} new question")
            expect(notice).to_be_visible()
            notice.evaluate("node=>node.scrollIntoView({block:'center'})")
            shot("new-questions")
            tap(notice.get_by_role("button", name="Read them" if remaining==2 else "Read it"))
            assert "app=nutrition-planner" in page.url and "part=answers" in page.url
            expect(button("Answers")).to_have_attribute("aria-pressed", "true")
            expect(page.get_by_role("link",name="Read the store notice")).to_have_attribute("href","https://developer.apple.com/news/?id=yxkh08us")
            first = page.locator(".qa textarea").first
            expect(first).to_have_attribute("aria-label",re.compile("Can people (form dating|share their location)"))
            key = "apple_2027_dating" if width>600 else "apple_2027_location"
            expect(first).to_have_attribute("aria-label",re.compile("Can people form dating" if width>600 else "Can people share their location"))
            await_count = page.locator(".leak.calm")
            first.fill("No")
            expect(await_count).to_contain_text("1 new question" if width>600 else "Ready to save")
            expect(first).to_have_value("No")
            with page.expect_response(lambda r:r.url.endswith("/shops/listing") and r.request.method=="PUT") as notice_saved:
                tap(button("Save draft"))
            assert notice_saved.value.json()["facts"][key]=={"value":"No","source":"operator"}
            expect(page.get_by_text("Draft saved",exact=True)).to_be_visible()
            tab("Street")
            expect(page.get_by_test_id("street-heading")).to_contain_text("Nooch")
            expect(notice).to_have_count(0)
            if width>600:
                expect(page.get_by_text("Nooch · App Store · 1 new question",exact=True)).to_be_visible()
            else:
                expect(page.get_by_text("Nooch · App Store · 1 new question",exact=True)).to_have_count(0)
                tap(page.get_by_test_id("app-tray").get_by_role("button",name="All apps"))
                expect(page.get_by_text("Aquila · App Store · 2 new questions",exact=True)).to_be_visible()
                tap(page.get_by_test_id("app-tray").get_by_role("button",name="Nooch"))
            for name, title in (("Versions", "Nooch versions"), ("Money", "No live sales counted"), ("People", "No messages here yet")):
                tab(name)
                expect(page.get_by_role("heading", name=title, exact=True)).to_be_visible()
                expect(page.locator("main [role=alert]")).to_have_count(0)
                shot(name.lower())
            tap(button("Office"))
            shot("office")
            tap(button("Agents"))
            rule = page.get_by_role("group", name="Prepare a build")
            if width > 600:
                with page.expect_response(lambda r: r.url.endswith("/office") and r.request.method=="PUT") as changed:
                    tap(rule.get_by_role("button", name="Ask me"))
                assert changed.value.ok
            expect(rule.get_by_role("button", name="Ask me")).to_have_attribute("aria-pressed", "true")
            shot("agents")
            tap(button("Alerts"))
            schedule = page.get_by_label("When: A shopper turned back")
            if width > 600:
                with page.expect_response(lambda r: r.url.endswith("/office") and r.request.method=="PUT") as changed:
                    schedule.select_option("any")
                assert changed.value.ok
            expect(schedule).to_have_value("any")
            shot("alerts")
            tap(button("Diary"))
            expect(page.locator(".diary")).to_contain_text("Build preparation · Ask me")
            expect(page.locator(".diary")).to_contain_text("Shopper alerts · Any time")
            expect(page.locator(".diary")).to_contain_text("You")
            shot("office-history")
            tap(button("Seller"))
            expect(page.get_by_text("Robin Vale", exact=True)).to_be_visible()
            shot("seller-details")
            tab("Street")
            tap(calendar.locator(".dr").filter(has_text="Google Play"))
            expect(page.get_by_test_id("shop-heading")).to_have_text("Google Play")
            count = page.get_by_label("Continuously opted in")
            since = page.get_by_label("Same testers since")
            if width > 600:
                tap(button("Closed test · 12 people for 14 days ↓"))
                count.fill("12")
                today = date.fromisoformat(since.get_attribute("max"))
                since.fill((today - timedelta(days=8)).isoformat())
                with page.expect_response(lambda r: r.url.endswith("/office") and r.request.method=="PUT") as saved:
                    tap(button("Save test report"))
                assert saved.value.ok
                expect(page.get_by_text("Report saved", exact=True)).to_be_visible()
                page.reload()
            progress = button("Closed test · Day 9 of 14 ↓")
            expect(progress).to_be_visible()
            expect(page.locator(".ft")).to_contain_text("No public copy yet")
            expect(page.locator(".who img")).to_be_visible()
            shot("google-14-days")
            tap(button("Prepare Google Play page"))
            expect(page.get_by_role("heading", name="Nooch at Google")).to_be_visible()
            expect(page.get_by_role("link",name="Open Google")).to_have_attribute("href", "https://play.google.com/console/")
            expect(page.locator(".page-sheet")).to_contain_text("Meal plans and shopping lists entered by the user.")
            actions = page.locator(".page-actions")
            expect(actions).to_be_in_viewport(ratio=1)
            # A fixed navigation bar can cover controls even in the viewport.
            assert actions.evaluate("""row => Array.from(row.children).every(control => {
                const box = control.getBoundingClientRect()
                return [box.top+2,box.bottom-2].every(y =>
                    control.contains(document.elementFromPoint(box.left+box.width/2,y)))
            })"""), "The shop actions are covered"
            shot("turn-page")
            page.context.grant_permissions(["clipboard-write","clipboard-read"], origin=origin)
            tap(button("Copy Answers"))
            copied = page.evaluate("navigator.clipboard.readText()")
            assert "What information does the app collect?\nMeal plans and shopping lists entered by the user." in copied, copied
            tap(button("Later"))
            expect(progress).to_be_visible()
            tap(progress)
            expect(page.locator("#closed-test")).to_be_focused()
            expect(count).to_have_value("12")
            expect(page.locator("#closed-test .days .on")).to_have_count(9)
            expect(page.locator("#closed-test input[type=checkbox]")).to_have_count(0)
            shot("play-report")
            if width < 600:
                count.fill("11")
                expect(since).to_have_count(0)
                with page.expect_response(lambda r: r.url.endswith("/office") and r.request.method=="PUT") as reset:
                    tap(button("Save test report"))
                assert reset.value.ok
                expect(button("Closed test · 12 people for 14 days ↓")).to_be_visible()
                count.fill("12")
                expect(since).to_have_value("")
                assert since.get_attribute("min") == since.get_attribute("max")
                expect(page.get_by_text("Report saved", exact=True)).to_have_count(0)
            tap(button("The street"))
            tap(button("Office"))
            tap(button("Dark street"))
            tab("Street")
            expect(page.locator("#app.dark")).to_be_visible()
            shot("night")
        assert not errors, errors
    except Exception:
        print("Browser errors", errors, "requests", calls[-14:], flush=True)
        print(page.locator("body").inner_text()[:600], flush=True)
        page.screenshot(path=out / f"failure-{width}.png")
        raise
    finally:
        page.close()
    (out / f"requests-{width}.json").write_text(json.dumps(calls, indent=2)+"\n")
    encode_video(page, f"street-{width}.mp4")


def encode_video(page, filename):
    subprocess.run(["ffmpeg","-loglevel","error","-y","-threads","1","-i",str(page.video.path()),
                    "-c:v","libx264","-threads","2","-preset","veryfast","-crf","17","-pix_fmt",
                    "yuv420p","-movflags","+faststart","-an",str(out/filename)],check=True)


with sync_playwright() as playwright, TemporaryDirectory() as tmp:
    chromium = playwright.chromium.launch(executable_path="/usr/bin/google-chrome",args=["--no-sandbox"])
    if width := os.getenv("NASHIRA_BROWSER_DEPLOY"):
        if os.getenv("NASHIRA_BROWSER_LIVE_LINUX") == "1":
            from live_linux_browser import run
        else:
            from deployment_browser import run
        run(chromium, int(width), origin, tmp, out, encode_video)
    elif width := os.getenv("NASHIRA_BROWSER_SETUP"):
        from deployment_setup import run
        run(chromium, int(width), origin, tmp, out, encode_video)
    elif width := (os.getenv("NASHIRA_BROWSER_ACTIVITY") or os.getenv("NASHIRA_BROWSER_REVIEW") or os.getenv("NASHIRA_BROWSER_PLUGIN")):
        width = int(width)
        walk(chromium, width, {1440:900,390:844}[width], tmp)
    elif os.getenv("NASHIRA_BROWSER_SCALE") == "populated":
        from urllib.parse import parse_qs
        timings = {}
        for width, height in ((390, 844), (1440, 900)):
            size = {"width":width, "height":height}
            page = chromium.new_page(viewport=size, has_touch=width==390, record_video_dir=tmp, record_video_size=size)
            page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin + "/") else r.abort())
            reads = []
            page.on("request", lambda request: reads.append(request.url))
            errors = []
            page.on("pageerror", lambda e: errors.append(str(e)))
            page.goto(origin, wait_until="commit")
            website = page.get_by_role("button", name="shop.example Live", exact=True)
            try:
                expect(page.get_by_test_id("shop-door")).to_have_count(9)
                expect(website).to_be_visible()
            except AssertionError:
                print(page.get_by_test_id("shop-door").all_text_contents(), errors)
                raise
            expect(page.get_by_test_id("shop-door").nth(1)).to_contain_text("23 apps")
            timings[width] = page.evaluate("performance.now()")
            assert len([url for url in reads if "/shops/portfolio?" in url]) == 1
            assert not any("/shops?app=" in url for url in reads)
            expect(page.get_by_test_id("app-tray").locator("img")).to_have_count(40)
            page.wait_for_timeout(500)
            expect(page.get_by_test_id("app-tray").locator("img[hidden]")).to_have_count(0)
            assert page.locator(".st-in svg image").evaluate_all("""async images => {
                if (!images.length) return false;
                await Promise.all(images.map(item => {
                    const probe = new Image();
                    probe.src = item.href.baseVal;
                    return probe.decode();
                }));
                return true;
            }""")
            page.screenshot(path=out / f"portfolio-full-{width}.png")
            page.wait_for_timeout(1400)
            # The public door belongs to the landing page. Verify the
            # 22 independent download receipts through the queue.
            page.get_by_label("Queue").click()
            page.get_by_text("All destinations", exact=True).click()
            expect(page.locator("table.grid tbody td:first-of-type button.ok")).to_have_count(22)
            page.get_by_label("Street view").click()
            store = page.get_by_role("button",name="App Store 23 apps",exact=True)
            store.tap() if width==390 else store.click()
            expect(page.get_by_role("heading", name="Choose an app")).to_be_visible()
            choices = page.locator("button.arow")
            expect(choices).to_have_count(40)
            expect(choices.filter(has_text="Open · 1.2.0")).to_have_count(23)
            expect(choices.first).to_contain_text("Open")
            assert page.locator("main").evaluate("e=>e.scrollWidth<=e.clientWidth+1")
            page.screenshot(path=out / f"choose-shop-{width}.png")
            query = page.get_by_label("Search apps")
            page.wait_for_timeout(1300)
            query.fill("unlisted app")
            expect(page.get_by_text("No apps match this search.")).to_be_visible()
            app = page.request.get(origin+"/api/v1/shops").json()["apps"][0]
            page.wait_for_timeout(900)
            query.fill("")
            query.press_sequentially(app["id"], delay=80)
            page.wait_for_timeout(850)
            choice = choices.filter(has_text=app["name"]).first
            choice.tap() if width==390 else choice.click()
            expect(page.get_by_role("heading", name="App Store", exact=True)).to_be_visible()
            assert parse_qs(urlsplit(page.url).query)["app"]==[app["id"]]
            page.wait_for_timeout(900)
            street = page.get_by_role("button",name="The street",exact=True)
            street.tap() if width==390 else street.click()
            expect(page.get_by_test_id("street-heading")).to_have_text("No shopper walk for "+app["name"])
            expect(page.get_by_test_id("shop-door").filter(has_text="No walk")).to_have_count(2)
            page.wait_for_timeout(650)
            active = page.get_by_test_id("app-tray").locator('button[aria-pressed="true"]')
            expect(active).to_have_text(app["name"])
            expect(active).to_be_in_viewport(ratio=1)
            page.screenshot(path=out / f"today-{width}.png")
            page.wait_for_timeout(900)
            assert not errors, errors
            page.close()
            encode_video(page, f"portfolio-{width}.mp4")
        (out/"populated.json").write_text(json.dumps({"profiles":40,"ready_ms":timings},indent=2)+"\n")
        assert max(timings.values()) < 2000, timings
    elif os.getenv("NASHIRA_BROWSER_SCALE"):
        # A discoverable app can be previewed without opening a deployment.
        preview = chromium.new_page(viewport={"width":390,"height":844},has_touch=True,service_workers="block")
        preview.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin + "/") else r.abort())
        writes = []
        preview.on("request",lambda r: writes.append(r.url) if r.url.endswith("/CreateProfile") else None)
        preview.goto(origin)
        expect(preview.get_by_test_id("street-heading")).to_have_text("shop.example is live")
        preview.get_by_role("button",name="Web Console",exact=True).tap()
        expect(preview.get_by_test_id("street-heading")).to_have_text("Web Console downloads")
        expect(preview.get_by_text("No saved release",exact=True)).to_be_visible()
        preview.get_by_label("Queue").tap()
        preview.get_by_text("All destinations",exact=True).tap()
        expect(preview.locator("details .drow")).to_have_count(9)
        preview.get_by_role("button",name="Landing page",exact=True).tap()
        expect(preview.get_by_text("View site",exact=True)).to_be_visible()
        expect(preview.get_by_text("Prepare",exact=True)).to_have_count(0)
        assert not writes, writes
        preview.close()
        api = chromium.new_context(base_url=origin).request
        prefix = "/vrooli.deployment_manager.v1.profiles.ProfilesService/"
        headers = {"Connect-Protocol-Version": "1", "Sec-Fetch-Site": "same-origin", "Origin":origin}
        catalog = api.get("/api/v1/shops").json()["apps"][:40]
        assert len(catalog) == 40
        for app in catalog:
            created = api.post(prefix+"CreateProfile", headers=headers,
                               data={"scenario":app["id"], "name":app["name"], "tiers":[2]})
            assert created.ok, created.text()
        page = chromium.new_page(viewport={"width":1440, "height":900})
        page.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin + "/") else r.abort())
        page.goto(origin, wait_until="commit")
        expect(page.get_by_test_id("app-tray").locator("img")).to_have_count(40)
        expect(page.get_by_test_id("shop-door").first).to_be_visible()
        elapsed = page.evaluate("performance.now()")
        page.get_by_role("button", name="Queue", exact=True).click()
        page.get_by_text("All destinations", exact=True).click()
        table = page.locator("table.grid tbody tr")
        expect(table).to_have_count(40)
        first = table.first.locator("th").inner_text().strip()
        page.get_by_label("Search apps").fill(first)
        expect(table.first).to_contain_text(first)
        assert 0 < table.count() < 40
        page.screenshot(path=out / "filtered-40.png")
        (out / "scale.json").write_text(json.dumps({"profiles":40, "ready_ms":elapsed}, indent=2)+"\n")
        assert elapsed < 2000, elapsed
    else:
        # Inspect the phone's empty state and cancel a plan before desktop setup.
        preview = chromium.new_page(viewport={"width":390,"height":844},has_touch=True)
        preview.route("**/*", lambda r: r.continue_() if r.request.url.startswith(origin + "/") else r.abort())
        preview.goto(origin)
        expect(preview.get_by_test_id("street-heading")).to_have_text("shop.example is live")
        preview.wait_for_timeout(600)
        preview.screenshot(path=out/"first-day-390.png")
        preview.get_by_test_id("add-app").tap()
        preview.get_by_role("button", name="All apps and deployments", exact=True).tap()
        preview.get_by_test_id("app-search").fill("Aquila")
        preview.locator(".arow").filter(has_text="Aquila").first.tap()
        preview.get_by_text("Choose shops", exact=True).tap()
        expect(preview.locator(".destinations button")).to_have_count(9)
        expect(preview.get_by_text("Save opening plan")).to_be_in_viewport(ratio=1)
        expect(preview.get_by_text("Checking…",exact=True)).to_have_count(0)
        preview.screenshot(path=out/"add-390.png")
        preview.get_by_text("Pick another app").tap()
        preview.goto(origin+"/?page=seller")
        expect(preview.get_by_text("12 testers for 14 days",exact=False)).to_be_visible()
        preview.wait_for_timeout(400)
        preview.screenshot(path=out/"seller-390.png")
        preview.close()
        for screen in ((1440,900),(390,844)):
            walk(chromium,*screen,tmp)
    chromium.close()
