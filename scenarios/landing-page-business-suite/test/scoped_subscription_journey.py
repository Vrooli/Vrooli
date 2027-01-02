"""LPBS account-bound app checkout through Chrome and a loopback payment provider."""

import base64
import json
import hashlib
import os
from pathlib import Path
import re
import sys
import time
from urllib.parse import parse_qs, urlencode, urljoin, urlsplit

from playwright.sync_api import expect, sync_playwright

from journey_video import hold, save, video_options

base = sys.argv[1]
assert urlsplit(base).hostname == "127.0.0.1"
journey = sys.argv[2] if len(sys.argv) > 2 else "default-account"
bundle_first = journey == "bundle-first"
aquila = journey == "aquila-plus"
second_app = journey == "second-app-upgrade"
standalone_key = "web-console" if second_app or aquila else "audio-tools"
standalone_name = "Aquila" if aquila else "Web Console" if second_app else "Audio Tools"
standalone_features = {"agent.session", "web-console.command-generation"} if aquila else {"agents" if second_app else "transcribe"}
standalone_minor = 1200 if second_app else 1000
standalone_price = sys.argv[3] if aquila else "price_at7_web" if second_app else "price_at7_browser_audio"
switch_accounts = journey.startswith("account-switch-")
switch_workspace = journey == "same-identity-workspace"
pay_after_switch_back = journey == "account-switch-payment-after-signin"
evidence = os.getenv("VROOLI_AT7_BROWSER_EVIDENCE")
video_output = os.getenv("VROOLI_J15_BUNDLE_VIDEO") if bundle_first else None
times = {}
entry = {}
buyer = "buyer@example.invalid"
alternate = "other-buyer@example.invalid"


def screenshot(page, name):
    if evidence:
        if switch_workspace:
            name = "same-identity-" + name
        elif aquila:
            name = "aquila-" + name
        elif second_app:
            name = "second-app-" + name
        page.screenshot(path=str(Path(evidence) / f"at7-{name}.png"), full_page=True)


def check_phone(page, name, control):
    page.set_viewport_size({"width": 390, "height": 844})
    try:
        expect(control).to_be_visible()
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        bounds = control.bounding_box()
        assert bounds and 0 <= bounds["x"] and bounds["x"] + bounds["width"] <= 390
        screenshot(page, name + "-phone")
    finally:
        page.set_viewport_size(viewport)


def elapsed(start):
    return round((time.monotonic() - start) * 1000)


def sign_in(page, context, email, checkout=False):
    if not checkout:
        page.goto(base + "/account")
    page.get_by_test_id("email-input").fill(email)
    page.get_by_test_id("submit-button").click()
    expect(page.get_by_test_id("code-input")).to_be_visible()
    mail = context.request.get(base + "/__j15/mail?" + urlencode({"email": email}))
    assert mail.ok, mail.status
    code = mail.json()["code"]
    assert re.fullmatch(r"\d{6}", code)
    page.get_by_test_id("code-input").fill(code)
    dismiss = page.get_by_role("button", name="Not now", exact=True)
    account_heading = page.get_by_role("heading", name="Review your subscription" if checkout else "Your account", exact=True)
    expect(dismiss.or_(account_heading)).to_be_visible()
    if dismiss.is_visible():
        dismiss.click()
    expect(account_heading).to_be_visible()
    if not checkout:
        expect(page.get_by_text(email, exact=False)).to_be_visible()
    accounts = context.request.get(base + "/api/v1/business-accounts")
    assert accounts.ok, accounts.status
    accounts = accounts.json()["accounts"]
    assert len(accounts) == 1 and accounts[0]["id"].startswith("personal:"), len(accounts)
    return accounts[0]["id"]


def assert_personal_subscription_state(context, state):
    response = context.request.post(base + "/landing_page_business_suite.v1.AccountService/GetMySubscription", data={})
    assert response.ok and response.json()["status"]["state"] == "SUBSCRIPTION_STATE_" + state


def sign_out(page, context):
    with page.expect_response(lambda response: response.url.endswith("/auth/logout")) as logout:
        page.get_by_role("button", name="Sign out", exact=True).click()
    assert logout.value.ok, logout.value.status
    signed_out = context.request.get(base + "/api/v1/entitlements")
    assert signed_out.status == 401, signed_out.status


