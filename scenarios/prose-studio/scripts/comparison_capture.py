"""Screenshot and geometry helpers for comparison browser acceptance."""

import struct
from pathlib import Path


def open_disclosures(panel) -> None:
    """Open any native <details> disclosures inside the diagnostics panel."""
    for _ in range(20):
        closed = panel.locator("details:not([open])")
        if closed.count() == 0:
            return
        detail = closed.first
        summary = detail.locator(":scope > summary")
        if summary.count():
            summary.first.click()
        else:
            detail.evaluate("(element) => { element.open = true; }")
    raise AssertionError("diagnostics panel still has closed disclosures")


def document_box(locator) -> dict:
    """Return the element's box in document coordinates, not viewport coordinates."""
    box = locator.evaluate(
        """(element) => {
            const rect = element.getBoundingClientRect();
            return {
                x: rect.left + window.scrollX,
                y: rect.top + window.scrollY,
                width: rect.width,
                height: rect.height,
            };
        }"""
    )
    if not box or box["width"] <= 0 or box["height"] <= 0:
        raise AssertionError(f"invalid clip box: {box}")
    return box


def verify_png(path: Path, width: int, expected_height: int | None = None) -> None:
    """Confirm a written screenshot is a real, non-empty PNG of the expected size."""
    data = path.read_bytes()
    if len(data) < 24 or data[:8] != b"\x89PNG\r\n\x1a\n":
        raise AssertionError(f"{path} is not a PNG")
    png_width, png_height = struct.unpack(">II", data[16:24])
    if png_width != width or png_height <= 0:
        raise AssertionError(
            f"{path} has unexpected PNG dimensions {png_width}x{png_height}"
        )
    if expected_height is not None and abs(png_height - expected_height) > 1:
        raise AssertionError(
            f"{path} height {png_height} does not match clip height {expected_height}"
        )


def save_full_page(page, path: Path) -> dict:
    """Capture the whole page from the top so sticky headers do not cover content."""
    page.evaluate("window.scrollTo(0, 0)")
    page.evaluate("document.fonts.ready")
    dimensions = page.evaluate(
        """() => ({
            width: document.documentElement.clientWidth,
            height: document.documentElement.scrollHeight,
        })"""
    )
    page.screenshot(path=str(path), full_page=True)
    verify_png(path, dimensions["width"], dimensions["height"])
    return dimensions


def save_clipped_page(page, locator, path: Path) -> dict:
    """Capture a locator from a full-page screenshot at the top of the page.

    Do not use locator.screenshot: it scrolls the element into view, which lets
    a sticky header overlap the top of the captured region on narrow screens.
    """
    page.evaluate("window.scrollTo(0, 0)")
    page.evaluate("document.fonts.ready")
    box = document_box(locator)
    dimensions = page.evaluate(
        """() => ({
            width: document.documentElement.clientWidth,
            height: document.documentElement.scrollHeight,
        })"""
    )
    x = max(0.0, box["x"])
    y = max(0.0, box["y"])
    clip = {
        "x": x,
        "y": y,
        "width": min(box["width"], dimensions["width"] - x),
        "height": min(box["height"], dimensions["height"] - y),
    }
    page.screenshot(path=str(path), full_page=True, clip=clip)
    verify_png(path, round(clip["width"]), round(clip["height"]))
    return clip
