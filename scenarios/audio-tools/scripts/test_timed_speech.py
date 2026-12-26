import struct
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import timed_speech


class TimedSpeechFloorTest(unittest.TestCase):
    def test_timeline_floor_fills_internal_digital_silence_only(self):
        rate = 24000
        frames = rate // 2
        # 100 ms tone, 200 ms exact silence, 200 ms tone.
        samples = [1000] * (rate // 10) + [0] * (rate // 5) + [1000] * (rate // 5)
        data = bytearray()
        for value in samples:
            data.extend(struct.pack("<h", value))
        filled = timed_speech.apply_silence_floor_pcm(data, rate)
        gap_start = rate // 10
        gap_end = gap_start + rate // 5
        self.assertGreater(filled, (gap_end - gap_start) // 2)
        self.assertEqual(struct.unpack_from("<h", data, 0)[0], 1000)
        gap_values = [struct.unpack_from("<h", data, i * 2)[0] for i in range(gap_start, gap_end)]
        self.assertTrue(all(abs(v) == 26 for v in gap_values))
        self.assertEqual(timed_speech.apply_silence_floor_pcm(data, rate), 0)

    def test_timeline_floor_leaves_non_wav_free_deterministic_bytes(self):
        rate = 24000
        raw = bytearray(b"\x00\x00" * rate)
        first = timed_speech.apply_silence_floor_pcm(raw, rate)
        self.assertEqual(first, 0)


if __name__ == "__main__":
    unittest.main()
