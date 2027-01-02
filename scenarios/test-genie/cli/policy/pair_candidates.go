package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	"github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs/runs_v1connect"
)

type pairSource struct {
	TreeDigest               string `json:"treeDigest"`
	CaptureProfile           string `json:"captureProfile"`
	SourceScope              string `json:"sourceScope"`
	PhaseSetDigest           string `json:"phaseSetDigest"`
	DescriptorSnapshotDigest string `json:"descriptorSnapshotDigest"`
	ConfigurationFingerprint string `json:"executionConfigurationFingerprint"`
	EvidenceTier             string `json:"evidenceTier"`
}

type pairCandidate struct {
	pairSource
	RunIDs []string `json:"runIds"`
}

type pairInventory struct {
	Scenario                 string          `json:"scenario"`
	Scanned                  int             `json:"scannedRuns"`
	RetainedBuilds           int             `json:"retainedBuilds"`
	CandidateBuilds          int             `json:"candidateBuilds"`
	IndependentExposurePairs int             `json:"independentExposurePairs"`
	Groups                   []pairCandidate `json:"groups"`
	Excluded                 map[string]int  `json:"excludedRunsByReason"`
	MismatchedTrees          map[string]int  `json:"sameTreeMismatchesByField"`
	Qualification            string          `json:"qualification"`
	Audits                   []pairAudit     `json:"replayAudits,omitempty"`
}

func inventoryPairCandidates(target string, runs []*runspb.RunInfo, terminal func(string) (*runspb.RunInfo, error)) pairInventory {
	result := pairInventory{Scenario: target, Scanned: len(runs), Groups: []pairCandidate{}, Excluded: map[string]int{}, MismatchedTrees: map[string]int{}, Qualification: "metadata_only"}
	groups := map[pairSource][]string{}
	builds := map[string]bool{}
	byTree := map[string][]string{}
	seen := map[string]bool{}
	for _, run := range runs {
		id := run.GetRunId()
		if id == "" || normalizeTarget(run.GetTarget()) != normalizeTarget(target) {
			result.Excluded["run_identity_unverified"]++
			continue
		}
		if seen[id] {
			result.Excluded["duplicate_run_id"]++
			continue
		}
		seen[id] = true
		tree := run.GetTreeDigest()
		if tree != "" {
			builds[tree] = true
		}
		switch {
		case !completedRun(run):
			result.Excluded["run_not_completed"]++
		case tree == "":
			result.Excluded["tree_digest_missing"]++
		default:
			byTree[tree] = append(byTree[tree], id)
		}
	}
	for tree, ids := range byTree {
		if len(ids) < 2 {
			result.Excluded["no_matching_tree"]++
			continue
		}
		var reference pairSource
		different := map[string]bool{}
		for _, id := range ids {
			run, err := terminal(id)
			if err != nil {
				result.Excluded["terminal_receipt_unavailable"]++
				continue
			}
			if run.GetRunId() != id || run.GetTreeDigest() != tree || normalizeTarget(run.GetTarget()) != normalizeTarget(target) || !completedRun(run) {
				result.Excluded["terminal_receipt_identity_mismatch"]++
				continue
			}
			key := pairSource{
				TreeDigest: tree, CaptureProfile: run.GetCaptureProfile(), SourceScope: run.GetSourceScope(), PhaseSetDigest: run.GetPhaseSetDigest(),
				DescriptorSnapshotDigest: run.GetDescriptorSnapshotDigest(), ConfigurationFingerprint: run.GetExecutionConfigurationFingerprint(),
				EvidenceTier: run.GetEvidenceTier(),
			}
			switch {
			case !run.GetSourceStable() || (key.EvidenceTier != "strict" && key.EvidenceTier != "shared-scoped"):
				result.Excluded["source_provenance_unverified"]++
			case key.SourceScope == "" || key.PhaseSetDigest == "" || key.DescriptorSnapshotDigest == "" || key.ConfigurationFingerprint == "":
				result.Excluded["execution_identity_incomplete"]++
			default:
				groups[key] = append(groups[key], id)
				if reference.TreeDigest == "" {
					reference = key
				}
				for field, mismatch := range map[string]bool{
					"capture_profile":         key.CaptureProfile != reference.CaptureProfile,
					"source_scope":            key.SourceScope != reference.SourceScope,
					"phase_set":               key.PhaseSetDigest != reference.PhaseSetDigest,
					"descriptor_snapshot":     key.DescriptorSnapshotDigest != reference.DescriptorSnapshotDigest,
					"execution_configuration": key.ConfigurationFingerprint != reference.ConfigurationFingerprint,
					"evidence_tier":           key.EvidenceTier != reference.EvidenceTier,
				} {
					if mismatch {
						different[field] = true
					}
				}
			}
		}
		for field := range different {
			result.MismatchedTrees[field]++
		}
	}
	result.RetainedBuilds = len(builds)
	clear(builds)
	for key, ids := range groups {
		if len(ids) < 2 {
			result.Excluded["no_matching_repeat"]++
			continue
		}
		sort.Strings(ids)
		result.Groups = append(result.Groups, pairCandidate{pairSource: key, RunIDs: ids})
		builds[key.TreeDigest] = true
	}
	sort.Slice(result.Groups, func(i, j int) bool { return result.Groups[i].RunIDs[0] < result.Groups[j].RunIDs[0] })
	result.CandidateBuilds = len(builds)
	if result.CandidateBuilds == 0 {
		result.Qualification = "no_candidate_builds"
	}
	return result
}

