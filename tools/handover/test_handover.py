import json
import sys
import tempfile
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import handover  # noqa: E402

SCHEMA_PATH = (HERE.parents[1] / "scenarios" / "research-desk" / "skills" / "research-coordination"
               / "references" / "model.schema.json")


class HandoverTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.topic = Path(temp.name) / "topics" / "cover-topic"
        (self.topic / "skills" / "cover-style").mkdir(parents=True)
        (self.topic / "skills" / "cover-style" / "SKILL.md").write_text("a moveable skill\n" * 20)
        (self.topic / "knowledge").mkdir()
        (self.topic / "knowledge" / "notes.md").write_text("kept knowledge\n" * 5)

    def move(self, source, destination, **changes):
        path = self.topic / source
        entry = {"at": "2026-12-18T10:00:00Z", "kind": "skill", "source": source, "destination": destination,
                 "by": "owner", "note": "matured into the scenario", "bytes": path.stat().st_size}
        return handover.record(self.topic, entry | changes)

    def test_a_handover_that_leaves_the_topic_raises_the_landing_ratio(self):
        entry = self.move("skills/cover-style/SKILL.md", "scenarios/cover-scenario/skills/cover-style/SKILL.md")
        (self.topic / "skills" / "cover-style" / "SKILL.md").unlink()  # the move removes the source
        figure = handover.measure(self.topic)
        self.assertEqual(figure["handovers"], 1)
        self.assertEqual(figure["landed"], 1)
        self.assertEqual(figure["not_removed"], [])
        self.assertEqual(figure["landed_bytes"], entry["bytes"])
        self.assertAlmostEqual(figure["landing_ratio"], entry["bytes"] / (entry["bytes"] + figure["remaining_bytes"]), places=4)
        self.assertEqual(handover.check(self.topic), [])

    def test_a_source_left_behind_is_flagged(self):
        self.move("skills/cover-style/SKILL.md", "scenarios/cover-scenario/skills/cover-style/SKILL.md")
        figure = handover.measure(self.topic)  # source still present
        self.assertEqual(figure["not_removed"], ["skills/cover-style/SKILL.md"])
        self.assertEqual(figure["landed"], 0)
        self.assertTrue(handover.check(self.topic))

    def test_a_destination_must_land_in_a_project_home_and_not_the_topic(self):
        with self.assertRaises(handover.HandoverError):
            self.move("skills/cover-style/SKILL.md", "skills/cover-style/copy.md")
        with self.assertRaises(handover.HandoverError):
            self.move("skills/cover-style/SKILL.md", "scenarios/cover-scenario/x.md", kind="not-a-kind")

    def test_the_landing_figure_becomes_a_reading_the_model_accepts(self):
        self.move("skills/cover-style/SKILL.md", "scenarios/cover-scenario/skills/cover-style/SKILL.md")
        (self.topic / "skills" / "cover-style" / "SKILL.md").unlink()
        row = handover.reading(self.topic, at="2026-12-18T12:00:00Z")
        self.assertEqual(row["ws"], "_supervision")
        self.assertEqual(row["metric"], "handover_ratio")
        if SCHEMA_PATH.is_file():
            sys.path.insert(0, str(SCHEMA_PATH.parents[1] / "scripts"))
            from research_model.schema import validate  # noqa: PLC0415
            schema = json.loads(SCHEMA_PATH.read_text(encoding="utf-8"))
            self.assertEqual(validate(row, schema["$defs"]["readingLine"], schema, "reading"), [])


if __name__ == "__main__":
    unittest.main()
