import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from unittest.mock import patch

import numpy as np

import frame_flicker
from frame_flicker import DEFAULT_RETURN_TOLERANCE, detect_frames, detect_repeated_flicker, group_repeated_windows


class FrameFlickerTests(unittest.TestCase):
    def base(self, n=6):
        return [np.zeros((96, 128), dtype=np.uint8) for _ in range(n)]

    def test_clean_static_control_passes(self):
        self.assertEqual(detect_frames(self.base(), 30), [])

    def test_transient_scanner_fails_closed_when_decode_is_too_short(self):
        with self.assertRaisesRegex(ValueError, 'at least three decoded frames'):
            detect_frames(self.base(2), 30)

    def test_transient_scanner_clean_control_has_three_frames(self):
        self.assertEqual(detect_frames(self.base(3), 30), [])

    def test_nan_area_threshold_cannot_suppress_a_planted_transient(self):
        frames = self.base()
        frames[2][20:48, 30:70] = 240
        with self.assertRaisesRegex(ValueError, 'minimum area fraction must be finite'):
            detect_frames(frames, 30, min_area=float('nan'))

    def test_nonfinite_flow_threshold_cannot_suppress_a_planted_transient(self):
        frames = self.base()
        frames[2][20:48, 30:70] = 240
        with self.assertRaisesRegex(ValueError, 'maximum static flow must be finite'):
            detect_frames(frames, 30, max_static_flow=float('nan'))

    def test_cli_uses_the_shared_return_tolerance_default(self):
        self.assertEqual(DEFAULT_RETURN_TOLERANCE, 7)
        with tempfile.TemporaryDirectory() as directory:
            video = Path(directory) / 'export.mp4'
            video.write_bytes(b'fixture exact export bytes')
            output = Path(directory) / 'receipt.json'
            argv = ['frame_flicker.py', str(video), '--out', str(output)]
            with patch.object(sys, 'argv', argv), \
                 patch.object(frame_flicker, 'scan_video', return_value=(30, [])) as scan, \
                 redirect_stdout(StringIO()):
                status = frame_flicker.main()
            self.assertEqual(status, 0)
            self.assertEqual(scan.call_args.kwargs['return_tolerance'], DEFAULT_RETURN_TOLERANCE)

    def test_single_frame_local_flash_is_caught_with_timestamp(self):
        frames = self.base()
        frames[2][20:48, 30:70] = 240
        hits = detect_frames(frames, 30)
        self.assertEqual([h['frame'] for h in hits], [2])
        self.assertAlmostEqual(hits[0]['timestamp_seconds'], 2 / 30, places=5)

    def test_sustained_change_is_not_mislabeled_as_flash(self):
        frames = self.base()
        for frame in frames[2:]:
            frame[20:48, 30:70] = 240
        self.assertEqual(detect_frames(frames, 30), [])

    def test_smooth_motion_is_not_mislabeled_as_flash(self):
        frames = []
        for x in range(6):
            frame = np.zeros((96, 128), dtype=np.uint8)
            frame[20:48, 20 + x:60 + x] = 240
            frames.append(frame)
        self.assertEqual(detect_frames(frames, 30), [])

    def test_cut_is_not_mislabeled_as_flash(self):
        frames = self.base()
        for frame in frames[2:]:
            frame[:] = 240
        self.assertEqual(detect_frames(frames, 30), [])


    def test_repeated_static_clean_control_passes(self):
        self.assertEqual(detect_repeated_flicker(self.base(36), 30), [])

    def test_repeated_scanner_fails_closed_without_a_complete_window(self):
        with self.assertRaisesRegex(ValueError, '31 decoded frames'):
            detect_repeated_flicker(self.base(30), 30)

    def test_repeated_scanner_clean_control_has_a_complete_window(self):
        self.assertEqual(detect_repeated_flicker(self.base(31), 30), [])

    def test_nan_area_threshold_cannot_suppress_planted_repeated_flicker(self):
        frames = []
        for index in range(36):
            frame = np.zeros((96, 128), dtype=np.uint8)
            if index % 6 in (2, 3):
                frame[20:52, 30:70] = 240
            frames.append(frame)
        with self.assertRaisesRegex(ValueError, 'minimum area fraction must be finite'):
            detect_repeated_flicker(frames, 30, min_area=float('nan'))

    def test_nonfinite_flow_threshold_is_rejected_for_repeated_scan(self):
        with self.assertRaisesRegex(ValueError, 'maximum static flow must be finite'):
            detect_repeated_flicker(self.base(36), 30, max_static_flow=float('nan'))

    def test_repeated_stationary_flash_is_caught(self):
        frames = []
        for index in range(36):
            frame = np.zeros((96, 128), dtype=np.uint8)
            if index % 6 in (2, 3):
                frame[20:52, 30:70] = 240
            frames.append(frame)
        hits = detect_repeated_flicker(frames, 30)
        self.assertTrue(hits)
        self.assertGreaterEqual(hits[-1]['max_transitions_in_window'], 4)
        events = group_repeated_windows(hits, 30)
        self.assertEqual(events[0]['first_frame'], hits[0]['first_frame'])
        self.assertEqual(events[-1]['last_frame'], hits[-1]['last_frame'])


    def test_overlapping_flicker_windows_merge_to_one_timed_event(self):
        windows = [
            {'first_frame': 0, 'last_frame': 30, 'start_seconds': 0.0, 'end_seconds': 1.0, 'max_transitions_in_window': 8, 'flicker_pixels': 500},
            {'first_frame': 15, 'last_frame': 45, 'start_seconds': .5, 'end_seconds': 1.5, 'max_transitions_in_window': 10, 'flicker_pixels': 700},
            {'first_frame': 45, 'last_frame': 75, 'start_seconds': 1.5, 'end_seconds': 2.5, 'max_transitions_in_window': 8, 'flicker_pixels': 600},
        ]
        grouped = group_repeated_windows(windows, 30)
        self.assertEqual(len(grouped), 1)
        self.assertEqual(grouped[0]['window_count'], 3)
        self.assertEqual(grouped[0]['max_transitions_in_window'], 10)
        self.assertEqual((grouped[0]['first_frame'], grouped[0]['last_frame']), (0, 75))

    def test_single_frame_flash_does_not_pass_repeated_flicker_gate(self):
        frames = self.base(36)
        frames[15][20:48, 30:70] = 240
        self.assertEqual(detect_repeated_flicker(frames, 30), [])

    def test_smooth_motion_does_not_pass_repeated_flicker_gate(self):
        frames = []
        for x in range(36):
            frame = np.zeros((96, 128), dtype=np.uint8)
            frame[20:48, 20 + x % 40:60 + x % 40] = 240
            frames.append(frame)
        self.assertEqual(detect_repeated_flicker(frames, 30), [])

    def test_dimension_change_fails_closed(self):
        frames = self.base()
        frames[3] = np.zeros((90, 128), dtype=np.uint8)
        with self.assertRaisesRegex(ValueError, 'dimensions changed'):
            detect_frames(frames, 30)


if __name__ == '__main__':
    unittest.main()