func completedRun(run *runspb.RunInfo) bool {
	return run.GetCompletedAt() != "" && (run.GetStatus() == "passed" || run.GetStatus() == "failed")
}

func runPairCandidates(api *cliutil.APIClient, target, proposalPath string, out io.Writer, asJSON bool) error {
	if api == nil || strings.TrimSpace(api.BaseURL()) == "" || strings.TrimSpace(target) == "" {
		return invalid("scenario and Test Genie API base URL are required")
	}
	target = strings.TrimSpace(target)
	client := runs_v1connect.NewRunsServiceClient(http.DefaultClient, strings.TrimRight(api.BaseURL(), "/"))
	response, err := client.ListRuns(context.Background(), connect.NewRequest(&runspb.ListRunsRequest{Target: target}))
	if err != nil {
		return fmt.Errorf("list retained Test Genie runs: %w", err)
	}
	result := inventoryPairCandidates(target, response.Msg.GetRuns(), func(id string) (*runspb.RunInfo, error) {
		receipt, err := client.GetRun(context.Background(), connect.NewRequest(&runspb.GetRunRequest{Target: target, RunId: id}))
		if err != nil {
			return nil, err
		}
		return receipt.Msg.GetRun(), nil
	})
	if proposalPath != "" {
		raw, err := os.ReadFile(proposalPath)
		if err != nil {
			return fmt.Errorf("read policy proposal: %w", err)
		}
		proposal, err := Decode[Proposal](raw)
		if err != nil {
			return err
		}
		if strings.TrimSpace(proposal.Revision) == "" {
			return invalid("proposal revision is required")
		}
		if result.CandidateBuilds > 0 {
			result.Qualification = "retained_replay_only"
		}
		now := time.Now().UTC()
		fetch := newArtifactFetcher(api)
		for _, group := range result.Groups {
			result.Audits = append(result.Audits, auditCandidatePair(target, group, proposal, now, func(id string) (Receipt, error) {
				return loadRunReceipt(context.Background(), client, fetch, target, id)
			}))
		}
	}
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	}
	if _, err := fmt.Fprintf(out, "%s: %d retained runs across %d builds; %d candidate builds\n", result.Scenario, result.Scanned, result.RetainedBuilds, result.CandidateBuilds); err != nil {
		return err
	}
	for _, group := range result.Groups {
		if _, err := fmt.Fprintf(out, "  %s: %s\n", group.TreeDigest, strings.Join(group.RunIDs, ", ")); err != nil {
			return err
		}
	}
	reasons := make([]string, 0, len(result.Excluded))
	for reason := range result.Excluded {
		reasons = append(reasons, reason)
	}
	sort.Strings(reasons)
	for _, reason := range reasons {
		if _, err := fmt.Fprintf(out, "  excluded %d: %s\n", result.Excluded[reason], strings.ReplaceAll(reason, "_", " ")); err != nil {
			return err
		}
	}
	reasons = reasons[:0]
	for field := range result.MismatchedTrees {
		reasons = append(reasons, field)
	}
	sort.Strings(reasons)
	for _, field := range reasons {
		if _, err := fmt.Fprintf(out, "  same-build mismatch in %s: %d build(s)\n", strings.ReplaceAll(field, "_", " "), result.MismatchedTrees[field]); err != nil {
			return err
		}
	}
	for _, audit := range result.Audits {
		if _, err := fmt.Fprintf(out, "  replay comparison %s: %s %s (%d phase status, %d finding differences)\n", strings.Join(audit.RunIDs, ", "), audit.Status, strings.ReplaceAll(audit.Reason, "_", " "), len(audit.PhaseDifferences), len(audit.FindingsDifferences)); err != nil {
			return err
		}
		if audit.ReasonDetail != "" {
			if _, err := fmt.Fprintf(out, "    %s\n", audit.ReasonDetail); err != nil {
				return err
			}
		}
		shown := 0
		for _, difference := range audit.FindingsDifferences {
			if difference.Viewport == nil {
				continue
			}
			if shown == 4 {
				if _, err := fmt.Fprintln(out, "    Additional viewport differences are available in JSON."); err != nil {
					return err
				}
				break
			}
			if _, err := fmt.Fprintf(out, "    %s %s (%s): %d → %d\n", difference.Phase, difference.RuleID,
				difference.Viewport.label(), difference.LeftCount, difference.RightCount); err != nil {
				return err
			}
			shown++
		}
		for _, replay := range audit.Replays {
			for _, gap := range replay.Baseline.EvidenceGaps {
				if _, err := fmt.Fprintf(out, "    %s: %s\n", replay.SourceIdentity.RunID, gap); err != nil {
					return err
				}
			}
		}
		for _, run := range audit.RetainedWallClock {
			elapsed := "unavailable"
			if run.DurationMS != nil {
				elapsed = fmt.Sprintf("%d ms", *run.DurationMS)
			}
			if _, err := fmt.Fprintf(out, "    %s retained wall clock: %s\n", run.RunID, elapsed); err != nil {
				return err
			}
		}

	}
	_, err = fmt.Fprintln(out, "Qualification requires exact policy exposure and independently adjudicated outcomes. This inventory contributes zero independent exposure pairs.")
	return err
}
