"""The service must pass immutable model revisions to SpeechBrain."""

from __future__ import annotations

import sys
import types
import unittest
from unittest.mock import patch

try:
    import server

    _HAVE = True
except Exception:  # noqa: BLE001 -- resource dependencies are optional on host
    _HAVE = False


@unittest.skipUnless(_HAVE, "torch/server unavailable on host")
class ModelRevisionTest(unittest.TestCase):
    def test_encoder_load_uses_configured_immutable_revision(self):
        calls = []

        class EncoderClassifier:
            @staticmethod
            def from_hparams(**kwargs):
                calls.append(kwargs)
                return object()

        modules = {
            "speechbrain": types.ModuleType("speechbrain"),
            "speechbrain.inference": types.ModuleType("speechbrain.inference"),
            "speechbrain.inference.speaker": types.ModuleType("speechbrain.inference.speaker"),
        }
        modules["speechbrain"].__path__ = []
        modules["speechbrain.inference"].__path__ = []
        modules["speechbrain.inference.speaker"].EncoderClassifier = EncoderClassifier
        original = server._classifier
        try:
            server._classifier = None
            with patch.dict(sys.modules, modules):
                server._load_model()
        finally:
            server._classifier = original

        self.assertEqual(len(calls), 1)
        self.assertEqual(calls[0]["source"], "speechbrain/spkrec-ecapa-voxceleb")
        self.assertEqual(calls[0]["revision"], server.MODEL_REVISION)

    def test_separator_load_uses_configured_immutable_revision(self):
        calls = []

        class SepformerSeparation:
            @staticmethod
            def from_hparams(**kwargs):
                calls.append(kwargs)
                return object()

        modules = {
            "speechbrain": types.ModuleType("speechbrain"),
            "speechbrain.inference": types.ModuleType("speechbrain.inference"),
            "speechbrain.inference.separation": types.ModuleType("speechbrain.inference.separation"),
        }
        modules["speechbrain"].__path__ = []
        modules["speechbrain.inference"].__path__ = []
        modules["speechbrain.inference.separation"].SepformerSeparation = SepformerSeparation
        original = server._separator
        try:
            server._separator = None
            with patch.dict(sys.modules, modules):
                server._load_separator()
        finally:
            server._separator = original

        self.assertEqual(len(calls), 1)
        self.assertEqual(calls[0]["source"], "speechbrain/sepformer-wsj02mix")
        self.assertEqual(calls[0]["revision"], server.EXTRACTION_MODEL_REVISION)


if __name__ == "__main__":
    unittest.main()
