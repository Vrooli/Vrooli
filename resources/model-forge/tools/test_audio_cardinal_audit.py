import unittest

from audio_cardinal_audit import missing_cardinals
from audio_conflict import tokens
from audio_slots import transcript_units


class CardinalAudit(unittest.TestCase):
    def test_alarm_and_temperature(self):
        plan = dict(cases=[dict(reference="Set alarm for seven.", other="Set alarm for 9."),
                           dict(reference="Sixty degrees.", other="Seventy degrees.")],
                    aliases={"alarm": ["alarm"]})
        gaps = missing_cardinals(plan)
        self.assertEqual(gaps, {"seven": "7", "nine": "9", "sixty": "60", "seventy": "70"})
        self.assertEqual(plan["aliases"], {"alarm": ["alarm"]})
        plan["aliases"].update({w: [w, d] for w, d in gaps.items()})
        self.assertEqual(missing_cardinals(plan), {})
        def units(text):
            return transcript_units(text, plan["aliases"], tokens)
        self.assertEqual(units("Set alarm for seven."), units("Set alarm for 7."))
        self.assertNotEqual(units("Set alarm for seven."), units("Set alarm to 7."))
        self.assertNotEqual(units("Sixty degrees."), units("70 degrees."))

    def test_separate_slots_and_partial_aliases(self):
        plan = dict(cases=[dict(reference=None, other="Seven or 9")],
                    aliases={"a": ["seven"], "b": ["7"], "c": ["nine"]})
        self.assertEqual(missing_cardinals(plan), {"seven": "7", "nine": "9"})
        plan["aliases"] = {"time": ["Seven", "7"], "9": ["nine", "9"]}
        self.assertEqual(missing_cardinals(plan), {})

    def test_no_fragments(self):
        plan = dict(cases=[dict(reference="7:30 7.5 7,000 seventeenfold", other=None)], aliases={})
        self.assertEqual(missing_cardinals(plan), {})

    def test_distinct_numbers_must_not_collapse(self):
        plan = dict(cases=[dict(reference="Seven", other="nine")],
                    aliases={"time": ["seven", "7", "nine", "9"]})
        self.assertEqual(missing_cardinals(plan), {"seven": "7", "nine": "9"})
