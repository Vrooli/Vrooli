package configcli

import (
	"os"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"
)

// localModelAdmitter builds the capability gate used by `config ensure`. The
// contract and the durable evidence record are the authority: a local model
// without a complete, fresh probe suite is not exposed to OpenCode's agent
// selection, even when policy names it. Absence of evidence fails closed.
func localModelAdmitter(getenv func(string) string) func(model string) (bool, string) {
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
	return func(model string) (bool, string) {
		decision := contract.Admit(harnesscontract.Requirement{
			Role:         "code.local",
			Model:        model,
			Capabilities: []string{contract.Admission.ToolCapability},
		}, evidence.EvidenceFor(model), time.Now().UTC())
		return decision.Admitted, decision.Reason
	}
}
