"""Connect this computer from a phone-sized browser on the tunnel.

Loads the real launcher and account page (AccountSection) on the Web Console
TLS fixture and the real LPBS sign-in and consent on the LPBS TLS fixture.
Only their API routes leave the browsers.
"""
import json
import os
from contextlib import contextmanager
from time import monotonic_ns
import shutil
import sys
from uuid import UUID
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright

console, issuer = sys.argv[1:]
workspace = UUID(os.environ["HOSTED_WORKSPACE"])
root = Path(os.environ["HOSTED_BROWSER_FIXTURE"])
origins = {console: root / "web-console", issuer: root / "landing-page-business-suite"}
assert console.startswith("https://127.0.0.1:") and issuer.startswith("https://localhost:")


catalog_reads = []
connect_actions = []


def serve(route):
    url = urlsplit(route.request.url)
    origin = f"{url.scheme}://{url.netloc}"
    folder = origins.get(origin)
    if not folder:
        return route.abort()
    if origin == console and url.path == "/api/v1/auth/hosted/account":
        # The tunnel authenticates the owner; no machine bearer rides along.
        assert not route.request.headers.get("authorization")
        assert not route.request.all_headers().get("cookie")
        assert route.request.method == "POST" and not url.query
        body = route.request.post_data_json
        assert body["scope"] == "account:connect" and body["workspace"] == str(workspace)
        connect_actions.append(body["action"])
        return route.continue_()
    if origin == console and (url.path.startswith("/api/v1/auth/subscription/") or url.path.startswith("/api/v1/business-account")):
        return route.continue_()
    if origin == console:
        rpc = url.path.rsplit("/", 1)[-1]
        if rpc == "GetRoleModelChoices":
            request = route.request.post_data_json
            assert request["targetId"] == "local" and request["agentId"] == "claude"
            assert not request.get("businessAccountId")
            catalog_reads.append(request["targetId"])
            return route.fulfill(json={"policyStatus": "ready", "modelFlag": "-m", "choices": [
                {"source": "plan", "sourceLabel": "Included", "model": "atlas", "displayName": "Atlas",
                 "isDefault": True, "routeKind": 4},
                {"source": "ollama", "sourceLabel": "On device", "model": "atlas", "displayName": "Local Atlas",
                 "routeKind": 1, "applicableLimit": {"kind": 1}, "reasoningEfforts": ["low", "high"]},
                {"source": "router", "sourceLabel": "Your key", "model": "nova", "displayName": "Nova",
                 "routeKind": 2, "metered": True, "applicableLimit": {"kind": 4, "maxValue": "1000", "unit": "tokens"},
                 "economics": {"inputPricePerMillionUsd": 0.018}},
            ]})
        if rpc == "ListHarnesses":
            return route.fulfill(json={"targetId": "local", "harnesses": [{"agentId": "claude", "supportsModelSelection": True}]})
        if rpc in ("AgentUpdate", "AgentUsage"):
            request = route.request.post_data_json
            identity = {"targetId": request["targetId"], "agentId": request["agentId"]}
            return route.fulfill(json={**identity, "match": "unavailable", "windows": []}
                                 if rpc == "AgentUsage" else identity)
        if rpc in ("ListProjectFolders", "access-token"):
            return route.fulfill(json={})
        if rpc == "privacy-consent" and route.request.method == "GET":
            return route.fulfill(json={"grants": []})
        if rpc == "usage-mode":
            return route.fulfill(json={"modes": [], "agents": []})
    if origin == issuer and (url.path.startswith("/api/v1/auth/") or ".AccountSecurityService/" in url.path or ".PasskeyService/" in url.path or url.path.endswith("/GetSignInDeliveryStatus")):
        assert not url.query
        return route.continue_()
    if url.path in ("/", "/auth/hosted", "/auth/login", "/auth/verify", "/account/security"):
        css = "".join(f'<link rel="stylesheet" href="/{f.name}">' for f in folder.glob("*.css"))
        return route.fulfill(content_type="text/html", body=f"""<!doctype html><html data-resolved-theme="dark">
        <meta name="viewport" content="width=device-width,initial-scale=1">{css}
        <div id="root" data-workspace="{workspace if origin == console else ''}"></div><script type="module" src="/app.js"></script></html>""")
    asset = folder / Path(url.path).name
    if asset.is_file():
        return route.fulfill(path=asset)
    return route.abort()


