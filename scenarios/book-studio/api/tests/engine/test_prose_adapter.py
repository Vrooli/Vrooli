import copy
import hashlib
import json
from pathlib import Path
import sys
import unittest

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from source.prose_studio import ADAPTER_INPUT_SCHEMA, AdapterError, adapt, _load_json, manuscript_from_export
from build_interior import build


def source_fixture():
    metadata = {
        "subtitle": "Adapter fixture",
        "language": "en",
        "trim_width_in": 6.0,
        "trim_height_in": 9.0,
        "margin_in": 0.65,
        "content_origin": "synthetic local adapter test",
        "generated_with_ai": False,
    }
    brief = {
        "schema_version": "book-brief/v1",
        "title": "Adapter Fixture Book",
        "creative_direction": "Keep this fixture minimal.",
        "audience": "Adapter tests",
        "reader_promise": "Verify deterministic field mapping.",
        "structure": "Two ordered source parts.",
        "chapter_intent": ["Opening", "Closing"],
        "front_matter_intent": ["Scope note"],
        "back_matter_intent": ["Short index"],
        "production_metadata": copy.deepcopy(metadata),
    }
    front = [{"id": "prose-front", "candidate_id": "candidate-front", "kind": "front_matter", "title": "Scope note", "intent": "Set limits", "text": "Front matter committed text.", "position": 0}]
    chapters = [
        {"id": "prose-sec-a", "candidate_id": "candidate-a", "kind": "chapter", "title": "Opening", "intent": "Start", "text": "First committed paragraph.\nSecond line.", "position": 1},
        {"id": "prose-sec-b", "candidate_id": "candidate-b", "kind": "chapter", "title": "Closing", "intent": "Finish", "text": "Final committed paragraph.", "position": 2},
    ]
    back = [{"id": "prose-back", "candidate_id": "candidate-back", "kind": "back_matter", "title": "Short index", "intent": "Provide a lookup", "text": "Back matter committed text.", "position": 3}]
    ordered = front + chapters + back
    return {
        "schema_version": "manuscript-source/v1",
        "source_kind": "prose-studio",
        "title": brief["title"],
        "brief": brief,
        "front_matter": front,
        "chapters": chapters,
        "back_matter": back,
        "reading_order": copy.deepcopy(ordered),
        "plain_text": "\n\n".join(part["text"] for part in ordered),
        "front_matter_intent": ["Scope note"],
        "back_matter_intent": ["Short index"],
        "production_metadata": metadata,
    }


def adapter_fixture():
    return {"schema_version": ADAPTER_INPUT_SCHEMA, "external_assets": []}


