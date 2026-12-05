package lpbsbatch

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSpeechRequestUsesWholeSamplesAndUnicodeScalars(t *testing.T) {
	stt := TranscriptionInput{Format: PCM16Format, SampleRateHz: TranscriptionRate, Audio: make([]byte, MaxTranscriptionPCMBytes)}
	raw, err := json.Marshal(stt)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeTranscriptionInput(raw)
	if err != nil {
		t.Fatal(err)
	}
	if units, err := decoded.Units(); err != nil || units != 480000 {
		t.Fatalf("maximum PCM window = %d samples, %v", units, err)
	}
	for _, n := range []int{0, 3, MaxTranscriptionPCMBytes + 2} {
		stt.Audio = make([]byte, n)
		if _, err := stt.Units(); err == nil {
			t.Fatalf("accepted %d PCM bytes", n)
		}
	}

	tts := PresetSynthesisInput{
		Text: strings.Repeat("𐀀", MaxPresetTextUnits), Voice: "owner-qualified",
		Format: PresetWAVFormat, Speed: 1,
	}
	if units, err := tts.Units(); err != nil || units != MaxPresetTextUnits {
		t.Fatalf("maximum synthesis request = %d scalars, %v", units, err)
	}
	tts.Text += "é"
	if _, err := tts.Units(); err == nil {
		t.Fatal("accepted one scalar over the limit")
	}
}

func TestDecodeSpeechInputRejectsAmbiguousAndOversizedWireBodies(t *testing.T) {
	for _, raw := range []string{
		`{"extra":true}`,
		`{"text":"first"} {"text":"second"}`,
		string([]byte{0xff}),
		strings.Repeat(" ", MaxLPBSRequestBytes+1),
	} {
		if _, err := DecodePresetSynthesisInput([]byte(raw)); err == nil {
			t.Fatalf("decoded invalid body of %d bytes", len(raw))
		}
	}
}
