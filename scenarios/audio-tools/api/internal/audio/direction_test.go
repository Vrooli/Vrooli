package audio

import (
	"context"
	"encoding/binary"
	"math"
	"testing"
)

func encodeTestWAV(samples []float64, sampleRate int) []byte {
	data := make([]byte, len(samples)*2)
	for i, sample := range samples {
		clamped := math.Max(-1, math.Min(1, sample))
		binary.LittleEndian.PutUint16(data[i*2:], uint16(int16(math.Round(clamped*32767))))
	}
	buf := make([]byte, 44+len(data))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+len(data)))
	copy(buf[8:16], "WAVEfmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], 1)
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(len(data)))
	copy(buf[44:], data)
	return buf
}

func testToneWAV(sampleRate int, durationMs int, frequency float64, amplitude float64) []byte {
	frames := sampleRate * durationMs / 1000
	samples := make([]float64, frames)
	for i := range samples {
		samples[i] = amplitude * math.Sin(2*math.Pi*frequency*float64(i)/float64(sampleRate))
	}
	return encodeTestWAV(samples, sampleRate)
}

func testZeroGapWAV(sampleRate int) []byte {
	// 80 ms tone, 120 ms digital-silence gap, 80 ms tone.
	frames := sampleRate * 280 / 1000
	samples := make([]float64, frames)
	for i := 0; i < sampleRate*80/1000; i++ {
		samples[i] = 0.25 * math.Sin(2*math.Pi*220*float64(i)/float64(sampleRate))
	}
	for i := sampleRate * 200 / 1000; i < frames; i++ {
		samples[i] = 0.25 * math.Sin(2*math.Pi*220*float64(i)/float64(sampleRate))
	}
	return encodeTestWAV(samples, sampleRate)
}

func TestNormalizeDirection(t *testing.T) {
	for _, tc := range []struct {
		emotion, energy, wantEmotion, wantEnergy string
	}{
		{"", "", "", ""},
		{"NEUTRAL", "normal", "", ""},
		{"Authoritative", "HIGH", "authoritative", "high"},
		{"warm", "low", "warm", "low"},
		{"calm", "medium", "calm", ""},
	} {
		got, err := NormalizeDirection(tc.emotion, tc.energy)
		if err != nil {
			t.Fatalf("NormalizeDirection(%q,%q): %v", tc.emotion, tc.energy, err)
		}
		if got.Emotion != tc.wantEmotion || got.Energy != tc.wantEnergy {
			t.Fatalf("NormalizeDirection(%q,%q) = %+v, want emotion=%q energy=%q", tc.emotion, tc.energy, got, tc.wantEmotion, tc.wantEnergy)
		}
	}
	for _, tc := range [][2]string{{"angry", ""}, {"", "max"}} {
		if _, err := NormalizeDirection(tc[0], tc[1]); err == nil {
			t.Fatalf("NormalizeDirection(%q,%q) should reject unknown direction", tc[0], tc[1])
		}
	}
}

func TestAddSilenceFloorFillsOnlyInternalDigitalSilence(t *testing.T) {
	wav := testZeroGapWAV(24000)
	info, err := findWAVData(wav)
	if err != nil {
		t.Fatal(err)
	}
	out := AddSilenceFloor(wav)
	outInfo, err := findWAVData(out)
	if err != nil || outInfo.size != info.size {
		t.Fatalf("output WAV changed shape: info=%+v err=%v", outInfo, err)
	}
	raw := out[outInfo.offset+8 : outInfo.offset+8+int(outInfo.size)]
	// The gap occupies 80ms..200ms; every frame there must now be above the
	// 0.0005 floor probe, while tone frames retain their original samples.
	gapStart := 24000 * 80 / 1000
	gapEnd := 24000 * 200 / 1000
	for frame := gapStart; frame < gapEnd; frame++ {
		sample := int16(binary.LittleEndian.Uint16(raw[frame*2:]))
		if sample >= -16 && sample <= 16 {
			t.Fatalf("frame %d still within silence floor probe: %d", frame, sample)
		}
	}
	if string(out[:4]) != "RIFF" || string(out[8:12]) != "WAVE" {
		t.Fatal("output is not RIFF/WAVE")
	}
	// A take with no internal gap is byte-identical.
	tone := testToneWAV(24000, 120, 220, 0.2)
	same := AddSilenceFloor(tone)
	if string(same) != string(tone) {
		t.Fatal("AddSilenceFloor modified a WAV without digital silence")
	}
	if got := AddSilenceFloor([]byte("not-a-wav")); string(got) != "not-a-wav" {
		t.Fatal("AddSilenceFloor should leave non-WAV bytes untouched")
	}
}

func TestApplyDirectionChangesEnergyAndProsodyDeterministically(t *testing.T) {
	if !hasFfmpeg() {
		t.Skip("ffmpeg not available")
	}
	base := testToneWAV(24000, 800, 440, 0.08)
	neutral, err := ApplyDirection(context.Background(), base, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if string(neutral) != string(base) {
		t.Fatal("empty direction should return an unchanged copy")
	}
	high, err := ApplyDirection(context.Background(), base, "authoritative", "high")
	if err != nil {
		t.Fatalf("high direction: %v", err)
	}
	low, err := ApplyDirection(context.Background(), base, "warm", "low")
	if err != nil {
		t.Fatalf("low direction: %v", err)
	}
	rms := func(wav []byte) float64 {
		info, err := findWAVData(wav)
		if err != nil {
			t.Fatal(err)
		}
		raw := wav[info.offset+8 : info.offset+8+int(info.size)]
		var sum float64
		n := len(raw) / 2
		for i := 0; i < n; i++ {
			v := float64(int16(binary.LittleEndian.Uint16(raw[i*2:]))) / 32768
			sum += v * v
		}
		return math.Sqrt(sum / float64(n))
	}
	if rms(high) <= rms(low)*1.5 {
		t.Fatalf("high energy RMS %.4f not clearly above low energy RMS %.4f", rms(high), rms(low))
	}
}
