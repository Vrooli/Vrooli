"""The declared aspect vocabulary: every studio names an aspect the same way."""
from __future__ import annotations

from pathlib import Path
import sys
import unittest

HERE = Path(__file__).resolve().parent
if str(HERE) not in sys.path:
    sys.path.insert(0, str(HERE))

import assessment  # noqa: E402


class AspectVocabularyTests(unittest.TestCase):
    def setUp(self):
        self.config = assessment.Config.load()

    def test_a_kind_has_its_declared_aspects(self):
        self.assertEqual(self.config.aspects_for("copy")[:2], ["overall", "prose"])

    def test_an_undeclared_kind_falls_back_to_the_default(self):
        self.assertEqual(self.config.aspects_for("no-such-kind"), self.config.aspects.get("default"))

    def test_every_declared_kind_starts_with_overall(self):
        for kind, aspects in self.config.aspects.get("kinds", {}).items():
            self.assertEqual(aspects[0], "overall", kind)


if __name__ == "__main__":
    unittest.main()
