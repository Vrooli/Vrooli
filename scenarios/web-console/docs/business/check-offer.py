"""Verify the Aquila offer in LPBS and its Web Console projection. Never writes to the catalog."""
import json
import subprocess
import sys
from urllib.request import Request, urlopen
from urllib.parse import parse_qs, urlparse

# Acceptance criteria only. Customer-facing surfaces must always read LPBS.
PRICE_CENTS = 1000
ALLOWANCE_CENTS = 700

def compare(pricing):
    bundle = pricing["bundle"]
    units, remainder = divmod(int(bundle["creditsPerUsd"]) * ALLOWANCE_CENTS, 100)
    if remainder or units <= 0:
        raise ValueError("Invalid LPBS credit conversion")
    matches = []
    for plan in pricing.get("monthly", []):
        coverage = plan.get("metadata", {}).get("app_entitlements", {}).get("objectValue", {}).get("fields", {})
        if (plan.get("displayEnabled") and plan.get("kind") == "PLAN_KIND_SUBSCRIPTION"
                and not plan.get("isVariableAmount") and set(coverage) == {"web-console"}
                and "objectValue" in coverage["web-console"]):
            matches.append(plan)
    issues = []
    if len(matches) != 1:
        issues.append(f"Expected one monthly Web Console offer, found {len(matches)}")
    else:
        plan = matches[0]
        if plan["currency"].upper() != "USD" or int(plan.get("amountCents", 0)) != PRICE_CENTS:
            issues.append("Price differs from proposal")
        if int(plan.get("monthlyIncludedCredits", 0)) != units:
            issues.append("Monthly credit amount differs from proposal")
    if not bundle.get("metadata", {}).get("subscription_credits", {}).get("boolValue"):
        issues.append("Subscription credits are disabled or unconfirmed")
    return dict(environment=bundle["environment"], expected_monthly_usd=PRICE_CENTS / 100,
                expected_internal_units=units, expected_display_credits=units * bundle["displayCreditsMultiplier"],
                catalog_price=[p["stripePriceId"] for p in matches], catalog_issues=issues, grant_delivery="requires separate invoice and wallet evidence")

if __name__ == "__main__":
    port = int(subprocess.check_output(["vrooli", "scenario", "port", "landing-page-business-suite", "API_PORT"]))
    request = Request(f"http://127.0.0.1:{port}/landing_page_business_suite.v1.PricingService/GetPricing",
                      data=b'{"bundleKey":"business_suite"}', headers={"Content-Type": "application/json"})
    with urlopen(request, timeout=6) as response:
        report = compare(json.load(response)["pricing"])
    if "--served" in sys.argv:
        wc = int(subprocess.check_output(["vrooli", "scenario", "port", "web-console", "UI_PORT"]))
        with urlopen(f"http://127.0.0.1:{wc}/api/v1/auth/subscription/plans", timeout=10) as response:
            options = json.load(response)
        if not options or options[0].get("scope") != "app":
            report["catalog_issues"].append("Web Console does not lead with its own offer")
        else:
            first = options[0]
            if (first.get("cents") != PRICE_CENTS or first.get("currency") != "USD"
                    or first.get("period") != "month"
                    or first.get("monthlyCredits") != report["expected_display_credits"]):
                report["catalog_issues"].append("Web Console price or credits differ")
            price = parse_qs(urlparse(first.get("reviewPath", "")).query).get("price_id")
            if price != report.get("catalog_price"):
                report["catalog_issues"].append("Checkout does not reference the exact LPBS price")
            if report["environment"] == "test":
                ui = int(subprocess.check_output(["vrooli", "scenario", "port", "landing-page-business-suite", "UI_PORT"]))
                if not first.get("testMode") or first.get("reviewOrigin") != f"http://localhost:{ui}":
                    report["catalog_issues"].append("Test checkout is not bound to the local storefront")
                # Exercise the browser-facing proxy, without any catalog override.
                for host, expected in (
                    ("web-console.example.test", "https://landing-page-business-suite.example.test"),
                    (f"192.168.1.4:{wc}", f"http://192.168.1.4:{ui}"),
                ):
                    probe = Request(f"http://127.0.0.1:{wc}/api/v1/auth/subscription/plans", headers={"Host": host})
                    with urlopen(probe, timeout=10) as response:
                        routed = json.load(response)
                    if not routed or routed[0] != dict(first, reviewOrigin=expected):
                        report["catalog_issues"].append(f"Offer or review origin differs for {host}")
    print(json.dumps(report, indent=2))
    sys.exit(1 if report["catalog_issues"] else 0)
