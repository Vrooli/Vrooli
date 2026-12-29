import importlib.util
import hashlib
import json
import os
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("measurement_producer.py")
SPEC = importlib.util.spec_from_file_location("measurement_producer", SCRIPT)
MODULE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MODULE)


class MeasurementProducerTests(unittest.TestCase):
    def test_real_shape_uses_count_as_value_and_target(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            model = root / "topics" / "experiment-operations" / "model" / "MODEL.json"
            model.parent.mkdir(parents=True)
            model.write_text(json.dumps({"dimensions": [
                {"id": "computed-measures", "name": "Computed"},
                {"id": "other", "measuring_command": ["true"]},
            ]}))
            result = MODULE.produce(root)
            MODULE.validate_event(root, result)
            forged = dict(result)
            forged["value"] = 2
            with self.assertRaisesRegex(ValueError, "does not match"):
                MODULE.validate_event(root, forged)
            forged_target = dict(result, target={"op": ">=", "value": 99})
            with self.assertRaisesRegex(ValueError, "does not match"):
                MODULE.validate_event(root, forged_target)
        self.assertEqual(result["topic_id"], "experiment-operations")
        self.assertEqual(result["workstream_ids"], ["EO1"])
        self.assertEqual(result["dimension_id"], "computed-measures")
        self.assertEqual(result["unit"], "dimensions")
        self.assertEqual(result["value"], 1)
        self.assertEqual(result["target"], {"op": ">=", "value": 2})
        self.assertEqual(len(result["source"]["sha256"]), 64)
        self.assertIn(result["source"]["sha256"], result["idempotency_key"])

    def test_empty_home_is_unknown_not_a_zero_reading(self):
        with tempfile.TemporaryDirectory() as tmp:
            with self.assertRaisesRegex(ValueError, "no real topic"):
                MODULE.produce(Path(tmp))

    def test_current_real_source_digest_value_and_target_match_independent_read(self):
        home = Path(os.environ.get("VROOLI_RESEARCH_HOME", Path.home() / ".vrooli/research")).resolve()
        paths = sorted((home / "topics").glob("*/model/MODEL.json"))
        self.assertTrue(paths, f"no current topic models under {home}")
        manifest = []
        topic_count = dimension_count = measured = 0
        for path in paths:
            if path.parent.parent.is_symlink():
                continue
            raw = path.read_bytes()
            data = json.loads(raw)
            dims = [d for d in data.get("dimensions", [])
                    if isinstance(d, dict) and isinstance(d.get("id"), str)]
            topic_count += 1
            dimension_count += len({d["id"] for d in dims})
            measured += sum(any("command" in key.lower() for key in d) for d in dims)
            manifest.append({"path": path.relative_to(home).as_posix(),
                             "sha256": hashlib.sha256(raw).hexdigest()})
        canonical = json.dumps(manifest, sort_keys=True, separators=(",", ":")).encode()
        expected_digest = hashlib.sha256(canonical).hexdigest()
        event = MODULE.produce(home)
        self.assertEqual(event["topic_id"], "experiment-operations")
        self.assertEqual(event["workstream_ids"], ["EO1"])
        self.assertEqual(event["dimension_id"], "computed-measures")
        self.assertEqual(event["value"], measured)
        self.assertEqual(event["target"], {"op": ">=", "value": dimension_count})
        self.assertEqual(event["source"]["kind"], "topic-model-audit")
        self.assertEqual(event["source"]["locator"], str(home / "topics"))
        self.assertEqual(event["source"]["sha256"], expected_digest)
        self.assertEqual(event["source"]["topic_count"], topic_count)
        self.assertEqual(event["source"]["dimension_count"], dimension_count)
        MODULE.validate_event(home, event)
        forged = dict(event)
        forged["source"] = dict(event["source"], sha256="0" * 64)
        with self.assertRaisesRegex(ValueError, "does not match"):
            MODULE.validate_event(home, forged)
        forged_producer = dict(event, producer={"id": "unknown", "revision": "v1"})
        with self.assertRaisesRegex(ValueError, "does not match"):
            MODULE.validate_event(home, forged_producer)
        forged_dimension = dict(event, dimension_id="other-dimension")
        with self.assertRaisesRegex(ValueError, "does not match"):
            MODULE.validate_event(home, forged_dimension)


if __name__ == "__main__":
    unittest.main()
