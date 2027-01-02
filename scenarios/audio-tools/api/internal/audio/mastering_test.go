package audio

import (
	"encoding/binary"
	"math"
	"testing"
)

func wavSamples16(t *testing.T, wav []byte) ([]int16, int) {
	t.Helper()
	info, err := findWAVData(wav)
	if err != nil {
		t.Fatalf("findWAVData: %v", err)
	}
	start := info.offset + 8
	frames := int(info.size) / int(info.blockAlign)
	channels := int(info.blockAlign) / 2
	out := make([]int16, 0, frames*channels)
	for i := 0; i < frames; i++ {
		for c := 0; c < channels; c++ {
			offset := start + i*int(info.blockAlign) + c*2
			out = append(out, int16(binary.LittleEndian.Uint16(wav[offset:])))
		}
	}
	return out, frames * channels
}

func rmsOfWAV(t *testing.T, wav []byte) float64 {
	t.Helper()
	samples, n := wavSamples16(t, wav)
	if n == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		v := float64(s)
		sum += v * v
	}
	return math.Sqrt(sum / float64(n))
}

func TestMasterSpeechWAVAttenuatesHighFrequencyAndKeepsSpeechBand(t *testing.T) {
	const rate = 24000
	low := testToneWAV(rate, 500, 3000, 0.5)
	high := testToneWAV(rate, 500, 9000, 0.5)
	lowRatio := rmsOfWAV(t, MasterSpeechWAV(low)) / rmsOfWAV(t, low)
	highRatio := rmsOfWAV(t, MasterSpeechWAV(high)) / rmsOfWAV(t, high)
	if lowRatio < 0.9 || lowRatio > 1.15 {
		t.Fatalf("3 kHz speech-band tone changed too much through mastering: ratio %.3f", lowRatio)
	}
	if highRatio > 0.45 {
		t.Fatalf("9 kHz tone was not attenuated enough by mastering: ratio %.3f", highRatio)
	}
}

func TestMasterSpeechWAVFillsDigitalSilenceGaps(t *testing.T) {
	wav := testZeroGapWAV(24000)
	out := MasterSpeechWAV(wav)
	samples, _ := wavSamples16(t, out)
	// 80 ms tone, 120 ms gap, 80 ms tone at 24 kHz.
	gapStart := 24000 * 80 / 1000
	gapEnd := 24000 * 200 / 1000
	nonzero := 0
	for _, s := range samples[gapStart:gapEnd] {
		if s != 0 {
			nonzero++
		}
	}
	if nonzero < (gapEnd-gapStart)/2 {
		t.Fatalf("expected the digital-silence gap to be filled by the floor, got %d nonzero frames", nonzero)
	}
}

func TestMasterSpeechWAVIsDeterministicAndLeavesNonWAVUntouched(t *testing.T) {
	for _, input := range [][]byte{[]byte("not-a-wav"), {}} {
		if got := MasterSpeechWAV(input); string(got) != string(input) {
			t.Fatalf("MasterSpeechWAV modified non-WAV input")
		}
	}
	wav := testToneWAV(24000, 200, 440, 0.4)
	first := MasterSpeechWAV(wav)
	second := MasterSpeechWAV(wav)
	if string(first) != string(second) {
		t.Fatalf("MasterSpeechWAV is not deterministic")
	}
}
