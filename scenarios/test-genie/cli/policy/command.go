package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

var newArtifactFetcher = fetchArtifact

func Register(manifest []byte, api *cliutil.APIClient) (cliapp.SubcommandGroup, error) {
	return cliapp.LoadFromManifest(manifest, "policy", map[string]func(cliapp.RunContext) error{
		"budget": runBudget,
		"pair-candidates": func(ctx cliapp.RunContext) error {
			return runPairCandidates(api, ctx.Flag("scenario"), ctx.Flag("proposal"), ctx.Stdout(), ctx.JSON())
		},
		"replay": func(ctx cliapp.RunContext) error {
			return runReplay(api, ctx.Flag("scenario"), ctx.Flag("run-id"), ctx.Flag("proposal"), ctx.Stdout(), time.Now().UTC(), ctx.JSON())
		},
	})
}

func runReplay(api *cliutil.APIClient, target, runID, proposalPath string, out io.Writer, now time.Time, asJSON bool) error {
	proposalBytes, err := os.ReadFile(proposalPath)
	if err != nil {
		return fmt.Errorf("read policy proposal: %w", err)
	}
	proposal, err := Decode[Proposal](proposalBytes)
	if err != nil {
		return err
	}
	client, err := newRunEvidenceClient(api)
	if err != nil {
		return err
	}
	receipt, err := loadRunReceipt(context.Background(), client, newArtifactFetcher(api), strings.TrimSpace(target), strings.TrimSpace(runID))
	if err != nil {
		return err
	}
	return writeReplay(out, receipt, proposal, now, asJSON)
}

func writeReplay(out io.Writer, receipt Receipt, proposal Proposal, now time.Time, asJSON bool) error {
	result, err := Replay(receipt, proposal, now)
	if err != nil {
		return err
	}
	if asJSON {
		encoded, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return fmt.Errorf("encode replay result: %w", err)
		}
		_, err = fmt.Fprintln(out, string(encoded))
		return err
	}
	fmt.Fprintf(out, "Shadow replay %s / run %s / tree %s\n", result.SourceIdentity.Scenario, result.SourceIdentity.RunID, valueOrUnknown(result.SourceIdentity.TreeDigest))
	fmt.Fprintf(out, "  source: git=%s scope=%s evidence=%s stable=%t phase-set=%s descriptors=%s config=%s\n",
		valueOrUnknown(result.SourceIdentity.GitSHA), valueOrUnknown(result.SourceIdentity.SourceScope),
		valueOrUnknown(result.SourceIdentity.EvidenceTier), result.SourceIdentity.SourceStable,
		valueOrUnknown(result.SourceIdentity.PhaseSetDigest), valueOrUnknown(result.SourceIdentity.DescriptorSnapshotDigest),
		valueOrUnknown(result.SourceIdentity.ConfigurationFingerprint))
	fmt.Fprintf(out, "  findings artifact: %s (sha=%s)\n", result.FindingsArtifact.State, valueOrUnknown(result.FindingsArtifact.SHA256))
	if result.FindingsArtifact.ReasonCode != "" {
		fmt.Fprintf(out, "    artifact reason: %s\n", result.FindingsArtifact.ReasonCode)
	}
	fmt.Fprintln(out, "  retained phase plan:")
	for _, phase := range result.Phases {
		requirement := "policy unknown"
		if phase.PolicyKnown {
			requirement = "optional"
			if phase.Required {
				requirement = "required"
			}
		}
		fmt.Fprintf(out, "    %s: %s, %s; selection=%s gating=%s unavailable=%s\n",
			phase.Name, phase.Status, requirement, valueOrUnknown(string(phase.Policy.Selection)),
			valueOrUnknown(string(phase.Policy.ResultGating)), valueOrUnknown(string(phase.Policy.Unavailable)))
	}
	printEvaluation(out, "baseline", result.Baseline)
	printEvaluation(out, "proposal "+result.Proposal.Revision, result.Proposed)
	fmt.Fprintf(out, "  proposal dispositions at %s: active=%d expired=%d\n",
		result.Proposal.EvaluatedAt.Format(time.RFC3339Nano), len(result.Proposal.Active), len(result.Proposal.Expired))
	printDisposition := func(key, owner string, expiry time.Time) {
		status := "active"
		if !expiry.After(result.Proposal.EvaluatedAt) {
			status = "expired"
		}
		fmt.Fprintf(out, "    %q: %s; owner=%q expires=%s\n",
			key, status, owner, expiry.UTC().Format(time.RFC3339Nano))
	}
	for _, rule := range result.Proposal.PhaseRules {
		printDisposition("phase:"+normalize(rule.Phase), rule.Owner, rule.ExpiresAt)
	}
	for _, group := range result.Proposal.RuleGroups {
		printDisposition("rule-group:"+strings.TrimSpace(group.Name), group.Owner, group.ExpiresAt)
	}
	fmt.Fprintf(out, "  rollback: %t (verdict=%s, policy=%s)\n", result.Rollback.Verified, result.Rollback.Verdict, result.Rollback.Digest)
	return nil
}

func printEvaluation(out io.Writer, label string, value Evaluation) {
	fmt.Fprintf(out, "  %s: %s; phases=%d; suppressed-rules=%d\n", label, value.Verdict, len(value.SelectedPhases), len(value.SuppressedRuleIDs))
	if value.OmittedPhaseDurationMS > 0 {
		fmt.Fprintf(out, "    recorded work in omitted phases: %dms (phase total)\n", value.OmittedPhaseDurationMS)
	}
	if len(value.OmittedPhaseDurationUnavailable) > 0 {
		fmt.Fprintf(out, "    omitted phases without usable execution timing: %s\n", strings.Join(value.OmittedPhaseDurationUnavailable, ", "))
	}
	if len(value.DisabledOptional) > 0 {
		fmt.Fprintf(out, "    disabled optional phases: %s\n", strings.Join(value.DisabledOptional, ", "))
	}
	if len(value.FailedRequired) > 0 {
		fmt.Fprintf(out, "    failed required phases: %s\n", strings.Join(value.FailedRequired, ", "))
	}
	if len(value.MissingRequired) > 0 {
		fmt.Fprintf(out, "    missing required phases: %s\n", strings.Join(value.MissingRequired, ", "))
	}
	if len(value.UnknownPolicyPhases) > 0 {
		fmt.Fprintf(out, "    unresolved phase policy: %s\n", strings.Join(value.UnknownPolicyPhases, ", "))
	}
	if len(value.BlockingRuleIDs) > 0 {
		fmt.Fprintf(out, "    blocking rule IDs: %s\n", strings.Join(value.BlockingRuleIDs, ", "))
	}
	if len(value.OmittedBlockingIDs) > 0 {
		fmt.Fprintf(out, "    blockers retained from omitted phases: %s\n", strings.Join(value.OmittedBlockingIDs, ", "))
	}
	if len(value.OmittedAdvisoryIDs) > 0 {
		fmt.Fprintf(out, "    advisory rules affected by phase omission: %s\n", strings.Join(value.OmittedAdvisoryIDs, ", "))
	}
	if len(value.SuppressedRuleIDs) > 0 {
		fmt.Fprintf(out, "    exact suppressed rule IDs: %s\n", strings.Join(value.SuppressedRuleIDs, ", "))
	}
	if value.EvidenceUnavailable {
		fmt.Fprintf(out, "    evidence gaps: %s\n", strings.Join(value.EvidenceGaps, ", "))
	}
}

func valueOrUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}
