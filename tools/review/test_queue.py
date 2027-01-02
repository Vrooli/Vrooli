"""The review desk page renders the portfolio payload as one self-contained, per-kind document."""
from __future__ import annotations

from pathlib import Path
import sys
import tempfile
import unittest

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import review_queue  # noqa: E402


def item(**changes):
    base = {
        "owner": "/owner", "deliverable_id": "copy-one", "version": "v1", "title": "A draft",
        "kind": "copy", "line": "O15", "summary": "First-touch message.", "review_prompt": None, "source": None,
        "artifact_path": None, "preview_path": None, "parts": [],
        "number": {"n": 6, "basis": "check", "confident": False},
        "aspects": {}, "can_close": False, "at": "2026-12-18",
        "open": [{"finding": "mechanical check failed", "severity": "high", "owner": "prose-studio",
                  "action": "fix the output so the check passes", "aspect": "mechanics"}],
    }
    base.update(changes)
    return base


def payload(*items):
    return {"scope": "portfolio /tmp", "generated_at": "2026-12-18T00:00:00Z", "count": len(items),
            "items": list(items) or [item()]}


class QueuePageTests(unittest.TestCase):
    def test_it_renders_the_items_and_the_number(self):
        html = review_queue.render(payload())
        self.assertIn("Review desk", html)
        self.assertIn("A draft", html)
        self.assertIn("6/10", html)
        self.assertIn("check", html)
        self.assertIn("provisional", html)
        self.assertIn("mechanical check failed", html)
        self.assertIn('data-severity="high"', html)

    def test_it_groups_by_kind_and_offers_filters(self):
        html = review_queue.render(payload(item(kind="copy"), item(deliverable_id="cover-1", kind="cover")))
        self.assertIn('data-kind="copy"', html)
        self.assertIn('data-kind="cover"', html)
        self.assertIn('id=kindf', html)      # kind filter
        self.assertIn('id=q', html)           # search
        self.assertIn('id=sort', html)        # sort
        self.assertIn('id=onlyopen', html)

    def test_it_is_self_contained(self):
        html = review_queue.render(payload())
        self.assertNotIn("http://", html)
        self.assertNotIn("https://", html)
        self.assertNotIn("<link ", html)

    def test_images_embed_as_data_uris(self):
        with tempfile.TemporaryDirectory() as tmp:
            png = Path(tmp) / "cover.png"
            png.write_bytes(b"\x89PNG\r\n\x1a\nfake")
            html = review_queue.render(payload(item(kind="cover", artifact_path=str(png), title="Cover")))
        self.assertIn("data:image/png;base64,", html)

    def test_prose_shows_an_excerpt(self):
        with tempfile.TemporaryDirectory() as tmp:
            draft = Path(tmp) / "draft.md"
            draft.write_text("Hi Sam — the billing export note stuck with me.", encoding="utf-8")
            html = review_queue.render(payload(item(kind="copy", artifact_path=str(draft))))
        self.assertIn("billing export note stuck", html)

    def test_it_escapes_item_text(self):
        html = review_queue.render(payload(item(title="<img src=x onerror=alert(1)>", artifact_path=None)))
        self.assertNotIn("<img src=x", html)
        self.assertIn("&lt;img", html)


if __name__ == "__main__":
    unittest.main()
