import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2] / "src/book_studio/engine"
sys.path.insert(0, str(ROOT / "tools"))
from validate_flow_receipt import validate


class FlowReceiptTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name) / "evidence"
        self.root.mkdir()
        self.request_sha = self.write("request.json", b'{"kind":"magazine"}\n')
        self.source_sha = self.write("source/r1.json", b'{"title":"Issue"}\n')
        self.output_sha = self.write("packages/r1/interior.html", b"<html>issue</html>")
        self.flow = {
            "contract_version": "cbt2-flow-v1",
            "job": {
                "job_id": "fixture-test",
                "kind": "magazine",
                "selection_status": "exploratory",
                "request_schema": "magazine-action.schema.json",
                "request_path": "request.json",
                "request_sha256": self.request_sha,
            },
            "source": {
                "source_id": "test-source",
                "original_sha256": self.source_sha,
                "path": "source/r1.json",
                "retained": True,
            },
            "revisions": [
                {
                    "revision": 1,
                    "source_sha256": self.source_sha,
                    "parent_source_sha256": None,
                    "path": "source/r1.json",
                }
            ],
            "outputs": [
                {
                    "version": "0.1.0",
                    "kind": "html",
                    "path": "packages/r1/interior.html",
                    "sha256": self.output_sha,
                    "source_sha256": self.source_sha,
                    "complete": True,
                }
            ],
            "feedback": [],
            "runs": [
                {
                    "case": "local",
                    "dependency": "none",
                    "outcome": "success",
                    "source_retained": True,
                    "continuation": "revise retained source",
                }
            ],
        }
        self.flow_path = self.root / "flow.json"
        self.save_flow()

    def write(self, relative, data):
        path = self.root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
        return hashlib.sha256(data).hexdigest()

    def save_flow(self):
        self.flow_path.write_text(json.dumps(self.flow), encoding="utf-8")

    def test_valid_receipt_verifies_source_lineage_and_output_hash(self):
        self.assertEqual(validate(self.flow_path, self.root), [])

    def test_output_tampering_is_detected(self):
        (self.root / "packages/r1/interior.html").write_text("<html>changed</html>")
        self.assertTrue(any("SHA-256 mismatch" in issue for issue in validate(self.flow_path, self.root)))

    def test_broken_revision_parent_is_detected(self):
        self.flow["revisions"][0]["parent_source_sha256"] = "a" * 64
        self.save_flow()
        self.assertTrue(any("parent does not match" in issue for issue in validate(self.flow_path, self.root)))

    def test_path_escape_is_detected(self):
        outside = Path(self.temp.name) / "outside.html"
        outside.write_text("outside")
        (self.root / "outside-link.html").symlink_to(outside)
        self.flow["outputs"][0]["path"] = "outside-link.html"
        self.flow["outputs"][0]["sha256"] = hashlib.sha256(b"outside").hexdigest()
        self.save_flow()
        self.assertTrue(any("path escapes evidence root" in issue for issue in validate(self.flow_path, self.root)))

    def test_feedback_requires_a_matching_retained_page_map(self):
        self.flow["feedback"] = [{
            "book": "issue",
            "version": "0.1.0",
            "page_map_hash": "b" * 64,
            "items": [{"page": 1, "anchor": "lead-title", "kind": "text", "note": "Adjust title spacing.", "severity": "blocking"}],
            "constraints": ["keep other pages byte-identical"],
            "request": "Return a new immutable version with the requested change.",
        }]
        self.save_flow()
        self.assertTrue(any("requires a retained page map" in issue for issue in validate(self.flow_path, self.root)))
        page_map_hash = "c" * 64
        page_map_document = json.dumps({
            "schema": "book-studio.page-map.v1",
            "page_map_hash": page_map_hash,
            "pages": [{"index": 1, "blocks": [{"id": "lead-title"}]}],
        }).encode() + b"\n"
        page_map_file_sha = self.write("page-map.json", page_map_document)
        self.flow["page_map"] = {
            "artifact_path": "page-map.json",
            "artifact_sha256": page_map_file_sha,
            "page_map_hash": page_map_hash,
        }
        self.flow["feedback"][0]["page_map_hash"] = page_map_hash
        self.flow["feedback"][0]["version"] = "0.0.9"
        self.save_flow()
        self.assertTrue(any("not a retained output version" in issue for issue in validate(self.flow_path, self.root)))
        self.flow["feedback"][0]["version"] = "0.1.0"
        self.save_flow()
        self.assertEqual(validate(self.flow_path, self.root), [])
        self.flow["feedback"][0]["page_map_hash"] = "d" * 64
        self.save_flow()
        self.assertTrue(any("page-map hash differs" in issue for issue in validate(self.flow_path, self.root)))

    def test_feedback_anchor_must_exist_on_pinned_page(self):
        page_map_hash = "e" * 64
        page_map_document = json.dumps({
            "schema": "book-studio.page-map.v1",
            "page_map_hash": page_map_hash,
            "pages": [{"index": 1, "blocks": [{"id": "lead-title"}]}],
        }).encode() + b"\n"
        page_map_file_sha = self.write("page-map.json", page_map_document)
        self.flow["page_map"] = {
            "artifact_path": "page-map.json",
            "artifact_sha256": page_map_file_sha,
            "page_map_hash": page_map_hash,
        }
        self.flow["feedback"] = [{
            "book": "issue",
            "version": "0.1.0",
            "page_map_hash": page_map_hash,
            "items": [{"page": 1, "anchor": "missing-block", "kind": "text", "note": "Adjust title spacing.", "severity": "blocking"}],
            "constraints": [],
            "request": "Apply this request without overwriting the source revision.",
        }]
        self.save_flow()
        self.assertTrue(any("anchor missing-block is absent" in issue for issue in validate(self.flow_path, self.root)))
        self.flow["feedback"][0]["items"][0]["anchor"] = "lead-title"
        self.flow["feedback"][0]["items"][0]["page"] = 2
        self.save_flow()
        self.assertTrue(any("page 2 is absent" in issue for issue in validate(self.flow_path, self.root)))

    def test_failure_evidence_is_hash_pinned(self):
        evidence_sha = self.write("evidence/invalid.json", b'{"case":"invalid"}\\n')
        self.flow["runs"][0]["evidence_path"] = "evidence/invalid.json"
        self.flow["runs"][0]["evidence_sha256"] = evidence_sha
        self.save_flow()
        self.assertEqual(validate(self.flow_path, self.root), [])
        (self.root / "evidence/invalid.json").write_text('{"case":"changed"}')
        self.assertTrue(any("evidence SHA-256 mismatch" in issue for issue in validate(self.flow_path, self.root)))


if __name__ == "__main__":
    unittest.main()
