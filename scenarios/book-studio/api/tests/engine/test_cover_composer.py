from hashlib import sha256
from copy import deepcopy
from decimal import Decimal
import json
from pathlib import Path
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
from cover_composer import cover_dimensions, cover_families, compose_panel_html, family_manifest, has_verified_receipt, local_refs, validate_family_manifest
from cover_variants import transform_cover_configuration


class CoverComposerTests(unittest.TestCase):
    def test_catalog_recipes_generate_all_archived_variants_field_for_field(self):
        families = cover_families()
        self.assertEqual(len(list((ROOT / "data/cover-families").glob("*.json"))), 12)
        manifest_path = Path(__file__).resolve().parents[1] / "fixtures/cover-variant-hashes.json"
        manifest = json.loads(manifest_path.read_text())
        self.assertEqual(manifest["canonicalization"], "UTF-8 JSON, sorted keys, compact separators; SHA-256")
        self.assertEqual(manifest["file_hash_order"], "raw_sha256:canonical_json_sha256")
        variants = {"low_ink": "low-ink", "monochrome": "monochrome", "plain": "plain"}
        generated = 0
        source_files = set()
        for family_id, record in manifest["base_metadata"].items():
            family = families[family_id]
            base_file = f"{family_id}.json"
            source_files.add(base_file)
            self.assertEqual(record["source_family"], family["source_family"])
            production_art = (ROOT / family["art_asset"]).resolve()
            self.assertEqual(sha256(production_art.read_bytes()).hexdigest(), record["art_sha256"])
            type_pairing = family["type_pairing"]
            base = {
                "schema_version": 1,
                "id": family_id,
                "revision": 5,
                "style": deepcopy(record["style"]),
                "cover": {
                    "family": family_id,
                    "composition": family["composition"],
                    "palette": deepcopy(family["palette"]),
                    "type_pairing": {"display": type_pairing["display"], "body": type_pairing.get("text", type_pairing.get("body"))},
                    "grid": deepcopy(family["grid"]),
                    "art_asset": "../" + family["source_family"].removesuffix("family.json") + "art.svg",
                    "variants": {"decorated": True, "plain": False, "monochrome": False, "low_ink": False},
                },
            }
            _, base_hash = manifest["files"][base_file].split(":")
            self.assertEqual(self._canonical_sha256(base), base_hash, base_file)
            for name, suffix in variants.items():
                with self.subTest(family=base["id"], variant=name):
                    source_file = f"{base['id']}-{suffix}.json"
                    source_files.add(source_file)
                    _, expected_hash = manifest["files"][source_file].split(":")
                    self.assertEqual(self._canonical_sha256(transform_cover_configuration(base, name)), expected_hash)
                    generated += 1

        self.assertEqual(len(source_files), 48)
        self.assertEqual(len(manifest["files"]), 48)
        self.assertEqual(generated, 36)

    @staticmethod
    def _canonical_sha256(value):
        canonical = json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode("utf-8")
        return sha256(canonical).hexdigest()

    def test_catalog_expands_twelve_art_backed_families_across_both_formats(self):
        families = cover_families()
        self.assertEqual(len(families), 12)
        self.assertEqual({row["book_id"] for row in families.values()}, {"BK1", "BK2", "BK3", "BK4"})
        self.assertTrue(all((ROOT / row["art_asset"]).is_file() for row in families.values()))
        books = {key: {"title": key, "subtitle": "A guide", "back_copy": {"lead": "Purpose.", "bullets": ["Action"]}} for key in ("BK1", "BK2", "BK3", "BK4")}
        interiors = {key: f"/proof/{key}.pdf" for key in books}
        formats = {"trade-6x9": {"trim_width_in": 6, "trim_height_in": 9, "paper": "cream", "interiors": interiors},
                   "picture-square-8_25": {"trim_width_in": 8.25, "trim_height_in": 8.25, "paper": "premium_color", "interiors": interiors}}
        jobs = validate_family_manifest(family_manifest({"books": books, "formats": formats}))
        self.assertEqual(len(jobs), 24)
        self.assertEqual({job["format_id"] for job in jobs}, set(formats))

    def test_family_recipe_composes_escaped_copy_and_art_separately(self):
        front, back, art = compose_panel_html({"title": "A <good> title", "subtitle": "A useful book", "cover_design": next(iter(cover_families().values())),
                                               "back_copy": {"lead": "A clear purpose.", "bullets": ["One action"]}})
        self.assertIn("A &lt;good&gt; title", front)
        self.assertIn("data:image/svg+xml;base64,", front)
        self.assertIn("A clear purpose.", back)
        self.assertTrue(art.is_relative_to(ROOT))

    def test_geometry_covers_trade_square_and_rejects_invalid_inputs(self):
        trade = cover_dimensions(43, 6, 9, "cream")
        self.assertEqual(trade["spine_width_in"], Decimal("0.108"))
        self.assertEqual(trade["wrap_width_in"], Decimal("12.358"))
        self.assertEqual(trade["wrap_height_in"], Decimal("9.25"))
        self.assertFalse(trade["spine_text_allowed"])
        square = cover_dimensions(32, 8.25, 8.25, "premium_color")
        self.assertEqual(square["spine_width_in"], Decimal("0.075"))
        self.assertEqual(square["wrap_width_in"], Decimal("16.825"))
        self.assertEqual(square["wrap_height_in"], Decimal("8.5"))
        self.assertTrue(cover_dimensions(80, 6, 9, "white")["spine_text_allowed"])
        for args in ((23, 6, 9, "white"), (43, 6, 9, "unknown"), (43, 6, 9, "cream", 0.1)):
            with self.assertRaises(ValueError): cover_dimensions(*args)

    def test_local_assets_cannot_escape_the_retained_source(self):
        with tempfile.TemporaryDirectory() as temp:
            base = Path(temp); (base / "art.svg").write_text("<svg/>")
            self.assertEqual(local_refs('<img src="art.svg"><a href="https://example.com">external</a>', base), [base / "art.svg"])
            with self.assertRaises(ValueError): local_refs('<img src="../outside.svg">', base)

    def test_resume_requires_matching_spec_and_output_hashes(self):
        with tempfile.TemporaryDirectory() as temp:
            output = Path(temp) / "cover.pdf"; output.write_bytes(b"verified-pdf-bytes")
            spec_hash = "spec-hash"
            record = {"pdf_bytes": output.stat().st_size, "pdf_sha256": sha256(output.read_bytes()).hexdigest(), "inputs": {"spec_sha256": spec_hash}}
            output.with_suffix(".receipt.json").write_text(json.dumps(record))
            self.assertTrue(has_verified_receipt(output, spec_hash))
            self.assertFalse(has_verified_receipt(output, "changed-spec"))
            output.write_bytes(b"changed")
            self.assertFalse(has_verified_receipt(output, spec_hash))


if __name__ == "__main__":
    unittest.main()