def show_account_from_return(page):
    expect(page.locator('[data-thank-you="checkout"]').get_by_role("heading", level=1)).to_be_visible()
    page.get_by_role("link", name="View your account", exact=True).click()
    expect(page.get_by_role("heading", name="Your account", exact=True)).to_be_visible()


def read_scope(context, email, expect_access, bundle=False):
    connect = context.request.post(base + "/landing_page_business_suite.v1.AccountService/GetEntitlements", data={})
    assert connect.ok, connect.status
    body = connect.json()
    grants = body.get("appAccess", [])
    wanted_apps = ["audio-tools", "web-console"] if bundle else [standalone_key] if expect_access else []
    expected = [{"appKey": key, "bundleKey": "business_suite", "status": "active"} for key in wanted_apps]
    assert grants == expected, grants
    signed = context.request.get(base + "/api/v1/entitlements")
    assert signed.ok, signed.status
    assert signed.headers.get("cache-control") == "no-store"
    snapshot = signed.json()
    assert snapshot["user_identity"] == email and snapshot["lease"], "missing account-bound lease"
    effective_features = {grant["app_key"]: set(grant["features"]) for grant in snapshot.get("app_entitlements", [])}
    wanted_features = {standalone_key: standalone_features} if expect_access else {}
    if bundle:
        wanted_features = {"audio-tools": {"transcribe", "enhanced_export"}, "web-console": {"agents"}}
    assert effective_features == wanted_features, effective_features
    if expect_access:
        expected_price = "price_at7_browser_bundle" if bundle else standalone_price
        assert body["priceId"] == expected_price, body["priceId"]
        assert snapshot["price_id"] == expected_price, snapshot["price_id"]
    return grants, snapshot["lease"]


def check_lease(context, lease, account, allowed, bundle=False):
    response = context.request.post(base + "/__j15/verify-entitlement", data={"lease": lease, "account": account})
    assert response.ok, f"no valid lease for the authenticated account ({response.status})"
    assert response.json() == {"audio_tools": allowed and (bundle or standalone_key == "audio-tools"),
                               "web_console": allowed and (bundle or standalone_key == "web-console")}


def verify_alternate_return(page, context, other_account):
    expect(page.get_by_text(alternate, exact=False)).to_be_visible()
    expect(page.get_by_text("No subscription yet", exact=True)).to_be_visible()
    expect(page.get_by_text(f"Includes {standalone_name}.", exact=True)).to_have_count(0)
    _, alternate_lease = read_scope(context, alternate, expect_access=False)
    check_lease(context, alternate_lease, other_account, allowed=False)
    screenshot(page, journey + "-alternate-return")


