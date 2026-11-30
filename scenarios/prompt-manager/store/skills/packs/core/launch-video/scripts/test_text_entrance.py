import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import cv2
import numpy as np
import text_entrance
from text_entrance import classify_samples


def sample(time, *words):
    return {'time_seconds': time, 'sample_step_seconds': .1, 'words': list(words)}


class TextEntranceTests(unittest.TestCase):
    class FakeCapture:
        def __init__(self, last_frame):
            self.last_frame = last_frame
            self.frame_index = 0
            self.released = False

        def isOpened(self):
            return True

        def get(self, _property):
            return 30.0

        def set(self, prop, value):
            if prop == cv2.CAP_PROP_POS_FRAMES:
                self.frame_index = int(round(value))
            return True

        def read(self):
            if self.frame_index > self.last_frame:
                return False, None
            return True, np.zeros((8, 8, 3), dtype=np.uint8)

        def release(self):
            self.released = True

    def run_fake_scan(self, last_frame):
        tmp = tempfile.TemporaryDirectory()
        video = Path(tmp.name) / 'fake-video.mp4'
        video.write_bytes(b'not-decoded-media-fixture')
        cap = self.FakeCapture(last_frame)
        cues = [{'id': 'hook', 'text': 'Go', 'start_seconds': 0, 'end_seconds': 2,
                 'region': [0, 0, 8, 8], 'minimum_hold_seconds': .5}]
        with patch.object(text_entrance.shutil, 'which', return_value='stub-tesseract'), \
             patch.object(cv2, 'VideoCapture', return_value=cap), \
             patch.object(text_entrance, 'recognize', return_value=[{'text': 'Go', 'confidence': 90}]):
            try:
                report = text_entrance.scan(video, cues)
            finally:
                tmp.cleanup()
        return report, cap

    def test_empty_text_cue_matrix_is_rejected_instead_of_passing(self):
        with self.assertRaisesRegex(ValueError, 'at least one frozen text cue'):
            text_entrance.scan(Path('unused.mp4'), [])

    def test_invalid_sample_intervals_are_rejected(self):
        for interval in (0, -1, 1.5, True):
            with self.subTest(interval=interval):
                with self.assertRaisesRegex(ValueError, 'positive integer'):
                    text_entrance.scan(Path('unused.mp4'), [{'text': 'Go'}], interval)

    def test_nan_reading_hold_threshold_cannot_suppress_a_short_hold_finding(self):
        with self.assertRaisesRegex(ValueError, 'finite nonnegative number'):
            classify_samples('Go', [sample(0, 'Go')], minimum_hold_seconds=float('nan'))

    def test_nonfinite_or_negative_text_thresholds_are_rejected(self):
        for name, value in (('maximum reveal delay', float('nan')),
                            ('minimum reading hold', -0.1)):
            with self.subTest(name=name, value=value):
                kwargs = {'max_reveal_delay_seconds': 1.0, 'minimum_hold_seconds': 1.2}
                kwargs['max_reveal_delay_seconds' if name.startswith('maximum')
                       else 'minimum_hold_seconds'] = value
                with self.assertRaisesRegex(ValueError, 'finite nonnegative number'):
                    classify_samples('Go', [sample(0, 'Go')], **kwargs)

    def test_text_scan_fails_closed_when_decoder_ends_before_cue_end(self):
        # Frames 0..12 provide .5s of complete text, enough for the hold rule,
        # but the authored cue lasts to 2s and decoding then ends early.
        cap = self.FakeCapture(12)
        with tempfile.TemporaryDirectory() as directory:
            video = Path(directory) / 'fake-video.mp4'
            video.write_bytes(b'not-decoded-media-fixture')
            cues = [{'id': 'hook', 'text': 'Go', 'start_seconds': 0, 'end_seconds': 2,
                     'region': [0, 0, 8, 8], 'minimum_hold_seconds': .5}]
            with patch.object(text_entrance.shutil, 'which', return_value='stub-tesseract'), \
                 patch.object(cv2, 'VideoCapture', return_value=cap), \
                 patch.object(text_entrance, 'recognize', return_value=[{'text': 'Go', 'confidence': 90}]):
                with self.assertRaisesRegex(ValueError, 'decoder ended before required text cue end'):
                    text_entrance.scan(video, cues)
        self.assertTrue(cap.released)

    def test_text_scan_clean_control_decodes_through_cue_end(self):
        report, cap = self.run_fake_scan(60)
        self.assertEqual(report['status'], 'pass')
        self.assertEqual(report['cues'][0]['last_complete_seconds'], 2.0)
        self.assertTrue(cap.released)

    def test_repeated_word_phrase_requires_both_occurrences(self):
        expected = 'Go go now'
        complete = [sample(t, 'Go', 'go', 'now') for t in (0, .1, .2)]
        result = classify_samples(expected, complete, minimum_hold_seconds=.3)
        self.assertEqual(result['status'], 'pass')

    def test_missing_repeated_word_occurrence_is_planted_and_caught(self):
        expected = 'Go go now'
        missing_repeat = [sample(t, 'Go', 'now') for t in (0, .1, .2)]
        result = classify_samples(expected, missing_repeat,
                                  require_atomic_entrance=True, minimum_hold_seconds=.1)
        self.assertEqual(result['status'], 'fail')
        self.assertIsNone(result['first_complete_seconds'])
        self.assertEqual(result['first_partial_seconds'], 0)
        self.assertIn('partial-text-entrance', {item['gate'] for item in result['findings']})

    def test_clean_atomic_full_phrase_and_hold_pass(self):
        result = classify_samples('Great agents', [sample(t, 'Great', 'agents') for t in (0, .1, .2, .3)],
                                  require_atomic_entrance=True, minimum_hold_seconds=.3)
        self.assertEqual(result['status'], 'pass')
        self.assertAlmostEqual(result['longest_complete_hold_seconds'], .4)

    def test_ocr_typo_is_not_counted_as_a_required_word(self):
        result = classify_samples('Great agents', [sample(.3, 'Great', 'agenis.'),
                                   sample(.4, 'Great', 'agents.')],
                                  require_atomic_entrance=True, minimum_hold_seconds=.2)
        self.assertEqual(result['status'], 'fail')
        self.assertEqual(result['first_partial_seconds'], .3)
        self.assertEqual(result['first_complete_seconds'], .4)



    def test_confidence_threshold_cannot_be_lowered_below_50(self):
        with self.assertRaisesRegex(ValueError, 'between 50 and 100'):
            classify_samples('Great agents', [sample(.1, 'Great', 'agents')],
                             minimum_word_confidence=49.9)

    def test_low_confidence_exact_word_does_not_complete_cue(self):
        low = {'time_seconds': .3, 'sample_step_seconds': .1,
               'ocr_tokens': [{'text': 'Great', 'confidence': 96.0},
                              {'text': 'agents.', 'confidence': 35.3}]}
        high = {'time_seconds': .4, 'sample_step_seconds': .1,
                'ocr_tokens': [{'text': 'Great', 'confidence': 96.0},
                               {'text': 'agents.', 'confidence': 94.9}]}
        result = classify_samples('Great agents', [low, high],
                                  require_atomic_entrance=True, minimum_hold_seconds=.2)
        self.assertEqual(result['status'], 'fail')
        self.assertEqual(result['first_partial_seconds'], .3)
        self.assertEqual(result['first_complete_seconds'], .4)

    def test_planted_partial_entrance_is_caught_at_exact_time(self):
        result = classify_samples('Great agents', [sample(0), sample(.1, 'Great'),
                                   sample(.2, 'Great'), sample(.3, 'Great', 'agents')],
                                  require_atomic_entrance=True)
        self.assertEqual(result['status'], 'fail')
        finding = next(f for f in result['findings'] if f['gate'] == 'partial-text-entrance')
        self.assertEqual(finding['first_partial_seconds'], .1)

    def test_planted_short_readable_hold_is_caught(self):
        result = classify_samples('Great agents', [sample(0), sample(.1, 'Great', 'agents'),
                                   sample(.2, 'Great', 'agents'), sample(.3)],
                                  minimum_hold_seconds=.5)
        self.assertIn('visible-reading-time', {f['gate'] for f in result['findings']})


if __name__ == '__main__':
    unittest.main()
