package wiring

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-manager/internal/usageattribution"
	"github.com/vrooli/api-core/memoryclient"
)

type recordedObservations []memoryclient.Observation

func (r *recordedObservations) Remember(_ context.Context, observation memoryclient.Observation) (string, error) {
	*r = append(*r, observation)
	return "mem-1", nil
}

func TestFrictionReportRemembersEvidenceWithStableReplayKey(t *testing.T) {
	observations := &recordedObservations{}
	filer := frictionBugFiler{client: observations}
	report := usageattribution.FrictionBug{Fingerprint: "fp1", Title: "tool friction (failure): vrooli", Owner: "vrooli", Actual: "it failed.", Description: "evidence", Repro: []string{"run it"}, RunIDs: []string{"run-a", "run-b"}, Context: map[string]string{"owner": "vrooli"}}
	for range 2 {
		if id, err := filer.FileFrictionBug(context.Background(), report); err != nil || id != "mem-1" {
			t.Fatalf("file = %q, %v", id, err)
		}
	}
	got := (*observations)[0]
	if got.RequestKey != "agent-manager/friction/fp1" || got.RequestKey != (*observations)[1].RequestKey || got.RoutingHint != "defect" ||
		!strings.Contains(got.Text, report.Title) || !strings.Contains(got.Text, report.Actual) || !strings.Contains(got.Evidence, `"owner":"vrooli"`) ||
		!strings.Contains(got.Evidence, report.Repro[0]) {
		t.Fatalf("observation = %+v", got)
	}
	var evidence struct {
		Owner              string                `json:"owner"`
		EvidenceRefs       []frictionEvidenceRef `json:"evidence_refs"`
		SourceVerification []frictionSourceCheck `json:"source_verification"`
	}
	if err := json.Unmarshal([]byte(got.Evidence), &evidence); err != nil {
		t.Fatalf("decode evidence: %v", err)
	}
	if evidence.Owner != "vrooli" || len(evidence.EvidenceRefs) != 2 || len(evidence.SourceVerification) != 2 ||
		evidence.EvidenceRefs[0] != (frictionEvidenceRef{Kind: "agent-manager-run", ID: "run-a"}) ||
		evidence.EvidenceRefs[1] != (frictionEvidenceRef{Kind: "agent-manager-run", ID: "run-b"}) ||
		evidence.SourceVerification[0] != (frictionSourceCheck{RunID: "run-a", Command: "agent-manager run report run-a --facts"}) ||
		evidence.SourceVerification[1] != (frictionSourceCheck{RunID: "run-b", Command: "agent-manager run report run-b --facts"}) {
		t.Fatalf("evidence does not preserve exact source runs and owner verification path: %+v", evidence)
	}
}

// API ports map to the scenario serving them from the control plane's process
// registry; a UI port or an unknown port names no one.
func TestReadPortRegistryNamesTheServingScenario(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VROOLI_HOME", home)
	dir := home + "/processes/scenarios/agent-manager"
	if err := mkdirWrite(dir+"/start-api.json", `{"scenario":"agent-manager","port":18800,"port_key":"API_PORT"}`); err != nil {
		t.Fatal(err)
	}
	if err := mkdirWrite(dir+"/start-ui.json", `{"scenario":"agent-manager","port":35000,"port_key":"UI_PORT"}`); err != nil {
		t.Fatal(err)
	}
	owners := processPortOwners()
	if owners(18800) != "agent-manager" || owners(35000) != "" || owners(1) != "" {
		t.Fatalf("owners: api=%q ui=%q unknown=%q", owners(18800), owners(35000), owners(1))
	}
}

func mkdirWrite(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
