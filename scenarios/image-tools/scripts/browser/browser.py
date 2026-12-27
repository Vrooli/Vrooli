"""Drive the compiled app in the disposable server supplied by the Go test."""
import os
from pathlib import Path
import sys
import time
from urllib.parse import urlsplit
import requests
from playwright.sync_api import sync_playwright

URL = sys.argv[1]
assert urlsplit(URL).hostname == "127.0.0.1"
API = URL + "/api/v1"
CHROME = os.environ.get("CHROME", "/usr/bin/google-chrome")


def ready():
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        try:
            r = requests.get(API + "/access", timeout=2)
            if r.ok:
                assert r.json()["guest"] is False
                return
        except (requests.ConnectionError, requests.Timeout):
            pass
        time.sleep(.1)
    raise RuntimeError("The home UI did not proxy the access check")


def page_for(browser, phone=False, **kwargs):
    w, h = (390, 790) if phone else (1440, 906)
    context = browser.new_context(viewport={"width": w, "height": h},
        has_touch=phone, is_mobile=phone, locale="en-GB", **kwargs)
    page = context.new_page()
    page.set_default_timeout(8000)
    page.on("pageerror", lambda error: print("Browser error", error, flush=True))
    page.on("response", lambda response: response.status >= 400 and
        print(response.status, response.url.split("?")[0][:135], flush=True))
    return page
