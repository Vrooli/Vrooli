import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT))
import book_disk_admission
from book_disk_admission import (
    AdmissionError,
    COMPLETION_RECEIPT_NAME,
    COMPLETION_RECEIPT_PREALLOCATED_BYTES,
    completion_result,
    prepare_completion_receipt,
)


class DiskCompletionReceiptTests(unittest.TestCase):
    def test_preallocated_receipt_includes_exact_per_filesystem_actuals(self):
        receipt = {
            "id": "dsk-book-42",
            "status": "completed",
            "cleanup_verified": True,
            "filesystems": [
                {"filesystem_id": "dev:8:1", "actual_delta_bytes": 8192, "actual_delta_basis": "filesystem_available_bytes_decrease"},
                {"filesystem_id": "dev:8:2", "actual_delta_bytes": -4096, "actual_delta_basis": "filesystem_available_bytes_decrease"},
            ],
        }
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / "published"
            package.mkdir()
            target = prepare_completion_receipt(package, receipt["id"])
            before_completion_size = target.stat().st_size
            result = completion_result(package, receipt)
            self.assertEqual(before_completion_size, COMPLETION_RECEIPT_PREALLOCATED_BYTES)
            self.assertEqual(result["disk_admission_receipt_delivery"], {"status": "retained", "path": str(target), "lease_id": "dsk-book-42"})
            self.assertEqual(json.loads(target.read_text()), receipt)
            self.assertEqual(target.stat().st_size, before_completion_size)

    def test_finalization_failure_keeps_pending_marker_and_full_ledger_receipt(self):
        receipt = {
            "id": "dsk-book-43",
            "status": "completed",
            "cleanup_verified": True,
            "filesystems": [{"filesystem_id": "dev:8:1", "actual_delta_bytes": 51, "actual_delta_basis": "filesystem_available_bytes_decrease"}],
        }
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / "published"
            package.mkdir()
            target = prepare_completion_receipt(package, receipt["id"])
            original_open = Path.open

            def fail_final_write(path, mode="r", *args, **kwargs):
                if path == target and mode == "r+b":
                    raise OSError("read-only filesystem")
                return original_open(path, mode, *args, **kwargs)

            with patch.object(Path, "open", new=fail_final_write):
                result = completion_result(package, receipt)
            delivery = result["disk_admission_receipt_delivery"]
            self.assertEqual(delivery["status"], "ledger_only")
            self.assertEqual(delivery["lease_id"], "dsk-book-43")
            self.assertIn("could not be finalized after completed lease", delivery["error"])
            self.assertEqual(delivery["pending_path"], str(target))
            self.assertEqual(result["disk_admission_completion"], receipt)
            self.assertEqual(json.loads(target.read_text().rstrip()), {"status": "completion_pending", "lease_id": "dsk-book-43"})

    def test_missing_lease_id_fails_before_writes(self):
        with tempfile.TemporaryDirectory() as tmp:
            with self.assertRaisesRegex(AdmissionError, "without the admitted lease id"):
                prepare_completion_receipt(Path(tmp), None)


if __name__ == "__main__":
    unittest.main()
