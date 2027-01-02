// Package lpbsbatch defines the wire contract for prepared LPBS batch delivery.
package lpbsbatch

import (
	"encoding/json"
	"errors"
	"io"
)

// ReceiptMaxCostHeader carries the most the receipt service may spend before
// dispatch. The receipt still reports the measured cost in microdollars.
const ReceiptMaxCostHeader = "X-Vrooli-Max-Cost-Micros"

// StateHeader carries the state of an authenticated exact batch replay.
const StateHeader = "X-Vrooli-Batch-State"

// StatePending tells the caller the admitted batch is queued or running.
const StatePending = "pending"

const (
	PresetSynthesisFeature = "audio-tools.tts.preset"
	MaxPresetWAVBytes      = 2 << 20

	defaultReceiptJSONBytes = 1 << 20
	// JSON carries audio as base64. Reserve room for the bounded provider,
	// language, preset and delivery metadata in addition to the audio.
	presetReceiptJSONBytes = 4*((MaxPresetWAVBytes+2)/3) + (8 << 10)
)

// DecodeReceipt decodes one complete JSON receipt within the feature's wire
// budget, including trailing whitespace. Other batch features keep their
// smaller default budget.
func DecodeReceipt(body io.Reader, feature string, receipt any) error {
	bound := int64(defaultReceiptJSONBytes)
	if feature == PresetSynthesisFeature {
		bound = presetReceiptJSONBytes
	}
	limited := &io.LimitedReader{R: body, N: bound + 1}
	decoder := json.NewDecoder(limited)
	if err := decoder.Decode(receipt); err != nil {
		return err
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return errors.New("expected exactly one batch receipt")
	}
	if limited.N == 0 {
		return errors.New("batch receipt exceeds its wire limit")
	}
	return nil
}
