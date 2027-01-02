"""Style standings reach the climb: the operator's recorded choices become `style_win_rate`/`style_picks` readings
that validate against `$defs/readingLine` and cite the choice file. Built from a fresh topic so it does not depend
on the video fixture."""

import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from research_model.schema import validate  # noqa: E402

spec = importlib.util.spec_from_file_location("collector_deliverables_styles", HERE / "model_collectors" / "deliverables.py")
collector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(collector)
records = collector.records()
SCHEMA = json.loads((HERE / ".." / "references" / "model.schema.json").read_text(encoding="utf-8"))
PNG = b"\x89PNG\r\n\x1a\n" + b"cover-canary" * 40
MODEL = {"workstreams": [{"id": "WS1", "judge": {"deliverable_ids": ["covers"]}}]}


class StyleReadingsTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.topic = Path(temp.name) / "topics" / "cover-topic"
        self.topic.mkdir(parents=True)
        (self.topic / "cover.png").write_bytes(PNG)
        records.register(self.topic, {"deliverable_id": "covers", "version": "v1", "title": "Cover set",
                                      "kind": "cover-set", "at": "2026-12-18", "path": "cover.png", "made_with": [],
                                      "summary": "A cover set for the style study.",
                                      "provenance": {"source": "owner", "ref": "cover.png"}})

    def choose(self, at, chosen, options):
        return records.record_choice(self.topic, {"deliverable_id": "covers", "at": at, "by": "operator",
                                                  "criterion": "cover-style", "options": options, "chosen": chosen,
                                                  "source": "hub", "ref": at})

    def test_recorded_choices_become_style_readings_the_model_accepts(self):
        self.choose("2026-12-18T10:00:00Z", "a", [{"id": "a", "style": "risograph-zine"},
                                                  {"id": "b", "style": "halftone-dossier"}])
        self.choose("2026-12-18T11:00:00Z", "c", [{"id": "c", "style": "risograph-zine"},
                                                  {"id": "d", "style": "swiss-grid"}])
        readings = collector.collect(self.topic, MODEL)
        styles = {(r["metric"], r.get("option")): r for r in readings if r["ws"] == "WS1"}
        self.assertEqual(styles[("style_win_rate", "risograph-zine")]["value"], 1.0)
        self.assertEqual(styles[("style_picks", "risograph-zine")]["value"], 2)
        self.assertEqual(styles[("style_win_rate", "halftone-dossier")]["value"], 0.0)
        for reading in readings:
            self.assertEqual(reading["source"]["kind"], "deliverable-records")
            self.assertTrue(Path(reading["source"]["ref"]).is_file(), reading["source"]["ref"])
            self.assertEqual(validate(reading, SCHEMA["$defs"]["readingLine"], SCHEMA, "reading"), [])

    def test_no_choices_means_no_style_readings(self):
        self.assertEqual(collector.style_readings(records, self.topic, {"covers": ["WS1"]}), [])


if __name__ == "__main__":
    unittest.main()