def choose_workspace_pending_checkout(page, context, workspace, account):
    verifier = "at7-fixture-verifier-" * 3
    challenge = base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).decode().rstrip("=")
    installation = "at7-workspace-installation"
    resource = "audio-tools"
    audience = "scenario:" + resource
    scopes = ["audio-tools:read"]
    callback = base + "/__j15/desktop-callback"
    page.goto(base + "/auth/login?" + urlencode({
        "desktop_link": "true", "app": "Audio Tools", "resource": resource, "audience": audience,
        "installation_id": installation, "scopes": scopes[0], "redirect_uri": callback,
        "code_challenge": challenge, "code_challenge_method": "S256", "state": "fixture-workspace",
    }))
    page.get_by_test_id("email-input").fill(buyer)
    page.get_by_test_id("submit-button").click()
    expect(page.get_by_test_id("code-input")).to_be_visible()
    mail = context.request.get(base + "/__j15/mail")
    assert mail.ok, mail.status
    page.get_by_test_id("code-input").fill(mail.json()["code"])
    expect(page.get_by_test_id("desktop-account-selection").get_by_role("heading", level=1)).to_be_visible()
    expect(page.get_by_role("button", name=re.compile("Personal account"))).to_be_visible()
    screenshot(page, "workspace-chooser")
    page.get_by_role("button", name=re.compile("Fixture workspace")).click()
    page.wait_for_url(re.compile(re.escape(callback) + r"\?"))
    returned = parse_qs(urlsplit(page.url).query)
    assert returned["state"] == ["fixture-workspace"] and len(returned["code"]) == 1
    proof = context.request.get(base + "/__j15/desktop-proof")
    assert proof.ok
    request = {"code": returned["code"][0], "code_verifier": verifier, "installation_id": installation, "resource": resource}
    endpoint = base + "/api/v1/desktop/links/redeem"
    headers = {"Authorization": "Bearer " + proof.text()}
    bad = context.request.post(endpoint, headers=headers, data={**request, "installation_id": "wrong-installation"})
    assert bad.status == 401, bad.status
    redeemed = context.request.post(endpoint, headers=headers, data=request)
    assert redeemed.ok, redeemed.status
    result = redeemed.json()
    assert result["link"]["installation_id"] == installation
    assert result["business_account_id"] == workspace
    assert result["local_principal"] == "desktop-workspace-fixture"
    receipt = {"lease": result["entitlement_lease"]["token"], "account": workspace,
               "installation": installation, "resource": resource, "audience": audience,
               "link": result["link"]["id"], "scopes": scopes}
    verification = base + "/__j15/verify-entitlement"
    verified = context.request.post(verification, data=receipt)
    assert verified.ok and verified.json() == {"audio_tools": False, "web_console": False}, verified.status
    for substitution in ({"account": account}, {"installation": "another-installation"}):
        refused = context.request.post(verification, data={**receipt, **substitution})
        assert refused.status == 403, refused.status
    replay = context.request.post(endpoint, headers=headers, data=request)
    assert replay.status == 401, replay.status
    return receipt


def select_workspace_scope(page, context, workspace):
    endpoint = base + "/api/v1/entitlements?" + urlencode({"business_account_id": workspace})
    result = page.evaluate("""async endpoint => {
      const response = await fetch(endpoint, {cache: 'no-store'});
      return {status: response.status, cache: response.headers.get('cache-control'),
              body: await response.json()};
    }""", endpoint)
    assert result["status"] == 200 and result["cache"] == "no-store", result["status"]
    snapshot = result["body"]
    assert snapshot["user_identity"] == buyer and snapshot["lease"]
    assert not snapshot.get("app_entitlements"), "workspace borrowed personal entitlements"
    check_lease(context, snapshot["lease"], workspace, allowed=False)
    return snapshot["lease"]


def assert_lease_refused(context, lease, account):
    refused = context.request.post(base + "/__j15/verify-entitlement", data={"lease": lease, "account": account})
    assert refused.status == 403, refused.status


def exercise_bundle_upgrade(page, context, account):
    steps = [
        ("Use declined test card", "-$6.00", "$17.40", "$11.40", False),
        ("Cancel pending upgrade", "-$6.00", "$17.40", "$11.40", False),
        ("Pay prorated amount", "-$4.00", "$11.60", "$7.60", True),
    ]
    if second_app:
        steps = [
            ("Use declined test card", "-$7.20", "$17.40", "$10.20", False),
            ("Cancel pending upgrade", "-$7.20", "$17.40", "$10.20", False),
            ("Pay prorated amount", "-$4.80", "$11.60", "$6.80", True),
        ]
    observed = []
    for action, credit, charge, due, bundle in steps:
        page.get_by_role("button", name="Manage billing", exact=True).click()
        expect(page.get_by_role("heading", name="Upgrade to Business Suite", exact=True)).to_be_visible()
        expect(page.get_by_text(f"Unused {standalone_name} credit: {credit}", exact=True)).to_be_visible()
        expect(page.get_by_text(f"Remaining Business Suite charge: {charge}", exact=True)).to_be_visible()
        expect(page.get_by_text(f"Total due today: {due}", exact=True)).to_be_visible()
        if bundle:
            screenshot(page, "bundle-upgrade-quote")
        start = time.monotonic()
        page.get_by_role("button", name=action, exact=True).click()
        expect(page.get_by_role("heading", name="Your account", exact=True)).to_be_visible()
        scoped, lease = read_scope(context, buyer, expect_access=True, bundle=bundle)
        check_lease(context, lease, account, allowed=True, bundle=bundle)
        included = "Includes Audio Tools, Web Console." if bundle else f"Includes {standalone_name}."
        expect(page.get_by_text(included, exact=True)).to_be_visible()
        expect(page.get_by_text("Active", exact=True)).to_be_visible()
        observed.append({"action": action, "credit": credit, "charge": charge, "quoted_due": due,
                         "app_grants": [grant["appKey"] for grant in scoped], "return_ms": elapsed(start)})
    screenshot(page, "bundle-upgrade-account")
    return observed


