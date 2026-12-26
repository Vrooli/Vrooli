"""Admin sign-in through the production LPBS React UI and Connect handlers."""

import json
import os
import shutil
import sys
import time
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

base = sys.argv[1]
assert urlsplit(base).hostname in {"127.0.0.1", "localhost"}
evidence = os.getenv("VROOLI_ADMIN_BROWSER_EVIDENCE")
email = "admin-release-rehearsal@example.invalid"
password = "Fixture-only-admin-password-42!"

with sync_playwright() as playwright:
    chrome = os.getenv("VROOLI_CHROME_EXECUTABLE") or shutil.which("google-chrome")
    browser = playwright.chromium.launch(headless=True, executable_path=chrome)
    context = browser.new_context()
    page = context.new_page()
    page.goto(base + "/admin/login")

    page.get_by_test_id("admin-login-email").fill(email)
    page.get_by_test_id("admin-login-password").fill("incorrect-fixture-password")
    page.get_by_test_id("admin-login-submit").click()
    expect(page.get_by_test_id("admin-login-error")).to_contain_text("don’t match")
    rejected_without_session = context.request.post(
        base + "/landing_page_business_suite.v1.AdminAuthService/Session", data={}
    )
    assert not rejected_without_session.ok, rejected_without_session.status

    page.get_by_test_id("admin-login-password").fill(password)
    started = time.monotonic()
    page.get_by_test_id("admin-login-submit").click()
    page.wait_for_url(base + "/admin")
    wait_ms = round((time.monotonic() - started) * 1000)
    expect(page.get_by_text("Manage your landing page and business", exact=True)).to_be_visible()
    session = context.request.post(
        base + "/landing_page_business_suite.v1.AdminAuthService/Session", data={}
    )
    assert session.ok, session.status
    session_data = session.json()
    assert session_data.get("authenticated") is True, session_data
    assert session_data.get("email") == email, session_data
    if evidence:
        path = Path(evidence)
        path.mkdir(parents=True, exist_ok=True)
        page.screenshot(path=str(path / "admin-sign-in-success.png"), full_page=True)
        (path / "admin-sign-in.json").write_text(
            json.dumps({"journey": "admin-sign-in", "wrong_password_rejected": True,
                        "authenticated": True, "session_email": email, "post_sign_in_wait_ms": wait_ms}, indent=2)
            + "\n",
            encoding="utf-8",
        )
    print(json.dumps({"journey": "admin-sign-in", "wrong_password_rejected": True,
                      "authenticated": True, "session_email": email, "post_sign_in_wait_ms": wait_ms}))
    browser.close()
