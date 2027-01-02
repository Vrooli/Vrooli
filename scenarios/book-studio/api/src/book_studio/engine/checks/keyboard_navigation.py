"""Replay EPUB page controls through keyboard events in a reader page."""
from __future__ import annotations

import hashlib
from pathlib import Path
import shutil

from . import rule


def inspect_epub_keyboard(epub_path: Path, reader_url: str, page_count: int) -> dict:
    """Verify keyboard page changes and live announcements for a reader-loaded EPUB.

    The reader page contract is intentionally small: ``window.ready`` resolves
    once the EPUB is loaded, and ``#reader[data-epub-sha256]`` identifies the
    exact artifact under test. Previous/Next controls use their accessible names
    from the rule table and ``#position`` announces the current page.
    """
    thresholds = rule("epub.keyboard_navigation")["thresholds"]
    epub_path = Path(epub_path)
    if not epub_path.is_file():
        raise ValueError(f"EPUB does not exist: {epub_path}")
    if not isinstance(page_count, int) or isinstance(page_count, bool) or page_count <= thresholds["forward_page_transitions"]:
        raise ValueError("page_count must exceed the configured forward transition count")
    chrome = shutil.which("google-chrome") or shutil.which("chromium") or shutil.which("chromium-browser")
    if chrome is None:
        raise ValueError("Chrome or Chromium is required for EPUB keyboard verification")
    try:
        from playwright.sync_api import sync_playwright
    except ImportError as error:
        raise ValueError("Playwright is required for EPUB keyboard verification") from error

    digest = hashlib.sha256(epub_path.read_bytes()).hexdigest()
    width, height = thresholds["viewport_px"]
    previous_name = thresholds["previous_button_name"]
    next_name = thresholds["next_button_name"]
    transitions = thresholds["forward_page_transitions"]
    reverse = thresholds["reverse_page_transitions"]
    timeout_ms = thresholds["transition_timeout_ms"]
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=chrome, headless=True)
        try:
            page = browser.new_page(viewport={"width": width, "height": height})
            page.goto(reader_url, wait_until="load")
            page.wait_for_function("() => window.ready && typeof window.ready.then === 'function'")
            page.evaluate("() => window.ready")
            actual_digest = page.locator("#reader").get_attribute("data-epub-sha256")
            if actual_digest != digest:
                raise ValueError(f"reader artifact hash mismatch: expected {digest}, found {actual_digest!r}")
            previous = page.get_by_role("button", name=previous_name, exact=True)
            next_page = page.get_by_role("button", name=next_name, exact=True)
            live = page.locator("#position")
            if not previous.is_disabled() or live.inner_text().strip() != f"Page 1 of {page_count}":
                raise ValueError("reader did not initialize at page 1 with Previous disabled")
            page.keyboard.press("Tab")
            if not next_page.evaluate("element => element === document.activeElement"):
                raise ValueError("Next page control is not keyboard reachable after Previous")
            forward_pages = []
            for expected_page in range(2, transitions + 2):
                page.keyboard.press("Enter")
                expected_text = f"Page {expected_page} of {page_count}"
                try:
                    page.wait_for_function("expected => document.querySelector('#position')?.textContent.trim() === expected", arg=expected_text, timeout=timeout_ms)
                except Exception as error:
                    raise ValueError(f"keyboard Enter did not announce {expected_text}; found {live.inner_text().strip()!r}") from error
                forward_pages.append(expected_page)
            page.keyboard.press("Shift+Tab")
            if not previous.evaluate("element => element === document.activeElement"):
                raise ValueError("Previous page control is not keyboard reachable in reverse tab order")
            reverse_pages = []
            for _ in range(reverse):
                page.keyboard.press("Enter")
                expected_page = transitions - len(reverse_pages)
                expected_text = f"Page {expected_page} of {page_count}"
                try:
                    page.wait_for_function("expected => document.querySelector('#position')?.textContent.trim() === expected", arg=expected_text, timeout=timeout_ms)
                except Exception as error:
                    raise ValueError(f"keyboard Enter did not announce {expected_text}; found {live.inner_text().strip()!r}") from error
                reverse_pages.append(expected_page)
            return {"epub_sha256": digest, "viewport_px": [width, height], "forward_pages": forward_pages, "reverse_pages": reverse_pages, "live_region_verified": True, "browser": browser.version}
        finally:
            browser.close()
