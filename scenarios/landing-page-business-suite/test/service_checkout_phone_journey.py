"""Phone viewport journey through the real React page and test-mode LPBS route."""
import json
import hashlib
import os
import re
import sys
from playwright.sync_api import expect, sync_playwright
from urllib.parse import parse_qs, urljoin, urlsplit

from journey_video import hold, save, video_options

url, result_path, screenshot_path = sys.argv[1:4]
storefront = sys.argv[4] if len(sys.argv) > 4 else ""
agent = parse_qs(urlsplit(url).query).get("door") == ["browsing_agent"]
video_output = None if agent else os.getenv("LPBS_PS2_PHONE_VIDEO")
viewport = {"width": 390, "height": 844}
responses = []
browser_errors = []
failed_requests = []
storefront_digest = None


def loopback_only(route):
    if urlsplit(route.request.url).hostname in ("127.0.0.1", "::1", "localhost"):
        route.continue_()
    else:
        route.abort()


with sync_playwright() as playwright, video_options(video_output, viewport) as video:
    browser = playwright.chromium.launch(executable_path="/usr/bin/google-chrome", headless=True, args=[
        "--no-sandbox", "--disable-background-networking", "--disable-component-update",
    ])
    context = browser.new_context(
        viewport=viewport, device_scale_factor=3, is_mobile=True, has_touch=True, service_workers="block", **video,
    )
    context.route("**/*", loopback_only)
    page = context.new_page()
    page.on("console", lambda message: browser_errors.append(f"console {message.type}: {message.text}") if message.type == "error" else None)
    page.on("pageerror", lambda error: browser_errors.append(f"page error: {error}"))
    page.on("requestfailed", lambda request: failed_requests.append(f"{request.method} {request.url}: {request.failure}"))
    page.on("response", lambda response: responses.append({
        "method": response.request.method, "url": response.url, "status": response.status,
        "sha256": response.headers.get("x-content-sha256", ""),
    }))
    if storefront:
        candidate = urlsplit(storefront)
        assert candidate.scheme == "http" and candidate.hostname in ("127.0.0.1", "::1", "localhost"), "storefront must be local"
        assert not candidate.username and not candidate.password
        storefront_response = page.goto(storefront, wait_until="domcontentloaded")
        assert storefront_response and storefront_response.ok
        storefront_digest = hashlib.sha256(storefront_response.body()).hexdigest()
        hold(page, video_output, page.get_by_role("heading", level=1))
        handoff = page.locator('a[href$="/maintained/market-scan/"]')
        expect(handoff).to_be_visible()
        hold(page, video_output, handoff)
        handoff_path = urljoin(storefront, handoff.get_attribute("href"))
        assert urlsplit(handoff_path).netloc == candidate.netloc, "storefront handoff must stay local"
        page.route(handoff_path, lambda route: route.fulfill(status=302, headers={"location": url}, body=""))
        handoff.click()
        page.wait_for_url(url)
    else:
        page.goto(url, wait_until="domcontentloaded")
    if not agent:
        try:
            expect(page.get_by_role("heading", name="Company Market Scan")).to_be_visible()
        except AssertionError:
            print("Browser diagnostics:", json.dumps({"errors": browser_errors, "failed_requests": failed_requests, "body": page.locator("body").inner_text()[:2000]}))
            raise
        expect(page.get_by_text("$49.00 USD", exact=True)).to_be_visible()
        expect(page.get_by_text("Target delivery: 60 minutes")).to_be_visible()
        expect(page.get_by_text("Legal review is open and operator approval is pending", exact=False)).to_be_visible()
        expect(page.get_by_role("link", name="JSON metadata")).to_have_attribute("href", "/services/company-market-scan.json")
        hold(page, video_output, page.get_by_role("heading", name="Company Market Scan"))
        page.get_by_role("link", name="Continue without an account").click()
    expect(page.get_by_role("heading", name="Review and continue")).to_be_visible()
    expect(page.get_by_text("Test mode · no live payment")).to_be_visible()
    try:
        expect(page.get_by_role("region", name="Offer summary").get_by_text("$49.00", exact=True)).to_be_visible()
    except AssertionError:
        print("Checkout diagnostics:", json.dumps({"errors": browser_errors, "responses": responses[-4:], "body": page.locator("body").inner_text()[:1000]}))
        raise
    expect(page.get_by_role("region", name="Selected test checkout channel")).to_contain_text("Browsing agent" if agent else "Person in browser")
    page.get_by_role("textbox", name="Market or vendor category").fill("Apple FY2026 public filings")
    page.get_by_role("checkbox", name=re.compile("No funds move")).check()
    hold(page, video_output, page.get_by_role("button", name="Create $49.00 test authorization"))
    page.get_by_role("button", name="Create $49.00 test authorization").click()
    expect(page.get_by_role("button", name="Verify delivery and capture test authorization")).to_be_visible(timeout=15000)

    order_text = page.locator(".site-service-checkout-success p").first.inner_text()
    order_match = re.search(r"Order ([0-9a-f-]+) for job ([0-9a-f-]+)", order_text)
    assert order_match, order_text
    order_id, job_id = order_match.groups()
    hold(page, video_output, page.get_by_role("button", name="Verify delivery and capture test authorization"))

    page.get_by_role("button", name="Verify delivery and capture test authorization").click()
    expect(page.get_by_role("button", name="Reconcile accepted Money Ledger receipt")).to_be_visible(timeout=15000)
    hold(page, video_output, page.get_by_role("button", name="Reconcile accepted Money Ledger receipt"))
    page.get_by_role("button", name="Reconcile accepted Money Ledger receipt").click()
    expect(page.get_by_role("heading", name="Test order complete")).to_be_visible(timeout=15000)
    receipt_text = page.locator(".site-service-checkout-receipt").filter(has_text="Accepted test receipt").inner_text()
    receipt_match = re.search(r"Accepted test receipt\s+(\S+)\s+· posting\s+(\S+)", receipt_text)
    assert receipt_match, receipt_text
    receipt_id, posting_id = receipt_match.groups()

    result_link = page.get_by_role("link", name="Download your order result")
    hold(page, video_output, result_link)
    with page.expect_download() as download_info:
        result_link.click()
    download = download_info.value
    hold(page, video_output, result_link, 1800)
    delivery_path = result_path + ".md"
    download.save_as(delivery_path)
    with open(delivery_path, "rb") as delivery_file:
        delivery = delivery_file.read()
    assert f"# Test result for order {order_id} / job {job_id}".encode() in delivery
    assert b"Deterministic test fixture from the prepared public sample; this is not custom research." in delivery
    assert b"Public-company scan sample: Apple Inc." in delivery
    assert b"https://www.sec.gov/Archives/edgar/data/320193/000032019326000026/aapl-20260926.htm" in delivery
    delivery_sha256 = hashlib.sha256(delivery).hexdigest()
    assert download.url.endswith(f"/service-orders/{order_id}/result"), download.url
    # Chromium handles attachments outside the page's response event stream.
    # Re-read the same result to verify the acceptance header and replay bytes.
    replay_delivery = page.request.get(download.url)
    assert replay_delivery.status == 200 and replay_delivery.body() == delivery
    delivery_response = {"method": "GET", "url": download.url, "status": replay_delivery.status,
                         "sha256": replay_delivery.headers.get("x-content-sha256", "")}
    assert delivery_response["sha256"] == delivery_sha256, delivery_response
    responses.append(delivery_response)

    dimensions = page.evaluate("({width: innerWidth, document: document.documentElement.scrollWidth})")
    assert dimensions["width"] == 390 and dimensions["document"] <= dimensions["width"], dimensions
    relevant = [item for item in responses if "/api/v1/service-orders" in item["url"]]
    assert any(item["method"] == "GET" and item["url"].endswith("/offer?offer_id=company-market-scan&offer_version=1") and item["status"] == 200 for item in relevant), relevant
    assert any(item["method"] == "POST" and item["url"].endswith("/service-orders") and item["status"] == 200 for item in relevant), relevant
    assert any(item["url"].endswith(f"/service-orders/{order_id}/verify-capture") and item["status"] == 200 for item in relevant), relevant
    assert any(item["url"].endswith(f"/service-orders/{order_id}/reconcile") and item["status"] == 200 for item in relevant), relevant
    if not agent:
        # A second browser visit leaves without touching the CTA.
        bounce = browser.new_page(viewport=viewport, is_mobile=True, has_touch=True, service_workers="block")
        bounce.route("**/*", loopback_only)
        with bounce.expect_response(lambda response: response.url.endswith("/MetricsService/TrackEvent") or response.url.endswith(".MetricsService/TrackEvent")) as bounce_event:
            bounce.goto(url, referer="http://localhost/preview-referral", wait_until="domcontentloaded")
            expect(bounce.get_by_role("heading", name="Company Market Scan")).to_be_visible()
        assert bounce_event.value.ok, bounce_event.value.status
        bounce.close()
    page.evaluate("window.scrollTo(0, 0)")
    page.wait_for_timeout(100)
    page.screenshot(path=screenshot_path, full_page=True)
    with open(result_path, "w", encoding="utf-8") as result_file:
        json.dump({
            "viewport": dimensions, "offer_id": "company-market-scan", "offer_version": 1,
            "amount_minor": 4900, "currency": "USD", "door": "browsing_agent" if agent else "browser",
            "entry_storefront": storefront or None,
            "entry_storefront_sha256": storefront_digest,
            "order_id": order_id, "job_id": job_id, "ledger_receipt_id": receipt_id,
            "ledger_posting_id": posting_id, "requests": relevant,
            "delivered_result": {"format": "markdown", "fixture": True, "path": delivery_path, "sha256": delivery_sha256, "sha256_header": delivery_response["sha256"], "http_status": delivery_response["status"], "order_id": order_id, "job_id": job_id},
        }, result_file)
    save(page, video_output)
    browser.close()
