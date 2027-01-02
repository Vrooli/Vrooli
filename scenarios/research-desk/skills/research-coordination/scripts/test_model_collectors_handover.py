"""The handover collector turns a topic's landing figure into one `_supervision` reading the model accepts,
and adds nothing until the topic has actually handed something over."""

import importlib.util
import json
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from research_model.topic import Topic  # noqa: E402

spec = importlib.util.spec_from_file_location("collector_handover", HERE / "model_collectors" / "handover.py")
collector = importlib.util.module_from_spec(spec)
spec.loader.exec_module(collector)
handover = collector.tool()

TOPIC = "cover-topic"


class HandoverCollectorTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.home = Path(temp.name)
        self.topic = self.home / "topics" / TOPIC
        (self.topic / "model").mkdir(parents=True)
        (self.topic / "model" / "MODEL.json").write_text(json.dumps({"workstreams": []}))
        (self.topic / "skills").mkdir()
        (self.topic / "skills" / "x.md").write_text("moveable\n" * 30)

    def hand_over(self):
        path = self.topic / "skills" / "x.md"
        handover.record(self.topic, {"at": "2026-12-18T10:00:00Z", "kind": "skill", "source": "skills/x.md",
                                     "destination": "scenarios/foo/skills/x.md", "by": "owner", "note": "matured",
                                     "bytes": path.stat().st_size})
        path.unlink()  # the move removes the source

    def test_the_landing_figure_becomes_a_supervision_reading_the_model_accepts(self):
        self.hand_over()
        rows = collector.collect(self.topic, {"workstreams": []}, None)
        self.assertEqual(len(rows), 1)
        reading = rows[0]
        self.assertEqual((reading["ws"], reading["metric"], reading["unit"]), ("_supervision", "handover_ratio", "ratio"))
        self.assertEqual(reading["at"], "2026-12-18T10:00:00Z")
        topic = Topic(self.home, TOPIC)
        self.assertEqual(topic.reading_errors(reading), [])
        # Re-collecting with nothing new yields the same row, so model.py dedupes instead of piling up lines.
        self.assertEqual(collector.collect(self.topic, {"workstreams": []}, None), rows)

    def test_no_handover_means_no_reading(self):
        self.assertEqual(collector.collect(self.topic, {"workstreams": []}, None), [])


if __name__ == "__main__":
    unittest.main()
