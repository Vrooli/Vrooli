import json
import unittest
import xml.etree.ElementTree as ET
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock


SOURCE = (Path(__file__).resolve().parents[1] / "release-text.py").read_text()


def run(kind="area", tier="fast", packet=None, value=None, error=None):
    theme = {"id": "t1", "name": "Desk", "areas": [{"key": "demo", "claims": [{"ref": "demo#1", "text": "Prepare notes"}]}]}
    if packet is None:
        packet = json.dumps({"area": {"label": "Demo", "change": "new"}, "sources": [{"id": "S1", "kind": "doc", "excerpt": "Preview the notes before publishing."}],
                             "areas": [{"key": "demo", "change": "new"}], "themes": [theme],
                             "section": {"kind": "theme"}})
    block = {"text": "Prepare <notes> & review.", "sources": [1]}
    section = {"heading": "Desk", "paragraph": block, "bullets": [dict(block, label="Draft")]*2}
    values = {"area": {"tagline": "area", "claims": ["S1:1"]},
              "themes": {"themes": [{"name": "Release", "tagline": "Prepare notes", "areas": [1]}]},
              "section": section, "draft": {"title": "Notes", "overview": block,
                                             "sections": [dict(section, theme="t1")]}}
    row = dict(provider="fixture", model="fixture", providerCallsMade=1, usage={"outputTokens": "7"},
               validated=True, valueJson=json.dumps(values.get(kind) if value is None else value))
    if error:
        row["error"] = error
    infer = Mock(return_value=SimpleNamespace(raw=lambda: row))
    report = Mock()
    helper = SimpleNamespace(
        envelope=lambda *args, **kwargs: dict(status="failed", signals={}, errors=[], evidence=[], **kwargs),
        report=report,
    )
    exec(SOURCE, {"inputs": dict(kind=kind, tier=tier, packet=packet), "program": helper,
                  "ai_gateway": SimpleNamespace(inference=SimpleNamespace(run=infer))})
    report.assert_called_once()
    return report.call_args.args[0], infer


class ReleaseText(unittest.TestCase):
    def test_single_local_call_for_each_task(self):
        for kind, tier in [("area", "fast"), ("area", "strong"), ("themes", "strong"),
                           ("section", "strong"), ("draft", "strong")]:
            with self.subTest(kind=kind, tier=tier):
                envelope, infer = run(kind, tier)
                self.assertEqual(envelope["status"], "ok")
                infer.assert_called_once()
                kwargs = infer.call_args.kwargs
                self.assertEqual(kwargs["profile"], "PROFILE_LOCAL_ONLY")
                self.assertEqual(kwargs["privacy_class"], "PRIVACY_CLASS_CONFIDENTIAL")
                self.assertEqual(kwargs["max_provider_calls"], 1)
                self.assertEqual(kwargs["role"], "summarize.faithful" if tier == "fast" else "write.git_control_tower_release")
                self.assertEqual(envelope["signals"]["usage"], {"outputTokens": "7"})
                self.assertEqual(json.loads(kwargs["schema_json"])["type"], "object")
                root = ET.fromstring(envelope["signals"]["text"])
                self.assertEqual(root.tag, "gct_release_" + kind)
                if kind == "themes":
                    self.assertEqual(root.findtext("theme/area"), "demo")
                if kind == "section":
                    self.assertEqual(root.findtext("p"), "Prepare <notes> & review.")

    def test_device_studio_numbers_and_prd_template_metadata(self):
        packet = {"area": {"label": "Device Studio", "change": "new"}, "sources": [
            {"id": "S1", "kind": "doc", "excerpt": "# What You Get\nAll six saved demonstration projects have direct outputs."},
            {"id": "S2", "kind": "doc", "excerpt": "> **Template Version**: 2.0\n> **Canonical Reference**: template.md"},
            {"id": "S3", "kind": "facts", "detail": "984 files (+189177 −0 lines) · CLI 0→58 · API 0→55"}]}
        result, infer = run(packet=json.dumps(packet), value={"tagline": "S1:1", "claims": ["S1:1", "S3:2"]})
        prompt = json.loads(infer.call_args.kwargs["source"])
        self.assertNotIn("Template Version", str(prompt))
        self.assertNotIn("2.0", str(prompt))
        self.assertEqual(prompt["choices"][0][2], "What You Get")
        root = ET.fromstring(result["signals"]["text"])
        self.assertEqual([(el.get("sources"), el.text) for el in root.findall("claim")],
                         [("S1", "All six saved demonstration projects have direct outputs."), ("S3", "CLI 0→58")])
        invalid, _ = run(packet=json.dumps(packet), value={"tagline": "area", "claims": ["S2:1"]})
        self.assertEqual(invalid["status"], "failed")
        self.assertNotIn("text", invalid["signals"])

    def test_large_grouping_preserves_coverage_and_moves_one_area(self):
        rows = [{"key": "scenarios/domain-%d-item-%d" % (i % 24, i),
                 "change": "new", "highlighted": i == 417, "tagline": "Tracks category %d" % (i % 24)}
                for i in range(423)]
        packet = {"areas": rows, "current_themes": [{"name": "Prior", "area_keys": [rows[5]["key"], rows[8]["key"]]}]}
        # Capture the exact request, then simulate a model assigning every offered cohort.
        _, probe = run("themes", "strong", json.dumps(packet, separators=(",", ":")), {"themes": []})
        kwargs = probe.call_args.kwargs
        source = json.loads(kwargs["source"])
        self.assertIn("418/domain-9-item-417*", source["cohorts"])
        self.assertIn("prior=1", source["cohorts"])
        group_count = json.loads(kwargs["schema_json"])["properties"]["themes"]["items"]["properties"]["areas"]["items"]["maximum"]
        self.assertLess(group_count, 96)
        value = {"themes": [{"name": "First", "tagline": "Summary", "areas": list(range(1, group_count+1))},
                            {"name": "Second", "tagline": "Moved", "areas": [1]}],
                 "moves": [{"row": 418, "theme": 2}]}
        env, _ = run("themes", "strong", json.dumps(packet, separators=(",", ":")), value)
        root = ET.fromstring(env["signals"]["text"])
        entries = [node.text for node in root.findall("theme/area")]
        self.assertCountEqual(entries, [area["key"] for area in rows])
        self.assertEqual(root.findall("theme")[1].findtext("area"), rows[417]["key"])

    def test_unsupported_or_oversize_input_never_reaches_gateway(self):
        for kwargs in ({"kind": "publish"}, {"packet": '{"text":"' + "é" * 24000 + '"}'},
                       {"packet": "[]"}, {"kind": "draft", "tier": "fast"}):
            envelope, infer = run(**kwargs)
            infer.assert_not_called()
            self.assertEqual(envelope["errors"][0]["class"], "invalid_input")

    def test_bad_citations_and_gateway_failures_preserve_usage_and_withhold_text(self):
        for kwargs in ({"value": {"tagline": "Summary", "claims": [{"sources": ["bogus"], "text": "fact"}]}},
                       {"kind": "themes", "tier": "strong", "value": {"themes": [{"name": "A", "tagline": "B", "areas": [99]}]}},
                       {"error": {"code": "INFERENCE_ERROR_CODE_UNAVAILABLE",
                                  "message": "/private/file: request exceeds context window"}}):
            envelope, infer = run(**kwargs)
            infer.assert_called_once()
            self.assertEqual(envelope["status"], "failed")
            self.assertEqual(envelope["signals"]["usage"], {"outputTokens": "7"})
            self.assertNotIn("text", envelope["signals"])
            self.assertNotIn("/private/file", str(envelope))
