package configcli

import (
	"os"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"
)

// LocalModelAdmitter answers whether a local model may do an agent's work here.
func LocalModelAdmitter() func(model string) (bool, string) { return localModelAdmitter(nil, nil) }

// localModelAdmitter builds the capability gate used by `config ensure`. The
// contract is the single authority: it joins the deterministic probe gate, the
// model's durable production measurement, and the declared measurement mode.
// Projection must not reimplement that rule, or a model could be admitted by
// one caller and refused by another.
func localModelAdmitter(getenv func(string) string, logf func(string, ...any)) func(model string) (bool, string) {
	contract, err := harnesscontract.Load("")
	if err != nil {
		return func(string) (bool, string) {
			return false, "harness contract unavailable: " + err.Error()
		}
	}
	evidencePath := harnesscontract.EvidencePath(getenv)
	var evidence *harnesscontract.Evidence
	if evidencePath != "" {
		if loaded, loadErr := harnesscontract.LoadEvidence(evidencePath); loadErr == nil {
			evidence = loaded
		} else if !os.IsNotExist(loadErr) {
			return func(string) (bool, string) {
				return false, "harness evidence is unreadable at " + evidencePath + ": " + loadErr.Error()
			}
		}
	}
	measurementPath := harnesscontract.MeasurementPath(getenv)
	var measurements *harnesscontract.MeasurementEvidence
	if measurementPath != "" {
		if loaded, loadErr := harnesscontract.LoadMeasurementEvidence(measurementPath); loadErr == nil {
			measurements = loaded
		} else if !os.IsNotExist(loadErr) && logf != nil {
			logf("WARNING: harness measurement evidence is unreadable at %s: %v", measurementPath, loadErr)
		}
	}
	return func(model string) (bool, string) {
		measurement, _ := measurements.ModelFor(model)
		decision := contract.AdmitMeasured(harnesscontract.Requirement{
			Role:         "code.local",
			Model:        model,
			Capabilities: []string{contract.Admission.ToolCapability},
		}, evidence.EvidenceFor(model), measurement, time.Now().UTC())
		if decision.Warning != "" && logf != nil {
			logf("WARNING: local model %q is probe-admitted but %s", model, decision.Warning)
		}
		return decision.Admitted, decision.Reason
	}
}
