"""Negative controls for the disposable API qualification client."""
from contextlib import nullcontext
from io import BytesIO
import json
import struct
from types import SimpleNamespace
import unittest

from PIL import Image

import qualify_capabilities as checks


class QualificationTests(unittest.TestCase):
    def test_unexercised_compute_tools_are_detected(self):
        scheduled = {op for group in ("pixels", "motion") for op, *_ in checks.cases(group)}
        registered = {op for op, manifest in checks.TOOLS.items() if manifest["engine"] == "compute"}
        self.assertEqual(registered, scheduled)
        for group in checks.GROUPS:
            self.assertTrue(list(checks.cases(group)), group)

    def test_wrong_outputs_cannot_pass_on_size_or_http_success_alone(self):
        original, mask = checks.fixtures()
        wrong_cutout = Image.new("RGBA", checks.SIZE, (0, 0, 0, 0))
        for operation, image in (
            ("background_removal", wrong_cutout),
            ("flip", original),
            ("denoise", checks.grain(original)),
            ("object_removal", Image.new("RGB", checks.SIZE, "black")),
            ("segment", Image.new("L", checks.SIZE, 255)),
        ):
            with self.subTest(operation=operation), self.assertRaises(AssertionError):
                checks.check_result(operation, {}, checks.encode(image), original, mask)

    def test_watch_requires_identity_and_clean_trailer(self):
        def frame(flag, data):
            body = json.dumps(data).encode()
            return struct.pack(">BI", flag, len(body)) + body

        def collect(payload):
            reply = SimpleNamespace(raw=BytesIO(payload), raise_for_status=lambda: None)
            client = SimpleNamespace(post=lambda *a, **kw: nullcontext(reply))
            return list(checks.watch(client, "", "expected"))

        event = {"jobId": "expected", "state": checks.SUCCESS}
        success = frame(0, event)
        end = frame(2, {})
        self.assertEqual(collect(success + end), [event])
        for invalid in (
            success, frame(0, {"jobId": "wrong"}) + end,
            success + frame(2, {"error": {"code": "internal"}}),
        ):
            with self.assertRaises(AssertionError):
                collect(invalid)

    def test_model_outputs_require_unambiguous_execution_and_review(self):
        receipt = dict(execution_tier="local-cpu", execution_device="cpu", backend="onnxruntime",
                       route_local_model="u2netp", capacity_release="released", safety_review="passed")
        checks.check_execution("background_removal", "u2netp", receipt)
        for field in receipt:
            missing = {key: value for key, value in receipt.items() if key != field}
            with self.subTest(field=field), self.assertRaises(AssertionError):
                checks.check_execution("background_removal", "u2netp", missing)
        with self.assertRaises(AssertionError):
            checks.check_execution("background_removal", "isnet-general-use", receipt)


if __name__ == "__main__":
    unittest.main()
