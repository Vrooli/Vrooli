package voicepcm

import (
	"encoding/binary"
	"errors"
	"math"
	"testing"
)

func synthWAV(sampleRate, channels int, durationSec float64, amplitude float64, silentFromSec float64) []byte {
	frames := int(float64(sampleRate) * durationSec)
	dataLen := frames * channels * 2
	buf := make([]byte, 44+dataLen)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataLen))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*channels*2))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(channels*2))
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataLen))
	off := 44
	silentAt := int(silentFromSec * float64(sampleRate))
	for i := 0; i < frames; i++ {
		v := 0.0
		if i < silentAt || silentFromSec == 0 {
			v = amplitude * math.Sin(2*math.Pi*220*float64(i)/float64(sampleRate))
		}
		sample := int16(math.Round(v * 32767))
		for c := 0; c < channels; c++ {
			binary.LittleEndian.PutUint16(buf[off:off+2], uint16(sample))
			off += 2
		}
	}
	return buf
}

func TestValidateSourceWAVAcceptsSmallActiveSample(t *testing.T) {
	wav := synthWAV(24000, 1, 4.0, 0.2, 0)
	stats, err := ValidateSourceWAV(wav)
	if err != nil {
		t.Fatalf("valid sample rejected: %v", err)
	}
	if stats.DurationMs < 3990 || stats.DurationMs > 4010 || stats.ActiveMs < 3900 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	// Stereo is admitted and downmixed for measurement.
	if _, err := ValidateSourceWAV(synthWAV(16000, 2, 4.0, 0.2, 0)); err != nil {
		t.Fatalf("stereo sample rejected: %v", err)
	}
}

func TestValidateSourceWAVEnforcesSmallSampleGuard(t *testing.T) {
	if _, err := ValidateSourceWAV(synthWAV(16000, 1, 2.0, 0.2, 0)); !errors.Is(err, ErrSampleTooShort) {
		t.Fatalf("short sample err = %v", err)
	}
	if _, err := ValidateSourceWAV(synthWAV(16000, 1, 16.0, 0.2, 0)); !errors.Is(err, ErrSampleTooLong) {
		t.Fatalf("long sample err = %v", err)
	}
	// Mostly silence: only 1s active out of 5s.
	if _, err := ValidateSourceWAV(synthWAV(16000, 1, 5.0, 0.2, 1.0)); !errors.Is(err, ErrSampleInsufficientVoice) {
		t.Fatalf("mostly silent err = %v", err)
	}
	// Quiet below the activity floor.
	if _, err := ValidateSourceWAV(synthWAV(16000, 1, 4.0, 0.003, 0)); !errors.Is(err, ErrSampleInsufficientVoice) {
		t.Fatalf("quiet sample err = %v", err)
	}
}

func TestValidateSourceWAVRejectsNonPCM(t *testing.T) {
	wav := synthWAV(16000, 1, 4.0, 0.2, 0)
	binary.LittleEndian.PutUint16(wav[34:36], 8) // 8-bit
	if _, err := ValidateSourceWAV(wav); !errors.Is(err, ErrAudioInvalid) {
		t.Fatalf("8-bit err = %v", err)
	}
	if _, err := ValidateSourceWAV([]byte("not a wav")); !errors.Is(err, ErrAudioInvalid) {
		t.Fatalf("garbage err = %v", err)
	}
}

func TestValidateText(t *testing.T) {
	if err := ValidateText("   ", 10); !errors.Is(err, ErrTextInvalid) {
		t.Fatalf("blank err = %v", err)
	}
	if err := ValidateText("hello", 5); err != nil {
		t.Fatalf("valid text rejected: %v", err)
	}
	if err := ValidateText("hello!", 5); !errors.Is(err, ErrTextInvalid) {
		t.Fatalf("long err = %v", err)
	}
}

func TestConditionCloneWAVRemovesDigitalSilenceRuns(t *testing.T) {
	sr := 24000
	// One second of tone with a 100 ms digital-zero gap inside it.
	samples := make([]float64, sr)
	for i := range samples {
		samples[i] = 0.2 * math.Sin(2*math.Pi*220*float64(i)/float64(sr))
	}
	for i := sr / 3; i < sr/3+sr/10; i++ {
		samples[i] = 0
	}
	wav := encodeMonoPCM16WAV(samples, sr)
	out, err := ConditionCloneWAV(wav)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodePCM16WAV(out, MaxOutputBytes)
	if err != nil {
		t.Fatal(err)
	}
	// No internal run of >= 20 ms below the 5e-4 dropout floor remains.
	run := 0
	maxRun := 0
	for _, v := range decoded.Samples {
		if math.Abs(v) < 0.0005 {
			run++
			if run > maxRun {
				maxRun = run
			}
		} else {
			run = 0
		}
	}
	if maxRun >= int(0.02*float64(sr)) {
		t.Fatalf("longest near-zero run = %d samples", maxRun)
	}
	// Conditioning is deterministic and leaves the duration unchanged.
	out2, _ := ConditionCloneWAV(wav)
	if string(out2) != string(out) {
		t.Fatal("conditioning not deterministic")
	}
	if len(decoded.Samples) != len(samples) {
		t.Fatalf("duration changed: %d vs %d", len(decoded.Samples), len(samples))
	}
}
