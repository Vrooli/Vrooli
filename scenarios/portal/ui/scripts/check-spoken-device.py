"""Exercise Portal voice and local STT with intercepted account, chat and device RPCs."""
from datetime import datetime, timedelta, timezone
import sys
from urllib.parse import urlsplit
from spoken_fixture import spoken_page


def check(port, profile=None, select=False, chain=False):
    launches, unexpected = [], []
    clips = ("select-on-tv", "confirm-selection") if select else ("open-on-tv", "confirm-app-launch")
    if chain:
        clips += ("select-on-it", "confirm-selection")
    with spoken_page(clips, webkit_profile=profile) as page:
        def intercept(route):
            request = route.request
            path = urlsplit(request.url).path
            method = path.rsplit("/", 1)[-1]
            if method == "Login":
                expires = datetime.now(timezone.utc) + timedelta(minutes=5)
                return route.fulfill(json={
                    "account": {"id": "fixture-operator", "realm": "local", "email": "fixture@example.test"},
                    "tokens": {"accessToken": "fixture-secret", "refreshToken": "fixture-refresh",
                               "accessTokenExpiresAt": expires.isoformat()},
                })
            if method == "ListChats":
                return route.fulfill(json={"chats": [{"id": "probe", "title": "Probe"}]})
            if method in ("LaunchApp", "StartAgent", "ListDevices"):
                assert request.headers.get("authorization") == "Bearer fixture-secret"
                if method == "ListDevices":
                    return route.fulfill(json={"devices": [{"name": "SmartTV 4K", "id": "tv-fixture"}]})
                launches.append(request.post_data_json)
                if method == "StartAgent":
                    return route.fulfill(json={"agent": {"device_id": "tv-fixture", "goal_verified": True}})
                return route.fulfill(json={"deviceId": "tv-fixture", "status": "foreground_verified",
                                           "package": "com.player", "foregroundPackage": "com.player"})
            if method in ("SendMessage", "ListAdmissions", "Open", "Act"):
                unexpected.append(method)
            if (request.method == "GET" or "/portal/voice/" in path) and "authorization" not in request.headers:
                return route.continue_()
            return route.fulfill(content_type="application/json", body="{}")

        page.context.route("**/*", intercept)
        page.set_default_timeout(12000)
        page.goto(f"http://localhost:{port}/", wait_until="domcontentloaded")
        if profile:
            page.locator(".companion-tabs button").nth(1).click()
        page.locator("summary", has_text="Portal account").click()
        panel = page.get_by_role("region", name="Portal account")
        panel.locator('input[type=email]').fill("fixture@example.test")
        panel.locator('input[type=password]').fill("fixture-password")
        panel.get_by_role("button", name="Sign in", exact=True).click()
        panel.get_by_text("fixture@example.test", exact=False).wait_for()
        if profile:
            page.locator(".companion-tabs button").first.click()
        page.get_by_role("button", name="Voice input", exact=True).scroll_into_view_if_needed()
        page.get_by_role("button", name="Voice input", exact=True).click()
        try:
            page.wait_for_function("captures === 2", timeout=25000)
            assert not launches
            page.get_by_text("Selection verified on the device." if select else "The app is in the foreground.", exact=True).wait_for(timeout=25000)
            if chain:
                page.wait_for_function("captures >= 4", timeout=30000)
                assert len(launches) == 1
                page.get_by_text("Selection verified on the device.", exact=True).wait_for(timeout=25000)
        except Exception:
            print(page.locator(".chat-draft").inner_text(), page.get_by_test_id("chat-composer-input").input_value())
            raise
        assert not unexpected, unexpected
        if chain:
            assert len(launches) == 2 and launches[0]["device"] == "id:tv-fixture", launches
            assert launches[1]["deviceId"] == "tv-fixture" and launches[1]["expectSelected"].lower() == "library", launches
            print("Verified launch followed by a confirmed selection on the same fixture.")
            return
        if select:
            assert len(launches) == 1 and launches[0]["deviceId"] == "tv-fixture", launches
            assert launches[0]["expectSelected"].lower() == "library", launches
            print("One confirmed selection with a verified response. No physical input or chat submission.")
            return
        assert len(launches) == 1 and launches[0]["device"] == "id:tv-fixture", launches
        assert launches[0]["app"].lower() == "youtube", launches
        print("One confirmed launch on the selected TV. No desktop admission or chat submission.")


if __name__ == "__main__":
    args = [arg for arg in sys.argv[1:] if arg not in ("--select", "--chain")]
    check(int(args[0]), args[1] if len(args) > 1 else None, "--select" in sys.argv, "--chain" in sys.argv)
