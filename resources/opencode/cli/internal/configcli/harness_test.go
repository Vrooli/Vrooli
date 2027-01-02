package configcli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"
)

func TestLocalModelAdmitterWarnsAndEnforcesMeasuredRegression(t *testing.T) {
	contract, err := harnesscontract.Load("")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	probePath := filepath.Join(dir, "evidence.json")
	probes := map[string]harnesscontract.ProbeResult{}
	for _, id := range contract.RequiredProbes() {
		probes[id] = harnesscontract.ProbeResult{Pass: true}
	}
	probeEvidence := &harnesscontract.Evidence{
		SchemaVersion: harnesscontract.SchemaVersion,
		Models:        map[string]harnesscontract.ModelEvidence{},
	}
	probeEvidence.Record(contract.ProbeSuite.Version, "gemma:12b", harnesscontract.ModelEvidence{
		Harness: contract.Harness.ID, ObservedAt: time.Now().UTC(), Probes: probes,
	})
	probeData, _ := json.Marshal(probeEvidence)
	if err := os.WriteFile(probePath, probeData, 0o600); err != nil {
		t.Fatal(err)
	}
	measurementPath := filepath.Join(dir, "measurements.json")
	measurement := harnesscontract.MeasurementEvidence{
		SchemaVersion: harnesscontract.SchemaVersion,
		Harness:       contract.Harness.ID,
		GeneratedAt:   time.Now().UTC(),
		Models: map[string]harnesscontract.ModelMeasurement{
			"ollama/gemma:12b": {
				Model: "ollama/gemma:12b", Turns: 100, Judged: true, Pass: false,
				EmptyCompletionRate: 0.3,
			},
		},
	}
	if err := harnesscontract.WriteMeasurementEvidence(measurementPath, measurement); err != nil {
		t.Fatal(err)
	}
	t.Setenv(harnesscontract.EvidenceConfigEnv, probePath)
	t.Setenv(harnesscontract.MeasurementConfigEnv, measurementPath)

	var logged string
	admit := localModelAdmitter(os.Getenv, func(format string, args ...any) {
		logged = fmt.Sprintf(format, args...)
	})
	if ok, reason := admit("gemma:12b"); !ok {
		t.Fatalf("warn mode should admit: %s", reason)
	}
	if !strings.Contains(logged, "measured") {
		t.Fatalf("expected a measurement warning, got %q", logged)
	}

	contractPath := filepath.Join(dir, "contract.json")
	var document map[string]any
	if err := json.Unmarshal(harnesscontract.Embedded(), &document); err != nil {
		t.Fatal(err)
	}
	document["admission"].(map[string]any)["measurement_mode"] = "enforce"
	data, _ := json.Marshal(document)
	if err := os.WriteFile(contractPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(harnesscontract.ContractConfigEnv, contractPath)
	enforce := localModelAdmitter(os.Getenv, nil)
	ok, reason := enforce("gemma:12b")
	if ok || !strings.Contains(reason, "measured regression") {
		t.Fatalf("enforce mode = %t %q", ok, reason)
	}
}