viewport = {"width": 1280, "height": 920}
with sync_playwright() as pw, video_options(video_output, viewport) as video:
    browser = pw.chromium.launch(executable_path="/usr/bin/google-chrome", headless=True, args=["--no-sandbox", "--disable-background-networking", "--disable-component-update"])
    context = browser.new_context(viewport=viewport, service_workers="block", **video)
    context.route("**/*", lambda route: route.continue_() if urlsplit(route.request.url).hostname == "127.0.0.1" else route.abort())
    page = context.new_page()
    if bundle_first or aquila:
        page.on("console", lambda message: print(f"browser {message.type}: {message.text}") if message.type in ("error", "warning") else None)
        page.on("response", lambda response: print(f"browser {response.status} {urlsplit(response.url).path}") if response.status >= 400 else None)
    storefront = os.getenv("VROOLI_J15_BUNDLE_STOREFRONT", "") if bundle_first else ""
    if storefront:
        parsed_storefront = urlsplit(storefront)
        assert parsed_storefront.scheme == "http" and parsed_storefront.hostname == "127.0.0.1" and not parsed_storefront.username
        first = page.goto(storefront, wait_until="domcontentloaded")
        assert first and first.ok
        storefront_sha256 = hashlib.sha256(first.body()).hexdigest()
        hold(page, video_output, page.get_by_role("heading", level=1))
        link_header = first.headers.get("link", "")
        assert "</private-rehearsal/bundle/>" in link_header, link_header
        launcher_url = urljoin(storefront, "/private-rehearsal/bundle/")
        launcher = page.goto(launcher_url, wait_until="domcontentloaded")
        assert launcher and launcher.ok
        launcher_sha256 = hashlib.sha256(launcher.body()).hexdigest()
        handoff = page.locator('a[href="/maintained/bundle/"]')
        expect(handoff).to_be_visible()
        hold(page, video_output, handoff)
        page.route(urljoin(storefront, "/maintained/bundle/"), lambda route: route.fulfill(status=302, headers={"location": base + "/account"}, body=""))
        handoff.click()
        page.wait_for_url(re.compile(re.escape(base) + r"/(?:account|auth/login)"))
        entry = {"entry_storefront": storefront, "entry_storefront_sha256": storefront_sha256,
                 "launcher": launcher_url, "launcher_sha256": launcher_sha256}
    start = time.monotonic()
    account = sign_in(page, context, buyer)
    try:
        expect(page.get_by_text("No subscription yet", exact=True)).to_be_visible()
    except AssertionError:
        print(page.locator("body").inner_text())
        raise
    times["sign_in_ms"] = elapsed(start)
    hold(page, video_output, page.get_by_text("No subscription yet", exact=True))

    if aquila:
        # These URLs can be opened without completing any transaction.
        support = context.new_page()
        support.set_viewport_size({"width": 390, "height": 844})
        for suffix, heading in (("credits", "Check your credit balance."),
                                ("credits&origin=app", "Check your balance in the app."),
                                ("refund", "Check your request.")):
            support.goto(base + "/thank-you?type=" + suffix)
            expect(support.get_by_role("heading", name=heading, exact=True)).to_be_visible()
            expect(support.locator(".site-status-success")).to_have_count(0)
        screenshot(support, "unconfirmed-refund-phone")
        # Keep notifications out of the test. Emulate only the feedback receipt.
        support.route("**/CreateFeedback", lambda route: route.fulfill(json={"success": True, "id": "42"}))
        support.goto(base + "/contact?topic=refund")
        expect(support.get_by_role("link", name="Check refund eligibility in the terms")).to_be_visible()
        for field, value in (("email", buyer), ("subject", "Refund request"), ("message", "Please review my invoice.")):
            support.locator(f'[name="{field}"]').fill(value)
        support.get_by_role("button", name="Send message", exact=True).click()
        expect(support.get_by_text("Reference #42", exact=True)).to_be_visible()
        expect(support.get_by_text("pending review", exact=False)).to_be_visible()
        assert support.evaluate("document.documentElement.scrollWidth <= innerWidth")
        screenshot(support, "request-received-phone")
        support.close()

    page.goto(base + "/thank-you?type=checkout")
    show_account_from_return(page)
    expect(page.get_by_text("No subscription yet", exact=True)).to_be_visible()

    if switch_workspace:
        workspace_created = context.request.post(base + "/api/v1/business-accounts", data={"display_name": "Fixture workspace"})
        assert workspace_created.status == 201, workspace_created.status
        workspace = workspace_created.json()["id"]
        assert workspace != account and not workspace.startswith("personal:")
        memberships = context.request.get(base + "/api/v1/business-accounts").json()["accounts"]
        assert {item["id"] for item in memberships} == {workspace, account}, "one customer must own both scopes"
        seeded = context.request.post(base + "/__j15/workspace-customer?" + urlencode({"business_account_id": workspace}))
        assert seeded.status == 204, seeded.status
        assert_personal_subscription_state(context, "INACTIVE")

    start = time.monotonic()
    # This is the normal LPBS checkout deep link with the selected account.
    checkout_url = base + "/checkout?" + urlencode({"price_id": "price_at7_browser_bundle" if bundle_first else standalone_price, "business_account_id": account})
    payment = context.new_page() if switch_accounts or switch_workspace else page
    checkout_results = []
    payment.on("response", lambda response: checkout_results.append(response.status)
               if response.url.endswith("/CreateCheckoutSession") else None)
    if aquila:
        sign_out(page, context)
        payment.goto(base + "/checkout?" + urlencode({"price_id": standalone_price}))
        expect(payment.get_by_role("button", name=re.compile("Continue to Stripe"))).to_have_count(0)
        login = payment.get_by_role("link", name="Sign in to continue", exact=True)
        check_phone(payment, "sign-in", login)
        login.click()
        assert sign_in(payment, context, buyer, checkout=True) == account
        assert parse_qs(urlsplit(payment.url).query)["price_id"] == [standalone_price]
        expect(payment.get_by_role("link", name="Account", exact=True).first).to_be_visible()
        expect(payment.get_by_role("link", name="Sign in", exact=True)).to_have_count(0)
        entry["signed_out_return_to_offer"] = True
    else:
        payment.goto(checkout_url)
    offer = payment.get_by_role("region", name="Plan details")
    plan_name = "Aquila Plus" if aquila else "Business Suite" if bundle_first else standalone_name
    expect(offer.get_by_role("heading", name=plan_name, exact=True)).to_be_visible()
    expected_minor = 2900 if bundle_first else standalone_minor
    dollars, cents = divmod(expected_minor, 100)
    expect(offer.get_by_text(f"${dollars}.{cents:02d} / month", exact=True)).to_be_visible()
    if not bundle_first:
        expect(payment.get_by_text(re.compile(f"this subscription is for {plan_name}"))).to_be_visible()
    times["offer_details_ms"] = elapsed(start)
    if not switch_accounts:
        screenshot(payment, "scoped-offer")
    hold(payment, video_output, offer)
    if aquila:
        expect(offer.get_by_text("7,000 AI credits a month", exact=True)).to_be_visible()
        assert not checkout_results
        confirm = payment.get_by_role("button", name="Continue to Stripe for Personal account", exact=True)
        check_phone(payment, "offer", confirm)
        confirm.click()
    assert context.request.post(base + "/__j15/checkout-proceed").status == 204

    try:
        expect(payment.get_by_role("heading", name="Mock Stripe · test only")).to_be_visible(timeout=15000)
    except AssertionError:
        print("Checkout response statuses", checkout_results, "alerts", payment.get_by_role("alert").all_inner_texts())
        raise
    if switch_accounts:
        start = time.monotonic()
        sign_out(page, context)
        other_account = sign_in(page, context, alternate)
        assert account != other_account
        expect(page.get_by_text("No subscription yet", exact=True)).to_be_visible()
        times["switch_to_alternate_ms"] = elapsed(start)

        with page.expect_response(lambda response: response.url.endswith("/CreateCheckoutSession")) as refusal:
            page.goto(checkout_url)
        assert refusal.value.status == 403, refusal.value.status
        expect(page.get_by_text("Checkout failed", exact=True)).to_be_visible()
        expect(page.get_by_text("Sign in to the account selected for this checkout.")).to_be_visible()
        expect(page.get_by_role("link", name="View your account", exact=True)).to_be_visible()
        expect(page.get_by_role("button", name="Retry checkout")).to_have_count(0)
        expect(payment.get_by_role("heading", name="Mock Stripe · test only")).to_be_visible()
        cross = context.request.get(base + "/api/v1/entitlements?" + urlencode({"business_account_id": account}))
        assert cross.status == 403, cross.status
        if pay_after_switch_back:
            page.get_by_role("link", name="View your account", exact=True).click()
            expect(page.get_by_text("No subscription yet", exact=True)).to_be_visible()
            start = time.monotonic()
            sign_out(page, context)
            assert sign_in(page, context, buyer) == account
            expect(page.get_by_text("No subscription yet", exact=True)).to_be_visible()
            times["switch_back_before_payment_ms"] = elapsed(start)

    if switch_workspace:
        started = time.monotonic()
        workspace_desktop_lease = choose_workspace_pending_checkout(page, context, workspace, account)
        old_workspace_lease = select_workspace_scope(page, context, workspace)
        assert_lease_refused(context, old_workspace_lease, account)
        forged = context.request.get(base + "/api/v1/entitlements?business_account_id=not-a-member")
        assert forged.status == 403, forged.status
        refused = context.request.post(base + "/landing_page_business_suite.v1.LandingPagePaymentsService/CreateCheckoutSession", data={
            "priceId": "price_at7_browser_audio", "businessAccountId": "not-a-member",
        })
        assert refused.status == 403, refused.status
        times["scope_switch_pending_ms"] = elapsed(started)

    payment.get_by_label("Test card number").fill("4242 4242 4242 4242")
    hold(payment, video_output, payment.get_by_role("heading", name="Mock Stripe · test only"))
    start = time.monotonic()
    payment.get_by_role("button", name="Pay with test card").click()
    expect(payment.locator('[data-thank-you="checkout"]').get_by_role("heading", level=1)).to_be_visible()
    provider_return = payment.url
    times["provider_return_ms"] = elapsed(start)
    hold(payment, video_output, payment.locator('[data-thank-you="checkout"]').get_by_role("heading", level=1))
    start = time.monotonic()
    show_account_from_return(payment)
    if switch_accounts and not pay_after_switch_back:
        verify_alternate_return(payment, context, other_account)
        times["alternate_return_ms"] = elapsed(start)

        start = time.monotonic()
        sign_out(payment, context)
        assert sign_in(payment, context, buyer) == account
        times["switch_back_to_buyer_ms"] = elapsed(start)
        start = time.monotonic()
        payment.goto(provider_return)
        show_account_from_return(payment)

    if switch_workspace:
        assert page != payment
        select_workspace_scope(page, context, workspace)
        screenshot(payment, "workspace-purchase-return")
    page = payment
    expect(page.get_by_text("Includes Audio Tools, Web Console." if bundle_first else f"Includes {standalone_name}.", exact=True)).to_be_visible()
    expect(page.get_by_text("Active", exact=True)).to_be_visible()
    if not bundle_first:
        assert page.get_by_text("Every suite app is included with your account.").count() == 0
    times["entitlement_visible_ms"] = elapsed(start)
    screenshot(page, journey + "-buyer-return" if switch_accounts else "scoped-account")
    scoped, buyer_lease = read_scope(context, buyer, expect_access=True, bundle=bundle_first)
    if aquila:
        check_lease(context, buyer_lease, account, allowed=True)
        plan = page.get_by_role("region", name="Plan", exact=True)
        expect(plan).to_contain_text("Aquila Plus")
        expect(plan).not_to_contain_text("Solo")
        apps = page.get_by_role("region", name="Your apps", exact=True)
        expect(apps.get_by_role("listitem")).to_have_count(1)
        expect(apps.get_by_role("link", name="Aquila", exact=True)).to_be_visible()
        check_phone(page, "account", page.get_by_text("Includes Aquila.", exact=True))
        page.get_by_role("link", name="Manage credits", exact=True).click()
        balance = page.get_by_test_id("credits-available")
        expect(balance).to_have_text(re.compile(r"^7,000\s+"))
        expect(page.get_by_text("Test mode", exact=True)).to_be_visible()
        check_phone(page, "invoice", balance)
        refund = context.request.post(base + "/__j15/refund-aquila")
        assert refund.status == 204, refund.text()
        page.get_by_role("button", name="Refresh balance", exact=True).click()
        expect(balance).to_have_text(re.compile(r"^0\s+"))
        check_phone(page, "refunded", balance)
        entry.update(phone_width=390, signed_aquila_only=True, display_credits=7000,
                     invoice_deliveries=3, delayed_invoice_after_refund=True, refund_deliveries=2, refunded_balance=0)
    upgrade_steps = exercise_bundle_upgrade(page, context, account) if journey == "bundle-upgrade" or switch_workspace or second_app else []
    if second_app:
        _, upgraded_lease = read_scope(context, buyer, expect_access=True, bundle=True)
        sign_out(page, context)
        other_account = sign_in(page, context, alternate)
        assert other_account != account
        assert_lease_refused(context, buyer_lease, other_account)
        assert_lease_refused(context, upgraded_lease, other_account)
        page.goto(provider_return)
        show_account_from_return(page)
        verify_alternate_return(page, context, other_account)
        entry = {"standalone_app": standalone_key, "different_identity_no_grants": True,
                 "cross_identity_standalone_and_bundle_leases_denied": True}
    if switch_accounts:
        check_lease(context, buyer_lease, account, allowed=True)
        cross = context.request.post(base + "/__j15/verify-entitlement", data={"lease": buyer_lease, "account": other_account})
        assert cross.status == 403, cross.status
        if pay_after_switch_back:
            sign_out(page, context)
            assert sign_in(page, context, alternate) == other_account
            start = time.monotonic()
            page.goto(provider_return)
            show_account_from_return(page)
            verify_alternate_return(page, context, other_account)
            times["alternate_return_ms"] = elapsed(start)
    if switch_workspace:
        assert_personal_subscription_state(context, "ACTIVE")
        assert_lease_refused(context, buyer_lease, workspace)
        _, upgraded_lease = read_scope(context, buyer, expect_access=True, bundle=True)
        check_lease(context, upgraded_lease, account, allowed=True, bundle=True)
        assert_lease_refused(context, upgraded_lease, workspace)
        current_workspace_lease = select_workspace_scope(page, context, workspace)
        assert_lease_refused(context, current_workspace_lease, account)
        assert_lease_refused(context, old_workspace_lease, account)
        old_desktop = context.request.post(base + "/__j15/verify-entitlement", data=workspace_desktop_lease)
        assert old_desktop.ok and old_desktop.json() == {"audio_tools": False, "web_console": False}
        entry = {"single_identity_two_memberships": True, "pending_return_workspace_scope_confirmed": True,
                 "signed_desktop_scope_binding_verified": True, "wrong_installation_and_link_replay_denied": True,
                 "cross_lease_denials": 5, "non_member_checkout_and_entitlement_denied": True,
                 "personal_purchase_and_upgraded_portal_customer": True}
    print(json.dumps({"journey": journey, "scope": scoped, "price_minor": 2900 if bundle_first else standalone_minor, "interval": "month", "selected_account_matched": True, **entry,
                      "return_without_payment_granted_access": False, "switched_distinct_authenticated_accounts": switch_accounts or second_app,
                      **({"upgrade_steps": upgrade_steps} if upgrade_steps else {}),
                      **({"alternate_checkout_denied": True, "alternate_entitlement_denied": True, "signed_lease_account_bound": True} if switch_accounts else {}), **times}))
    hold(page, video_output, page.get_by_text("Includes Audio Tools, Web Console.", exact=True), 1800)
    save(page, video_output)
    browser.close()