class ProseAdapterTests(unittest.TestCase):
    def adapt_source(self, source=None, adapter_input=None, source_raw=b"source fixture", adapter_raw=b"adapter fixture"):
        return adapt(
            source if source is not None else source_fixture(),
            adapter_input if adapter_input is not None else adapter_fixture(),
            source_sha256=hashlib.sha256(source_raw).hexdigest(),
            adapter_input_sha256=hashlib.sha256(adapter_raw).hexdigest(),
        )

    def test_protojson_defaults_preserve_first_part_and_non_ai_metadata(self):
        source = source_fixture()
        for metadata in (source["production_metadata"], source["brief"]["production_metadata"]):
            metadata.pop("generated_with_ai")
        source["front_matter"][0].pop("position")
        source["reading_order"][0].pop("position")
        book = self.adapt_source(source)
        self.assertEqual(book["front_matter"][0]["source_position"], 0)
        self.assertFalse(book["provenance"]["generated_with_ai"])
        source["chapters"][0].pop("position")
        with self.assertRaisesRegex(AdapterError, "position must be 1"):
            self.adapt_source(source)

    def test_projects_a_complete_worked_table_without_losing_committed_text(self):
        table = "| Visible detail | Possible meaning |\n| --- | --- |\n| Curved edge | Start here |"
        for content, expected_kinds in (
            (table, ["paragraph", "table", "paragraph"]),
            (table.replace("Start here", ""), ["paragraph"]),
            ("```md\n\n" + table + "\n\n```", ["paragraph"]),
        ):
            with self.subTest(content=content):
                source = source_fixture()
                chapter = "Before the example.\n\n" + content + "\n\nTry it again."
                source["chapters"][0]["text"] = chapter
                source["reading_order"][1]["text"] = chapter
                source["plain_text"] = "\n\n".join(part["text"] for part in source["reading_order"])
                result = self.adapt_source(source)["chapters"][0]
                self.assertEqual(result["text"], chapter)
                self.assertEqual([section["type"] for section in result["sections"]], expected_kinds)
                if "table" in expected_kinds:
                    self.assertEqual(result["sections"][1]["headers"], ["Visible detail", "Possible meaning"])
                    self.assertEqual(result["sections"][1]["rows"], [["Curved edge", "Start here"]])

    def test_maps_ordered_text_metadata_and_source_identity_without_rendering(self):
        source = source_fixture()
        book = self.adapt_source(source)
        self.assertEqual(book["title"], source["title"])
        self.assertEqual(book["subtitle"], source["production_metadata"]["subtitle"])
        self.assertEqual(book["reader_promise"], source["brief"]["reader_promise"])
        self.assertEqual(book["trim"], {"width_in": 6.0, "height_in": 9.0, "margin_in": 0.65})
        self.assertEqual([chapter["title"] for chapter in book["chapters"]], ["Opening", "Closing"])
        self.assertEqual([chapter["source_id"] for chapter in book["chapters"]], ["prose-sec-a", "prose-sec-b"])
        self.assertEqual([chapter["source_position"] for chapter in book["chapters"]], [1, 2])
        self.assertEqual([chapter["sections"][0]["text"] for chapter in book["chapters"]], [part["text"] for part in source["chapters"]])
        self.assertEqual(book["figures"], [])
        self.assertEqual(book["print"], {"min_dpi": 300, "max_ink_coverage_pct": 35})
        self.assertEqual(book["front_matter"][0]["source_id"], "prose-front")
        self.assertEqual(book["back_matter"][0]["source_id"], "prose-back")
        self.assertEqual([part["source_id"] for part in book["source_lineage"]["reading_order"]], ["prose-front", "prose-sec-a", "prose-sec-b", "prose-back"])
        self.assertEqual(book["source_lineage"]["front_matter_intent"], ["Scope note"])
        self.assertEqual(book["source_lineage"]["back_matter_intent"], ["Short index"])
        html = build(book)
        self.assertIn('data-source-origin-id="prose-sec-a"', html)
        self.assertIn('data-source-origin-id="prose-sec-b"', html)
        self.assertIn('data-source-origin-candidate-id="candidate-front"', html)
        self.assertIn('data-source-id="front_matter-1"', html)
        self.assertIn('data-source-id="back_matter-1"', html)
        self.assertIn('data-source-id="chapter-1/section-1"', html)
        self.assertIn('data-source-id="chapter-2/section-1"', html)

    def test_pins_exact_source_and_adapter_input_hashes(self):
        source_raw = b'{"source":"exact bytes"}'
        adapter_raw = b'{"custody":"exact bytes"}'
        book = self.adapt_source(source_raw=source_raw, adapter_raw=adapter_raw)
        lineage = book["source_lineage"]
        self.assertEqual(lineage["source_sha256"], hashlib.sha256(source_raw).hexdigest())
        self.assertEqual(lineage["adapter_input_sha256"], hashlib.sha256(adapter_raw).hexdigest())

    def test_preserves_optional_evidence_boundary_exactly_and_accepts_legacy_v1(self):
        source = source_fixture()
        self.assertNotIn("evidence_boundary", self.adapt_source(source)["source_lineage"])
        boundary = {
            "approved_facts": ["The observatory closed in 1998.", "The roof is made of slate."],
            "unknown_details": ["time", "source_identity"],
        }
        source["brief"]["evidence_boundary"] = copy.deepcopy(boundary)
        book = self.adapt_source(source)
        self.assertEqual(book["source_lineage"]["evidence_boundary"], boundary)
        self.assertEqual(book["source_lineage"]["adapter_version"], 2)
        self.assertIn('data-source-id="chapter-1/section-1"', build(book))

    def test_rejects_malformed_evidence_boundary_without_normalizing_it(self):
        for invalid, message in (
            ({"approved_facts": ["   "]}, "must be non-empty"),
            ({"approved_facts": [" fact."]}, "surrounding whitespace"),
            ({"unknown_details": ["time", "time"]}, "duplicate value"),
            ({"unknown_details": ["weather"]}, "must be one of time"),
            ({"other": []}, "unsupported fields"),
        ):
            source = source_fixture()
            source["brief"]["evidence_boundary"] = invalid
            with self.subTest(invalid=invalid), self.assertRaisesRegex(AdapterError, message):
                self.adapt_source(source)

    def test_canonical_authored_front_matter_precedes_contents(self):
        book = self.adapt_source()
        html = build(book)
        self.assertLess(html.index("Front matter committed text."), html.index(">INSIDE<"))
        self.assertLess(html.index("Final committed paragraph."), html.index("Back matter committed text."))
        self.assertIn('class="page front_matter"', html)

    def test_requires_complete_ordered_committed_chapters_and_plain_text_identity(self):
        source = source_fixture()
        source["chapters"].pop()
        with self.assertRaisesRegex(AdapterError, "exactly one committed"):
            self.adapt_source(source)
        source = source_fixture()
        source["chapters"][1]["position"] = 3
        with self.assertRaisesRegex(AdapterError, "preserve reading order"):
            self.adapt_source(source)
        source = source_fixture()
        source["chapters"][0]["text"] = "  \n"
        with self.assertRaisesRegex(AdapterError, r"chapters\[0\]\.text must be non-empty"):
            self.adapt_source(source)
        source = source_fixture()
        source["plain_text"] += " uncommitted"
        with self.assertRaisesRegex(AdapterError, "plain_text must exactly equal"):
            self.adapt_source(source)

    def test_rejects_unsupported_or_uncommitted_source_shapes(self):
        source = source_fixture()
        source["chapters"][0]["kind"] = "outline"
        with self.assertRaisesRegex(AdapterError, "must be 'chapter'"):
            self.adapt_source(source)
        source = source_fixture()
        source["chapters"][0]["candidate_committed"] = False
        with self.assertRaisesRegex(AdapterError, "unsupported fields"):
            self.adapt_source(source)
        source = source_fixture()
        source["chapters"][0]["id"] = "../../outside"
        with self.assertRaisesRegex(AdapterError, "safe source identifier"):
            self.adapt_source(source)
        source = source_fixture()
        source["brief"].pop("reader_promise")
        with self.assertRaisesRegex(AdapterError, "reader_promise"):
            self.adapt_source(source)

    def test_requires_explicit_generation_provenance_for_ai_text(self):
        source = source_fixture()
        source["production_metadata"]["generated_with_ai"] = True
        source["brief"]["production_metadata"] = copy.deepcopy(source["production_metadata"])
        with self.assertRaisesRegex(AdapterError, "at least one complete generation run"):
            self.adapt_source(source)
        run = {"date": "2026-11-24", "model": "local-fixture", "prompt_sha256": "a" * 64, "output_sha256": "b" * 64}
        source["production_metadata"]["generation_runs"] = [run]
        book = self.adapt_source(source)
        self.assertEqual(book["provenance"]["generation_runs"], [run])

    def test_external_asset_references_require_exact_rights_provenance_and_no_paths(self):
        source = source_fixture()
        source["production_metadata"]["external_asset_refs"] = ["approved-asset"]
        source["brief"]["production_metadata"] = copy.deepcopy(source["production_metadata"])
        with self.assertRaisesRegex(AdapterError, "missing provenance"):
            self.adapt_source(source)
        custody = {"schema_version": ADAPTER_INPUT_SCHEMA, "external_assets": [{"id": "approved-asset", "origin": "owner-retained local asset", "license_or_permission": "explicit owner permission", "use": "interior illustration", "sha256": "c" * 64}]}
        book = self.adapt_source(source, custody)
        self.assertEqual(book["provenance"]["external_assets"][0]["id"], "approved-asset")
        source["production_metadata"]["external_asset_refs"] = ["/tmp/image.png"]
        source["brief"]["production_metadata"] = copy.deepcopy(source["production_metadata"])
        with self.assertRaisesRegex(AdapterError, "paths and URIs"):
            self.adapt_source(source, custody)

    def test_duplicate_json_fields_fail_closed(self):
        with self.assertRaisesRegex(AdapterError, "duplicate JSON field"):
            _load_json(b'{"schema_version":"a","schema_version":"b"}', "source")


class ExportEnvelopeTests(unittest.TestCase):
    def test_accepts_exact_rpc_wrapper_and_legacy_bare_source(self):
        source = source_fixture()
        self.assertEqual(manuscript_from_export({"source": source}), source)
        self.assertEqual(manuscript_from_export(source), source)
        with self.assertRaises(AdapterError):
            manuscript_from_export({"source": source, "unrecognized": True})


if __name__ == "__main__":
    unittest.main()
