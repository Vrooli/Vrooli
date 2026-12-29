"""Exercise setup and inspect a saved readiness decision on isolated storage."""
from urllib.parse import parse_qs, urlsplit
from playwright.sync_api import expect


def run(chromium, width, origin, tmp, out, encode):
    phone = width < 600
    size = dict(width=width, height=844 if phone else 900)
    page = chromium.new_page(viewport=size, has_touch=phone, record_video_dir=tmp,
                             record_video_size=size, service_workers="block")
    page.set_default_timeout(8000)
    errors, creates = [], []
    page.on("pageerror", lambda err: errors.append(str(err)))

    def local(route):
        request = route.request
        path = urlsplit(request.url).path
        if not request.url.startswith(origin + "/"):
            errors.append("External request")
            return route.abort()
        if path.endswith("/CreateProfile"):
            creates.append(request.post_data_json["preset"])
            # Commit the first save and deliberately drop the response.
            if creates == ["desktop"]:
                response = route.fetch(headers={**request.headers, "Sec-Fetch-Site": "same-origin"})
                assert response.ok, (response.status, response.text()[:350])
                return route.abort()
        if path.endswith("/ListOperationsByProfile"):
            return route.fulfill(json={"operationIds": []})
        if path == "/api/v1/cloud/deployments":
            app = parse_qs(urlsplit(request.url).query)["scenario_id"][0]
            return route.fulfill(json={"scenario_id": app, "deployments": []})
        if path.startswith("/embedded/"):
            return route.fulfill(json={"scenario": path.split("/")[2], "url": origin})
        return route.continue_()

    page.route("**/*", local)

    def button(label):
        return page.get_by_role("button", name=label, exact=True)

    def tap(item):
        if phone:
            item.tap()
        else:
            item.press("Enter")
        page.wait_for_timeout(220)

    def shot(name):
        page.wait_for_timeout(450)
        assert page.locator("main").evaluate("m=>m.scrollWidth<=m.clientWidth+1")
        assert page.locator(".top").evaluate("m=>m.scrollWidth<=m.clientWidth+1")
        page.screenshot(path=out / f"{name}-{width}.png")

    def pick(app):
        tap(button("Deploy"))
        tap(button("All apps and deployments"))
        field = page.get_by_test_id("app-search")
        field.fill(app)
        result = page.locator(".deploy-directory .arow").filter(has_text=app)
        expect(result).to_have_count(1)
        tap(result)
        expect(page.locator(".delivery-option")).to_have_count(2 if app == "web-console" else 3)

    desktop = "profile-web-console-desktop"

    def saved(app):
        page.goto(origin + "/?page=deploy&pick=" + app)
        expect(page.get_by_role("heading", name="Saved deployments")).to_be_visible()

    def check_profile(view, app="web-console", profile=desktop):
        params = parse_qs(urlsplit(page.url).query)
        assert params["page"] == [view], params
        assert params["app"] == [app], params
        assert params["profile"] == [profile], params

    try:
        page.goto(origin)
        expect(page.get_by_test_id("street-heading")).to_be_visible()
        pick("web-console")
        shot("destinations")
        expect(page.locator(".delivery-option.cloud")).to_have_count(0)
        # Opening a release planner does not write a profile. The first
        # durable desktop setup is saved with the opening plan.
        tap(page.locator(".delivery-shops"))
        tap(button("Save opening plan"))
        expect(page.get_by_role("alert")).to_be_visible()
        assert creates == ["desktop"], creates
        shot("lost-confirmation")
        tap(button("Save opening plan"))
        expect(page.get_by_test_id("street-heading")).to_be_visible()
        check_profile("street")
        assert creates == ["desktop", "desktop"], creates

        saved("web-console")
        saved_row = page.locator(".saved-profiles > div").filter(has_text=desktop)
        with page.expect_request("**/*ReleasesService/List") as releases:
            tap(saved_row.get_by_role("button", name="Versions"))
        assert releases.value.post_data_json["profileId"] == desktop
        expect(page.get_by_role("link", name="Readiness checks")).to_be_visible()
        check_profile("versions")
        tap(page.get_by_role("link", name="Readiness checks"))
        expect(page.locator(".check-history .arow")).to_have_count(1)
        check_profile("checks")
        saved("web-console")
        tap(saved_row.get_by_role("button", name="Readiness"))
        expect(page.locator(".check-history .ph0")).to_contain_text(desktop)
        check_profile("checks")
        saved("web-console")
        expect(page.locator(".release-activity a")).to_have_count(1)
        tap(page.locator(".release-activity a"))
        check_profile("checks")
        expect(page.get_by_text("2 to resolve")).to_be_visible()
        tap(button("All reviews"))
        expect(page.locator(".check-history .arow")).to_have_count(1)
        tap(page.locator(".check-history .arow"))
        expect(page.get_by_text("2 to resolve")).to_be_visible()
        tap(page.locator(".evidence-list summary").filter(has_text="Subscription"))
        expect(button("Save observation")).to_be_disabled()
        page.get_by_label("Passed",exact=True).check()
        page.get_by_label("Evidence reference").fill("report/customer-journey/385")
        tap(button("Save observation"))
        expect(page.get_by_text("Observation saved for this build.")).to_be_visible()
        expect(page.get_by_text("1 to resolve")).to_be_visible()
        expect(page.get_by_text("Approve this build?")).to_have_count(0)
        page.reload()
        tap(page.locator(".evidence-list summary"))
        expect(page.locator(".evidence-list")).to_contain_text("Install this build on a second computer")
        shot("readiness")
        page.evaluate("""() => Object.defineProperty(navigator,'clipboard',
             { configurable:true, value:{writeText:async text=>{window.copiedWork=text}} })""")
        tap(button("Copy unresolved checks"))
        expect(page.get_by_text("Copied the tasks, owners and build identifiers.")).to_be_visible()
        handoff = page.evaluate("window.copiedWork")
        assert "platform-delivery-proven" in handoff and "report/customer-journey/385" not in handoff
        assert "profile-web-console-desktop" in handoff

        tap(button("Show all 4 checks"))
        expect(page.locator(".evidence-list summary")).to_have_count(4)
        tap(page.locator(".evidence-list summary").filter(has_text="Subscription"))
        expect(page.get_by_text("report/customer-journey/385")).to_be_visible()
        expect(page.get_by_text("test-owner")).to_be_visible()
        shot("all-checks")
        pick("landing-page-business-suite")
        tap(page.locator(".delivery-option.cloud"))
        expect(button("Production")).to_have_attribute("aria-pressed","true")
        expect(page.get_by_role("link", name="Choose a server")).to_be_visible()
        check_profile("cloud", "landing-page-business-suite", "profile-landing-page-business-suite-cloud")
        shot("server-choice")
        pick("system-monitor")
        tap(page.locator(".delivery-option.plugin"))
        expect(page.get_by_role("heading",name="Agent plugin")).to_be_visible()
        check_profile("plugin", "system-monitor", "profile-system-monitor-plugin")
        # Direct saved links must restore their own profile without another save.
        for app, target in [("system-monitor", "plugin"), ("landing-page-business-suite", "cloud")]:
            saved(app)
            profile = f"profile-{app}-{target}"
            tap(page.locator(".saved-profiles button").filter(has_text=profile))
            check_profile(target, app, profile)
        page.goto(origin+"/?page=cloud&app=web-console&profile=profile-system-monitor-plugin")
        expect(page.get_by_text("Deployment unavailable")).to_be_visible()
        expect(page.get_by_text("Cloud deployment")).to_have_count(0)
        shot("mismatched-profile")
        page.evaluate("localStorage.setItem('nashira.theme','dark')")
        page.goto(origin+"/?page=deploy&pick=web-console")
        expect(page.locator(".dark .delivery-option")).to_have_count(2)
        shot("saved-destinations-dark")
        for test_width in ([320, 360, 414] if phone else [700,768,800,960,1024]):
            page.set_viewport_size(dict(width=test_width,height=844))
            page.wait_for_timeout(100)
            assert page.locator(".top").evaluate("m=>m.scrollWidth<=m.clientWidth+1"), test_width
            assert page.locator("main").evaluate("m=>m.scrollWidth<=m.clientWidth+1"), test_width
        assert creates == ["desktop", "desktop", "cloud", "plugin"], creates
        assert not errors, errors
    except Exception:
        print(errors, page.locator("body").inner_text()[:900], flush=True)
        page.screenshot(path=out/f"failure-{width}.png")
        raise
    finally:
        page.close()
    encode(page, f"setup-{width}.mp4")