def capture(page, name):
    page.evaluate("document.fonts.ready")
    for width in [320, 390]:
        page.set_viewport_size({"width": width, "height": 844})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), (name, width)
        small = page.evaluate("""Array.from(document.querySelectorAll('button, a[target=_blank]'))
            .filter(el => el.checkVisibility() && el.offsetHeight < 44)
            .map(el => [el.textContent.trim().slice(0, 40) || el.getAttribute('aria-label'), el.offsetHeight, el.className])""")
        assert not small, (name, width, small)
    if folder := os.getenv("HOSTED_BROWSER_EVIDENCE"):
        Path(folder).mkdir(exist_ok=True, parents=True)
        page.screenshot(path=Path(folder) / f"{name}.png", full_page=True, animations="disabled")


# Store only synthetic stage names, outcomes and elapsed milliseconds.
# Write on entry too, so interruption remains visible in the denominator.
stages = {}


@contextmanager
def measure(stage):
    def record(status, elapsed=None):
        stages[stage] = {"status": status, "ms": elapsed}
        if folder := os.getenv("HOSTED_BROWSER_EVIDENCE"):
            target = Path(folder) / "stages.json"
            target.parent.mkdir(parents=True, exist_ok=True)
            pending = target.with_suffix(".tmp")
            pending.write_text(json.dumps(stages) + "\n")
            pending.replace(target)

    record("started")
    start = monotonic_ns()
    try:
        yield
    except BaseException:
        record("failed", (monotonic_ns() - start) // 1_000_000)
        raise
    else:
        record("passed", (monotonic_ns() - start) // 1_000_000)


def browser_config(driver):
    engine = os.getenv("HOSTED_WORKSPACE_ENGINE", "chrome")
    if engine == "webkit":
        browser_type, executable = driver.webkit, os.getenv("HOSTED_WEBKIT_BIN")
    elif engine == "chrome":
        browser_type, executable = driver.chromium, os.getenv("CHROME_BIN") or shutil.which("google-chrome")
    else:
        raise ValueError("Unsupported workspace engine")
    return browser_type, executable


def open_console(driver):
    # The shell owns this disposable profile and removes it even on test failure.
    browser_type, executable = browser_config(driver)
    app = browser_type.launch_persistent_context(
        root / "console-profile", executable_path=executable,
        ignore_https_errors=True, viewport={"width": 390, "height": 844}, has_touch=True,
        is_mobile=True, locale="en-US", service_workers="block")
    app.set_default_timeout(12000)
    app.route("**/*", serve)
    return app


def phone_page(app):
    """A console page that answers (pointer: coarse) like a phone does.

    Persistent Chromium profiles ignore has_touch for pointer media, and the
    component library sizes its touch targets from that media query."""
    page = app.new_page()
    if browser_type.name == "chromium":
        app.new_cdp_session(page).send("Emulation.setTouchEmulationEnabled", {"enabled": True, "maxTouchPoints": 5})
    assert page.evaluate("matchMedia('(pointer: coarse)').matches")
    return page


with sync_playwright() as driver:
    browser_type, executable = browser_config(driver)
    virtual_passkeys = browser_type.name == "chromium"
    browser = browser_type.launch(executable_path=executable)
    context = browser.new_context(ignore_https_errors=True, viewport={"width": 390, "height": 844},
                                  has_touch=True, is_mobile=True, locale="en-US", service_workers="block")
    context.set_default_timeout(12000)
    context.add_init_script(f"""if (location.origin === '{issuer}') {{
      sessionStorage.setItem('lpbs:site-chrome', JSON.stringify({{brandName:'Vrooli', copyright:'Vrooli'}}))
    }}""")
    context.route("**/*", serve)
    context.on("page", lambda page: page.on("pageerror", lambda error: print(error.name, str(error)[:160])))
    app = open_console(driver)
    page = phone_page(app)
    page.goto(console + "/?launcher")
    page.get_by_test_id("launcher-open-project").click()
    page.get_by_role("button", name="/work/gallery").click()
    page.get_by_test_id("launcher-open-sources").wait_for()
    page.get_by_test_id("launcher-open-model").click()
    page.get_by_test_id("launcher-model-picker-search").fill("atlas")
    page.get_by_text("Local Atlas", exact=True).click()
    page.get_by_test_id("model-effort").select_option("high")
    before = page.evaluate("Object.fromEntries(Object.entries(localStorage))")
    assert page.evaluate("sessionStorage.length === 0")
    page.get_by_role("button", name="Vrooli plans", exact=True).click()
    page.get_by_role("button", name="Back to models").click()
    assert page.get_by_test_id("launcher-model-picker-search").input_value() == "atlas"
    assert page.get_by_test_id("model-effort").input_value() == "high"
    page.get_by_role("button", name="Vrooli plans", exact=True).click()
    signin = page.get_by_role("button", name="Sign in or create account")
    signin.wait_for()
    capture(page, "signed-out")
    # Hand the approval tab's URL to an independent system browser. Only the
    # system browser runs the approval app.
    app.route(issuer + "/auth/hosted*", lambda route: route.fulfill(
        content_type="text/html", body="<title>Opening browser</title>"))
    signin.focus()
    with app.expect_page() as opened:
        signin.press("Enter")
    handoff = opened.value
    handoff.wait_for_load_state()
    pending = page.get_by_test_id("account-connect-pending")
    pending.wait_for()
    ref = pending.locator("code").inner_text()
    assert page.get_by_test_id("account-connect-reopen").evaluate("el => document.activeElement === el")
    assert handoff.title() == "Opening browser"
    assert handoff.evaluate("window.opener === null")
    handoff_url = handoff.url
    assert handoff_url.startswith(issuer + "/auth/hosted#" + ref), handoff_url
    capture(page, "pending")
    approval = context.new_page()
    approval.goto(handoff_url)
    handoff.close()
    # Kill the initiating browser before approval. Only the server can learn
    # the outcome; the app never receives a completion event.
    app.close()
    if virtual_passkeys:
        cdp = context.new_cdp_session(approval)
        cdp.send("WebAuthn.enable")
        authenticator = cdp.send("WebAuthn.addVirtualAuthenticator", {"options": {
            "protocol": "ctap2", "transport": "internal", "hasResidentKey": True,
            "defaultBackupEligibility": True, "defaultBackupState": True,
            "hasUserVerification": True, "isUserVerified": True, "automaticPresenceSimulation": True,
        }})
    approval.get_by_test_id("email-input").fill("buyer@example.invalid")
    capture(approval, "login")
    with measure("email_to_code_field"):
        approval.get_by_test_id("submit-button").click()
        code = approval.get_by_label("6-digit sign-in code")
        code.wait_for()
    capture(approval, "code")
    message = Path(os.environ["TEST_HOSTED_MAILBOX"]) / "code"
    # An email preview in an independent tab must leave the code usable.
    link = message.with_name("link")
    preview = context.new_page()
    preview.goto(issuer + link.read_text())
    link.unlink()
    preview.get_by_test_id("confirm-sign-in").wait_for()
    assert preview.url == issuer + "/auth/verify"
    assert preview.evaluate("!JSON.stringify(history.state).includes('token=')")
    preview.close()
    proof = message.read_text()
    message.unlink()
    code.fill("111111" if proof == "000000" else "000000")
    approval.get_by_text("That code isn’t right", exact=False).wait_for()
    assert code.evaluate("el => document.activeElement === el && !el.value")
    capture(approval, "retry")
    with measure("verify_code"):
        with approval.expect_response(issuer + "/api/v1/auth/verify-code") as verified:
            code.fill(proof)
        assert verified.value.status == 200 and verified.value.headers["cache-control"] == "no-store"
        assert not {"access_token", "refresh_token"} & verified.value.json().keys()
    def session_cookies():
        cookies = {c["name"]: c for c in context.cookies(issuer + "/api/v1/auth/me")}
        for key in ("__Host-access_token", "__Secure-refresh_token"):
            assert cookies[key]["secure"] and cookies[key]["httpOnly"]
            assert cookies[key]["sameSite"] == "Lax"
        assert cookies["__Secure-refresh_token"]["path"] == "/api/v1/auth"
        return cookies

    # Signing in returns straight to the approval: no passkey offer between.
    allow = approval.get_by_role("button", name="Allow Aquila to use credits")
    allow.wait_for()
    assert approval.get_by_role("button", name="Not now", exact=True).count() == 0
    assert approval.get_by_test_id("save-passkey-button").count() == 0
    reference = approval.locator(".hosted-destination code").first
    assert reference.inner_text() == ref
    cookies = session_cookies()
    context.clear_cookies(name="__Host-access_token")
    approval.route(issuer + "/api/v1/auth/refresh", lambda route: route.fulfill(
        status=503, json={"error_type": "server_error", "message": "Temporary outage"}), times=1)
    approval.reload()
    retry = approval.get_by_role("button", name="Retry session check")
    retry.wait_for()
    assert urlsplit(approval.url).fragment.startswith(ref)
    assert not approval.get_by_test_id("email-input").count()
    capture(approval, "session-retry")
    with approval.expect_response(issuer + "/api/v1/auth/refresh") as rotation:
        retry.click()
    assert rotation.value.status == 200 and rotation.value.headers["cache-control"] == "no-store"
    assert not {"access_token", "refresh_token"} & rotation.value.json().keys()
    current = {c["name"]: c for c in context.cookies(issuer + "/api/v1/auth/me")}
    assert current["__Secure-refresh_token"]["value"] != cookies["__Secure-refresh_token"]["value"]
    assert reference.inner_text() == ref
    assert approval.evaluate("window.opener === null && document.referrer === ''")
    text = approval.locator("#root").inner_text()
    for phrase in ("use the AI credits", "within the spending caps you set", "disconnect it at any time",
                   "If someone sent you this link, decline it"):
        assert phrase in text, phrase
    capture(approval, "consent")
    with measure("approve_connect"):
        allow.click()
        approval.get_by_text("Computer connected", exact=True).first.wait_for()
        approval.get_by_text("Return to Aquila. It finishes connecting on its own.").wait_for()
    approval.goto(issuer + "/account/security")
    approval.get_by_role("heading", name="Active sessions").wait_for()
    if virtual_passkeys:
        # Enrol from Account security, then prove a passkey alone signs in.
        def ceremony(method, button):
            with approval.expect_response(lambda response: response.url.endswith(".PasskeyService/" + method)) as result:
                button.click()
            assert result.value.ok, (method, result.value.status)
            return result.value

        ceremony("FinishRegistration", approval.get_by_role("button", name="Add a passkey"))
        approval.get_by_text("Passkey added.", exact=True).wait_for()
        assert len(cdp.send("WebAuthn.getCredentials", authenticator)["credentials"]) == 1
        context.clear_cookies()
        with approval.expect_response(lambda response: response.url.endswith(".PasskeyService/FinishAuthentication")) as finished:
            approval.goto(issuer + "/auth/login?next=%2Faccount%2Fsecurity")
        result = finished.value
        assert result.ok, result.status
        assert result.headers.get("cache-control") == "no-store"
        assert result.json()["authenticated"]
        approval.get_by_role("heading", name="Active sessions").wait_for()
        current = session_cookies()
        saved = approval.get_by_role("list", name="Saved passkeys").get_by_role("listitem")
        saved.first.wait_for()
        approval.get_by_role("button", name="Verify identity").click()
        verification = approval.get_by_label("Verification code", exact=True)
        verification.wait_for()
        proof = message.read_text()
        message.unlink()
        verification.fill("111111" if proof == "000000" else "000000")
        verification.press("Enter")
        approval.get_by_role("alert").filter(has_text="could not verify").wait_for()
        assert verification.evaluate("el => document.activeElement === el && !el.value")
        capture(approval, "verification-retry")
        verification.fill(proof[:3] + " " + proof[3:])
        with approval.expect_response(lambda response: response.url.endswith(".AccountSecurityService/Reauthenticate")) as confirmed:
            verification.press("Enter")
        assert confirmed.value.ok and confirmed.value.json()["reauthenticated"]
        approval.get_by_text("Identity verified for the next few minutes.").wait_for()
        assert session_cookies()["__Secure-refresh_token"]["value"] == current["__Secure-refresh_token"]["value"]
        approval.get_by_role("button", name="Verify identity").click()
        with approval.expect_response(lambda response: response.url.endswith(".AccountSecurityService/Reauthenticate")) as passkey_check:
            approval.get_by_role("button", name="Use a passkey", exact=True).click()
        assert passkey_check.value.ok and passkey_check.value.json()["reauthenticated"]
        approval.get_by_text("Identity verified for the next few minutes.").wait_for()
        assert session_cookies()["__Secure-refresh_token"]["value"] == current["__Secure-refresh_token"]["value"]
        message.unlink()
        approval.get_by_role("button", name="Add a passkey").click()
        approval.get_by_text("This device already has a passkey for your account.").wait_for()
        assert saved.count() == 1
        assert len(cdp.send("WebAuthn.getCredentials", authenticator)["credentials"]) == 1
        saved.get_by_role("button", name="Rename").click()
        approval.get_by_label("Passkey name").fill("Travel phone")
        approval.get_by_role("button", name="Save", exact=True).click()
        saved.get_by_text("Travel phone", exact=True).wait_for()
        # A fresh authenticator in the same browser must generate a separate notice.
        cdp.send("WebAuthn.clearCredentials", authenticator)
        ceremony("FinishRegistration", approval.get_by_role("button", name="Add a passkey"))
        approval.get_by_text("Passkey added.", exact=True).wait_for()
        assert saved.count() == 2
        second = saved.filter(has_text="Passkey")
        second.get_by_role("button", name="Remove", exact=True).click()
        approval.get_by_role("button", name="Cancel", exact=True).click()
        assert saved.count() == 2
        second.get_by_role("button", name="Remove", exact=True).click()
        ceremony("RevokePasskey", approval.get_by_role("button", name="Remove passkey", exact=True))
        second.wait_for(state="detached")
        assert saved.count() == 1
        saved.get_by_text("Travel phone", exact=True).wait_for()
    approval.goto(issuer + "/account/security")
    disconnect = approval.get_by_role("button", name="Disconnect Google")
    try:
        disconnect.wait_for()
    except Exception:
        if folder := os.getenv("HOSTED_BROWSER_EVIDENCE"):
            approval.screenshot(path=Path(folder) / "security-load-failure.png", full_page=True)
        raise
    assert "fixture-private-subject" not in approval.content()
    if not virtual_passkeys:
        approval.get_by_text("No passkeys saved.", exact=True).wait_for()
    capture(approval, "linked-provider")
    approval.route("**/RemoveProviderLink", lambda route: route.abort(), times=1)
    for attempt in range(2):
        disconnect.click()
        verification = approval.get_by_label("Verification code", exact=True)
        verification.wait_for()
        assert not approval.get_by_role("button", name="Use a passkey", exact=True).count()
        capture(approval, "disconnect-provider")
        verification.fill(message.read_text())
        message.unlink()
        approval.get_by_role("button", name="Verify and disconnect").click()
        approval.get_by_text("could not confirm the change" if not attempt else "Google was disconnected").wait_for()
        approval.reload()
        approval.get_by_role("heading", name="Active sessions").wait_for()
        if not attempt:
            disconnect.wait_for()
    approval.get_by_role("list", name="Active sessions").get_by_role("listitem").first.wait_for()
    assert not disconnect.count()
    with measure("cold_start_to_connected"):
        # A fresh app process learns the outcome from the server alone.
        app = open_console(driver)
        page = phone_page(app)
        page.goto(console)
        assert page.url == console + "/" and not app.cookies()
        page.get_by_role("heading", name="Your account").wait_for()
    assert page.get_by_role("button", name="Sign in or create account").count() == 0
    assert "buyer@example.invalid" not in page.locator("body").inner_text()
    capture(page, "connected")
    # Redeeming the approval created the machine's own session on the account.
    approval.goto(issuer + "/account/security")
    approval.get_by_role("heading", name="Active sessions").wait_for()
    approval.get_by_text("Connected computer", exact=True).wait_for()
    capture(approval, "security-connected-computer")
    previous = len(catalog_reads)
    with measure("return_to_model"):
        page.get_by_role("button", name="Back to models").click()
        page.get_by_test_id("model-effort").wait_for()
        assert len(catalog_reads) > previous
        assert page.get_by_test_id("launcher-model-picker-search").input_value() == ""
        assert page.get_by_test_id("model-effort").input_value() == "high"
        assert not page.evaluate("document.body.dataset.launchRequested")
        returned = page.evaluate("Object.fromEntries(Object.entries(localStorage))")
        assert returned == before, page.evaluate("""Object.entries(localStorage)
            .filter(([key]) => key.startsWith('web-console:action-failure:v1:'))
            .map(([,value]) => JSON.parse(value).report.operation)""")
        page.get_by_text("No per-use charge.", exact=True).wait_for()
        page.wait_for_function("[...document.querySelectorAll('button')].some(b => b.textContent.startsWith('Use model') && !b.disabled && !b.getAttribute('aria-busy'))")
    capture(page, "return-model")
    page.get_by_role("button", name="Use model", exact=True).click()
    assert "gallery" in page.get_by_test_id("launcher-open-project").inner_text()
    assert "Local Atlas" in page.get_by_test_id("launcher-open-model").inner_text()
    assert "On device" in page.get_by_test_id("launcher-open-sources").inner_text()
    assert not page.evaluate("document.body.dataset.launchRequested")
    app.close()
    app = open_console(driver)
    page = phone_page(app)
    page.goto(console)
    assert not app.cookies()
    assert page.evaluate("sessionStorage.length === 0")
    page.get_by_role("heading", name="Your account").wait_for()
    with measure("disconnect"):
        page.get_by_role("button", name="Sign out").click()
        page.get_by_role("button", name="Sign in or create account").wait_for()
    app.close()
    app = open_console(driver)
    page = phone_page(app)
    page.goto(console)
    page.get_by_role("button", name="Sign in or create account").wait_for()
    assert page.evaluate("sessionStorage.length === 0")
    saved_preferences = page.evaluate("Object.fromEntries(Object.entries(localStorage))")
    after = saved_preferences.copy()
    assert after.pop("wc-launcher-model-choice:local:claude") == '["ollama","atlas"]'
    assert after.pop('wc-launcher-model-choice:local:claude:tuning:["ollama","atlas"]') == '{"contextLimit":null,"effort":"high"}'
    assert before == after, [key for key in before.keys() | after.keys() if before.get(key) != after.get(key)]
    # The server owns an unfinished approval, even after the app process exits.
    app.route(issuer + "/auth/hosted*", lambda route: route.fulfill(
        content_type="text/html", body="<title>Opening browser</title>"))
    with app.expect_page() as opened:
        page.get_by_role("button", name="Sign in or create account").click()
    opened.value.wait_for_load_state()
    page.get_by_test_id("account-connect-pending").wait_for()
    second_ref = page.get_by_test_id("account-connect-pending").locator("code").inner_text()
    assert second_ref != ref
    app.close()
    app = open_console(driver)
    page = phone_page(app)
    page.goto(console)
    reopened = page.get_by_test_id("account-connect-pending")
    reopened.wait_for()
    assert reopened.locator("code").inner_text() == second_ref
    assert page.url == console + "/" and not app.cookies()
    assert page.evaluate("sessionStorage.length === 0")
    assert page.evaluate("Object.fromEntries(Object.entries(localStorage))") == saved_preferences
    capture(page, "pending-reopened")
    page.get_by_role("button", name="Cancel", exact=True).focus()
    page.get_by_role("button", name="Cancel", exact=True).press("Enter")
    restored = page.get_by_role("button", name="Sign in or create account")
    restored.wait_for()
    page.wait_for_function("document.activeElement && document.activeElement.textContent.includes('Sign in or create account')")
    page.reload()
    page.get_by_role("button", name="Sign in or create account").wait_for()
    assert page.get_by_test_id("account-connect-pending").count() == 0
    page.goto(console + "/?launcher")
    page.get_by_test_id("launcher-open-sources").wait_for()
    assert "gallery" in page.get_by_test_id("launcher-open-project").inner_text()
    assert "Local Atlas" in page.get_by_test_id("launcher-open-model").inner_text()
    page.get_by_test_id("launcher-open-model").click()
    page.get_by_text("Nova", exact=True).click()
    page.get_by_role("button", name="Use model", exact=True).click()
    page.get_by_test_id("launcher-submit-selection").click()
    confirm = page.get_by_role("button", name="Start", exact=True)
    confirm.wait_for()
    for width, height in [(320, 568), (390, 844), (768, 1024), (1280, 800)]:
        page.set_viewport_size({"width": width, "height": height})
        # Ignore the visually hidden 1px accessibility text when measuring visible labels.
        folder = os.getenv("HOSTED_BROWSER_EVIDENCE")
        page.screenshot(path=Path(folder) / f"confirm-{width}.png" if folder else None, animations="disabled")
        assert confirm.evaluate("""button => {
            const rect = button.getBoundingClientRect()
            return rect.top >= 0 && rect.bottom <= innerHeight &&
                [...button.querySelectorAll('*'), button].every(el =>
                    el.clientWidth <= 1 || el.scrollWidth <= el.clientWidth)
        }"""), ("clipped paid confirmation", width, confirm.bounding_box(), confirm.evaluate(
            "b => [...b.querySelectorAll('*'), b].map(e => [e.tagName,e.clientWidth,e.scrollWidth])"))
    page.get_by_text("1,000 tokens", exact=False).last.wait_for()
    capture(page, "review-paid")
    page.get_by_role("button", name="Cancel", exact=True).click()
    assert not page.evaluate("document.body.dataset.launchRequested")
    me = context.request.get(issuer + "/api/v1/auth/me")
    assert me.status == 200 and me.json()["user"]["email"] == "buyer@example.invalid"
    if virtual_passkeys:
        # The website session survived the machine sign-out. A fresh sign-in
        # using only the removed credential must fail and keep email available.
        context.clear_cookies()
        with approval.expect_response(lambda response: response.url.endswith(".PasskeyService/FinishAuthentication")) as rejected:
            approval.goto(issuer + "/auth/login")
        assert rejected.value.status == 401
        approval.get_by_text("Passkey sign-in was not accepted. Continue with email.").wait_for()
        assert approval.get_by_test_id("email-input").is_enabled()
        assert approval.get_by_test_id("email-input").get_attribute("aria-invalid") == "false"
        assert not any(
            c["name"] in ("__Host-access_token", "__Secure-refresh_token")
            for c in context.cookies(issuer + "/api/v1/auth/me"))
        capture(approval, "removed")
    app.close()
    browser.close()
# Each mount resumes first (the server owns any open approval); exactly two
# approvals begin, and the second ends in a cancel, not a stale poll.
assert connect_actions[0] == "resume" and connect_actions.count("begin") == 2, connect_actions
assert "cancel" in connect_actions[connect_actions.index("begin", connect_actions.index("begin") + 1):], connect_actions
print("connect journey passed", stages)
