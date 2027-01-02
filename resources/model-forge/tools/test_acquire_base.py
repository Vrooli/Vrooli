import contextlib
import fnmatch
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch

import acquire_base


class AcquireBaseTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.out = Path(tmp.name).resolve() / "input"
        self.weight = SimpleNamespace(rfilename="model.safetensors", size=4)
        self.info = SimpleNamespace(sha="a" * 40, siblings=[self.weight])
        self.download = Mock()
        self.info_api = Mock(return_value=self.info)
        hub = SimpleNamespace(
            HfApi=lambda: SimpleNamespace(model_info=self.info_api),
            snapshot_download=self.download,
            __version__="fixture",
        )

        def select(items, *, allow_patterns, ignore_patterns, key):
            return [item for item in items
                    if not any(fnmatch.fnmatch(key(item), p) for p in ignore_patterns or [])]

        modules = patch.dict(sys.modules, {
            "huggingface_hub": hub,
            "huggingface_hub.utils": SimpleNamespace(filter_repo_objects=select),
        })
        modules.start()
        self.addCleanup(modules.stop)

    def acquire(self, *options):
        args = ["--repo", "test/fixture", "--license", "fixture",
                "--out", str(self.out), "--max-bytes", "4", *options]
        with contextlib.redirect_stdout(io.StringIO()):
            return acquire_base.main(args)

    def test_over_budget_and_unknown_size_do_not_start_download(self):
        for size in [5, None]:
            self.weight.size = size
            with self.assertRaisesRegex(SystemExit, "budget|missing file size"):
                self.acquire()
            self.download.assert_not_called()
            self.assertFalse(self.out.exists())
            self.assertTrue(self.info_api.call_args.kwargs["files_metadata"])

    def test_failure_removes_partial_bytes_only(self):
        sentinel = self.out.parent / "existing"
        sentinel.write_bytes(b"keep")

        def fail(**kwargs):
            (Path(kwargs["local_dir"]) / self.weight.rfilename).write_bytes(b"part")
            raise OSError("interrupted")

        self.download.side_effect = fail
        with self.assertRaisesRegex(OSError, "interrupted"):
            self.acquire()
        self.assertEqual(list(self.out.parent.iterdir()), [sentinel])
        self.assertEqual(sentinel.read_bytes(), b"keep")

    def test_truncated_snapshot_is_never_published(self):
        self.download.side_effect = lambda **kw: (Path(kw["local_dir"]) / self.weight.rfilename).write_bytes(b"x")
        with self.assertRaisesRegex(SystemExit, "size mismatch"):
            self.acquire()
        self.assertEqual(list(self.out.parent.iterdir()), [])

    def test_filtered_snapshot_is_published_with_final_receipt_paths(self):
        self.info.siblings.append(SimpleNamespace(rfilename="model.fp16.safetensors", size=3))
        self.download.side_effect = lambda **kw: (Path(kw["local_dir"]) / self.weight.rfilename).write_bytes(b"data")
        self.assertEqual(self.acquire("--exclude", "*.fp16.safetensors"), 0)
        self.assertEqual(self.download.call_args.kwargs["ignore_patterns"], ["*.fp16.safetensors"])
        self.assertEqual(self.download.call_args.kwargs["revision"], self.info.sha)
        receipt = json.loads((self.out / "acquisition-receipt.json").read_text())
        self.assertEqual(receipt["files"][0]["path"], str(self.out / self.weight.rfilename))
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(acquire_base.main(["--out", str(self.out), "--verify"]), 0)
        with self.assertRaisesRegex(SystemExit, "not empty"):
            self.acquire()
        self.download.assert_called_once()


if __name__ == "__main__":
    unittest.main()
