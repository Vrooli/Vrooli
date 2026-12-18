package policy

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

func TestReplayCommandProjectsOptionalAndRuleDispositionsAndRollback(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	run := fixtureRun()
	run.PlannedPhases = append(run.PlannedPhases, "experience")
	run.Phases = append(run.Phases, &runspb.PhaseInfo{Name: "experience", Status: "passed", DurationSeconds: 7})
	run.DescriptorSnapshot.Phases = append(run.DescriptorSnapshot.Phases, &runspb.RunPhaseDescriptor{
		Phase: "experience", Policy: &runspb.PhaseDescriptorPolicy{Selection: "explicit_only", ProviderReadiness: "best_effort", ProviderLifecycle: "start_if_needed", Freshness: "require_live_contract", ResultGating: "advisory", Unavailable: "advisory"},
	})
	artifactBody := `{"scenario":"web-console","runId":"run-142","phases":[{"name":"unit","findings":[]},{"name":"performance","findings":[{"code":"performance.example_warning","stable_id":"afid:12345678","severity":2}]},{"name":"experience","findings":[{"code":"experience.legacy_hint","stable_id":"afid:87654321","severity":2}]}]}`
	artifact := &runspb.ArtifactRef{Id: "opaque-findings-1", Kind: findingsArtifactKind, SizeBytes: int64(len(artifactBody))}
	metadata := *artifact
	metadata.AccessPath = findingsArtifactAccessPath("web-console", "run-142", artifact.GetId())
	metadata.AccessCapability = runspb.ArtifactAccessCapability_ARTIFACT_ACCESS_CAPABILITY_STREAM
	client := fakeRunEvidenceClient{run: run, artifacts: []*runspb.ArtifactRef{artifact}, metadata: &metadata}
	withCommandDependencies(t, client, func(_ *cliutil.APIClient) artifactFetcher {
		return func(_ string, writer io.Writer) (int64, error) {
			n, err := io.WriteString(writer, artifactBody)
			return int64(n), err
		}
	})
	proposal := Proposal{
		Revision:   "command-path-pilot",
		PhaseRules: []PhaseRule{{Phase: "experience", Enabled: false, Reason: "evaluate optional coverage tradeoff", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour)}},
		RuleGroups: []RuleGroup{{Name: "warning-sample", RuleIDs: []string{"performance.example_warning"}, Reason: "measure this exact warning", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour)}},
	}
	output := runCommand(t, proposal, now, true)
	var report ReplayReport
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("decode command output: %v\n%s", err, output)
	}
	if report.Proposed.Verdict != "incomplete" || len(report.Proposed.DisabledOptional) != 1 || report.Proposed.DisabledOptional[0] != "experience" {
		t.Fatalf("optional omission was not surfaced by replay command: %+v", report.Proposed)
	}
	if len(report.Proposed.SuppressedRuleIDs) != 1 || report.Proposed.SuppressedRuleIDs[0] != "performance.example_warning" {
		t.Fatalf("exact warning disposition was not surfaced by replay command: %+v", report.Proposed)
	}
	if !report.Rollback.Verified || report.Rollback.Verdict != report.Baseline.Verdict || report.Rollback.Digest != report.Baseline.PolicyDigest {
		t.Fatalf("command replay rollback did not restore baseline: %+v", report.Rollback)
	}
	if !report.Proposal.EvaluatedAt.Equal(now) || report.Proposal.PhaseRules[0].Reason != proposal.PhaseRules[0].Reason ||
		report.Proposal.RuleGroups[0].Owner != proposal.RuleGroups[0].Owner {
		t.Fatalf("the replay omitted its disposition inputs: %+v", report.Proposal)
	}
	human := runCommand(t, proposal, now.Add(time.Hour), false)
	for _, expected := range []string{
		"\"phase:experience\": expired; owner=\"ux-fleet\"",
		"\"rule-group:warning-sample\": expired; owner=\"ux-fleet\"",
	} {
		if !strings.Contains(human, expected) {
			t.Errorf("expected %q in replay output:\n%s", expected, human)
		}
	}
	for _, duplicated := range []string{"evaluate optional coverage tradeoff", "measure this exact warning"} {
		if strings.Contains(human, duplicated) {
			t.Errorf("human replay duplicated proposal rationale %q:\n%s", duplicated, human)
		}
	}
	if !strings.Contains(output, "evaluate optional coverage tradeoff") || !strings.Contains(output, "measure this exact warning") {
		t.Fatal("JSON replay must retain proposal rationale")
	}
	expired := proposal.PhaseRules[0]
	expired.Owner, expired.ExpiresAt = "previous-owner", now
	proposal.PhaseRules = append(proposal.PhaseRules, expired)
	human = runCommand(t, proposal, now, false)
	for _, expected := range []string{
		"\"phase:experience\": active; owner=\"ux-fleet\"",
		"\"phase:experience\": expired; owner=\"previous-owner\"",
	} {
		if !strings.Contains(human, expected) {
			t.Errorf("expected %q in replay output:\n%s", expected, human)
		}
	}
}

func TestReplayCommandMissingRequiredNegativeControlIsIncomplete(t *testing.T) {
	run := fixtureRun()
	run.Phases = nil // The frozen plan still requires unit.
	withCommandDependencies(t, fakeRunEvidenceClient{run: run}, func(*cliutil.APIClient) artifactFetcher {
		return func(string, io.Writer) (int64, error) {
			t.Fatal("missing findings artifact must not be fetched")
			return 0, nil
		}
	})
	output := runCommand(t, Proposal{Revision: "missing-required-negative-control"}, time.Now().UTC(), true)
	var report ReplayReport
	if err := json.Unmarshal([]byte(output), &report); err != nil {
		t.Fatalf("decode command output: %v\n%s", err, output)
	}
	if report.FindingsArtifact.State != "missing" || report.FindingsArtifact.ReasonCode != "findings_artifact_not_listed" {
		t.Fatalf("missing artifact was not explicit: %+v", report.FindingsArtifact)
	}
	if report.Baseline.Verdict != "incomplete" || len(report.Baseline.MissingRequired) != 1 || report.Baseline.MissingRequired[0] != "unit" || !report.Baseline.EvidenceUnavailable {
		t.Fatalf("missing-required negative control was not incomplete: %+v", report.Baseline)
	}
}

func withCommandDependencies(t *testing.T, client runEvidenceClient, fetcherFactory func(*cliutil.APIClient) artifactFetcher) {
	t.Helper()
	oldClientFactory, oldFetcherFactory := newRunEvidenceClient, newArtifactFetcher
	newRunEvidenceClient = func(*cliutil.APIClient) (runEvidenceClient, error) { return client, nil }
	newArtifactFetcher = fetcherFactory
	t.Cleanup(func() {
		newRunEvidenceClient, newArtifactFetcher = oldClientFactory, oldFetcherFactory
	})
}

func runCommand(t *testing.T, proposal Proposal, now time.Time, asJSON bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proposal.json")
	encoded, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	err = runReplay(nil, "web-console", "run-142", path, &output, now, asJSON)
	if err != nil {
		t.Fatalf("run replay command: %v", err)
	}
	return output.String()
}
