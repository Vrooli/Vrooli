package lpbsbatch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDeploymentPolicy(t *testing.T) {
	disabled, err := LoadDeploymentPolicy("")
	if err != nil || disabled != (DeploymentPolicy{}) {
		t.Fatalf("unset policy = %#v, %v", disabled, err)
	}
	batch := DeploymentBatchPolicy{
		Provider: "fixture-provider", Model: "fixture-v1", ReceiptOrigin: "http://127.0.0.1:9123",
		MeterVersion: "speech-units-v1", UnitsPerCredit: 8000, MaxCostMicros: 40,
		WorkTimeoutSeconds: 40, DeliveryWindowSeconds: 90,
	}
	preset := DeploymentPresetPolicy{DeploymentBatchPolicy: batch, Voices: map[string]string{
		"voice.neutral.default": "fixture-voice",
	}}
	for _, tc := range []struct {
		name   string
		policy DeploymentPolicy
	}{
		{"explicit empty", DeploymentPolicy{Version: 1}},
		{"transcription only", DeploymentPolicy{Version: 1, Transcription: &batch}},
		{"preset only", DeploymentPolicy{Version: 1, PresetSynthesis: &preset}},
		{"both", DeploymentPolicy{Version: 1, Transcription: &batch, PresetSynthesis: &preset}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.policy)
			if err != nil {
				t.Fatal(err)
			}
			loaded, err := LoadDeploymentPolicy(writeDeploymentPolicy(t, raw))
			if err != nil {
				t.Fatal(err)
			}
			output, err := json.Marshal(loaded)
			if err != nil {
				t.Fatal(err)
			}
			if string(output) != string(raw) {
				t.Fatalf("declaration changed from %s to %s", raw, output)
			}
		})
	}
}

func TestLoadDeploymentPolicyRejectsUnsafeDeclarations(t *testing.T) {
	const route = `{"provider":"fixture","model":"fixture-v1","receipt_origin":"https://speech.example.invalid","meter_version":"speech-v1","units_per_credit":8,"max_cost_micros":40,"work_timeout_seconds":40,"delivery_window_seconds":90}`
	const policy = `{"version":1,"transcription":` + route + `}`
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"unsupported version", `{"version":2}`},
		{"more than one declaration", policy + `{"version":1}`},
		{"unknown top-level property", `{"version":1,"hosted":true}`},
		{"embedded credential", strings.Replace(policy, `"meter_version":`, `"api_key":"fixture-secret","meter_version":`, 1)},
		{"provider URL credential", strings.Replace(policy, "://speech", "://fixture:fixture-secret@speech", 1)},
		{"non-loopback HTTP", strings.Replace(policy, "https:", "http:", 1)},
		{"provider URL path", strings.Replace(policy, ".invalid", ".invalid/supplier", 1)},
		{"provider URL query", strings.Replace(policy, ".invalid", ".invalid?", 1)},
		{"provider URL fragment", strings.Replace(policy, ".invalid", ".invalid#", 1)},
		{"zero cost", strings.Replace(policy, `"max_cost_micros":40`, `"max_cost_micros":0`, 1)},
		{"zero meter", strings.Replace(policy, `"units_per_credit":8`, `"units_per_credit":0`, 1)},
		{"no delivery slack", strings.Replace(policy, `"delivery_window_seconds":90`, `"delivery_window_seconds":40`, 1)},
		{"excessive retention", strings.Replace(policy, `"delivery_window_seconds":90`, `"delivery_window_seconds":540`, 1)},
		{"no preset voices", `{"version":1,"preset_synthesis":` + route + `}`},
		{"invalid voice mapping", `{"version":1,"preset_synthesis":` + strings.TrimSuffix(route, "}") + `,"voices":{"supplied":"fixture-voice"}}}`},
		{"oversized file", policy + strings.Repeat(" ", maxDeploymentPolicyBytes)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			loaded, err := LoadDeploymentPolicy(writeDeploymentPolicy(t, []byte(tc.raw)))
			if err == nil || loaded != (DeploymentPolicy{}) {
				t.Fatalf("invalid policy = %#v, %v", loaded, err)
			}
			if strings.Contains(err.Error(), "fixture-secret") {
				t.Fatal("configuration error exposed a secret")
			}
		})
	}
	if _, err := LoadDeploymentPolicy(t.TempDir()); err == nil {
		t.Fatal("accepted a directory as policy")
	}
}

func writeDeploymentPolicy(t *testing.T, raw []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hosted-speech.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
