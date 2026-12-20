#!/usr/bin/env python3
"""Tests for the durable deliverable renderer."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

import render_deliverable as rd

SVG = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>'


class RenderTests(unittest.TestCase):
    def test_paragraphs_split_on_blank_lines(self):
        self.assertEqual(rd.paragraphs("One.\n\nTwo.\n\n\nThree."), ["One.", "Two.", "Three."])

    def test_html_escapes_prose_and_embeds_svg(self):
        with tempfile.TemporaryDirectory() as tmp:
            svg = Path(tmp) / "chart.svg"
            svg.write_text(SVG)
            html = rd.render_html("T & Co", "", "a <b> c", [(svg, "the chart")])
            self.assertIn("<title>T &amp; Co</title>", html)
            self.assertIn("<p>a &lt;b&gt; c</p>", html)
            self.assertIn("<rect", html)  # svg inlined
            self.assertIn("the chart", html)

    def test_markdown_references_copied_assets(self):
        md = rd.render_markdown("T", "by me", "Body.", [("chart.png", "a chart")])
        self.assertIn("# T", md)
        self.assertIn("*by me*", md)
        self.assertIn("![a chart](assets/chart.png)", md)

    def test_resolve_owner_prefers_explicit_then_runtime_home(self):
        import argparse
        ns = argparse.Namespace(owner="/tmp/o", runtime_home=None)
        self.assertEqual(rd.resolve_owner(ns), Path("/tmp/o"))
        ns = argparse.Namespace(owner=None, runtime_home="/home/x/.vrooli")
        self.assertEqual(rd.resolve_owner(ns), Path("/home/x/.vrooli/data/vrooli/prose-studio"))
        with self.assertRaises(rd.DeliverableError):
            rd.resolve_owner(argparse.Namespace(owner=None, runtime_home=None))

    def test_render_writes_a_durable_deliverable(self):
        with tempfile.TemporaryDirectory() as tmp:
            text = Path(tmp) / "body.md"
            text.write_text("In this town, nobody smiles.\n\nExcept me.")
            svg = Path(tmp) / "chart.svg"
            svg.write_text(SVG)
            import argparse
            args = argparse.Namespace(
                document_id=None, text_file=str(text), title="A Title", byline="Prose Studio",
                asset=[f"{svg}::the rule"], owner=tmp, runtime_home=None, pdf=False)
            manifest = rd.render(args)
            out = Path(tmp) / "deliverables" / "body"
            self.assertTrue((out / "index.html").exists())
            self.assertTrue((out / "index.md").exists())
            self.assertEqual(manifest["document_id"], "body")
            self.assertIn("<rect", (out / "index.html").read_text())
            self.assertEqual(json.loads((out / "deliverable.json").read_text())["title"], "A Title")

    def test_unsupported_asset_type_is_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            bad = Path(tmp) / "notes.txt"
            bad.write_text("x")
            with self.assertRaises(rd.DeliverableError):
                rd.read_asset(bad)


if __name__ == "__main__":
    unittest.main()
