package lpbsbatch

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodePresetReceiptFitsExistingWAVLimit(t *testing.T) {
	type receipt struct {
		Audio []byte `json:"audio"`
	}
	wire, err := json.Marshal(receipt{Audio: make([]byte, MaxPresetWAVBytes)})
	if err != nil {
		t.Fatal(err)
	}
	var output receipt
	if err := DecodeReceipt(bytes.NewReader(wire), PresetSynthesisFeature, &output); err != nil || len(output.Audio) != MaxPresetWAVBytes {
		t.Fatalf("decode maximum WAV: %v, got %d bytes", err, len(output.Audio))
	}
	if err := DecodeReceipt(bytes.NewReader(wire), "audio-tools.stt", &output); err == nil {
		t.Fatal("non-synthesis receipt unexpectedly used the larger wire budget")
	}
}

func TestDecodeReceiptRejectsTrailingValueAndWireOverflow(t *testing.T) {
	exact := "{}" + strings.Repeat(" ", presetReceiptJSONBytes-2)
	for _, test := range []struct {
		name, body string
		wantError  bool
	}{
		{name: "exact limit", body: exact},
		{name: "limit hides trailing value", body: exact + "{}", wantError: true},
		{name: "one byte over limit", body: exact + " ", wantError: true},
		{name: "multiple values", body: "{} {}", wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output map[string]any
			err := DecodeReceipt(strings.NewReader(test.body), PresetSynthesisFeature, &output)
			if (err != nil) != test.wantError {
				t.Fatalf("decode receipt error = %v, want error %t", err, test.wantError)
			}
		})
	}
}
