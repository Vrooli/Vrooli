import unittest

from audio_phrase_edit import Edit, project, replay


MODEL = dict(weights=dict(we=-1., ec=-1., context=-1.), threshold=0.)


def group(i, j):
    return dict(i=i, j=j, sides=[-.3, -.1], we=-.2, ec=-.2, power=.5, ambient=.05)


class PhraseEditTests(unittest.TestCase):
    def test_punctuation_ownership(self):
        for prefix, trailing, expected in [
            (["!"], "!", "!"), (["?"], ".", "?"), ([], ".", "."),
            (["."], "?", "."), ([], "!", ""),
        ]:
            tokens = [" Wait", *prefix, " Someone", trailing, " Continue"]
            i = 1 + len(prefix)
            text, _ = replay(tokens, [group(i, i+1)], MODEL)
            self.assertEqual(text, "Wait" + expected + " Continue")

    def test_period_timed_with_next_phrase(self):
        text, edits = replay([" A", ".", " Stranger", ".", " B"], [group(1, 4)], MODEL)
        self.assertEqual((text, edits), ("A. B", [Edit(2, 4)]))

    def test_punctuation_alone(self):
        self.assertEqual(replay([" Go", ".", " Next"], [group(1, 2)], MODEL),
                         ("Go. Next", []))

    def test_no_partial_words_or_numeric_fragments(self):
        for parts in [[" 3", ".", "14", " pi"], [" O", "'", "Brien", " came"],
                      [" don", "'t", " move"], [" save", " $", "150", " today"],
                      [" send", " 6", ":", "15", " pm"], [" first", " last", "name"]]:
            self.assertEqual(project(parts, [(1, 2)]), [])
        self.assertEqual(project([" cost", " 3", ".", "14", " today"], [(1, 2)]), [])

    def test_multiple_and_adjacent(self):
        tokens = [" A", " bad", ".", " bad", "!", " B", " bad", " C"]
        text, edits = replay(tokens, [group(1, 3), group(3, 4), group(6, 7)], MODEL)
        self.assertEqual((text, edits), ("A B C", [Edit(1, 5), Edit(6, 7)]))

    def test_ties_low_contrast_and_silence_preserve_text(self):
        tokens = [" A", " bad", " B"]
        for values in [dict(sides=[-.4, .4]), dict(ambient=.051), dict(power=0, ambient=0)]:
            self.assertEqual(replay(tokens, [dict(group(1, 2), **values)], MODEL),
                             ("A bad B", []))
        self.assertEqual(replay(tokens, [dict(group(1, 2), ambient=.051)], MODEL,
                                contrast=False)[0], "A B")

    def test_invalid_ranges_and_evidence(self):
        for ranges in [[(2, 1)], [(1, 4)], [(-1, 1)], [(0, 2), (1, 3)], [(True, 2)]]:
            with self.assertRaises(ValueError):
                project([" A", " x", " B"], ranges)
        for values in [dict(sides=[.1, float("nan")]), dict(ambient=-.1), dict(ec=2.)]:
            with self.assertRaises(ValueError):
                replay([" A", " x", " B"], [dict(group(1, 2), **values)], MODEL)
