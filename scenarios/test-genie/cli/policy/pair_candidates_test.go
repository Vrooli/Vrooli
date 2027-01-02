package policy

import (
	"slices"
	"strings"
	"testing"
	"time"

	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

func TestPairCandidatesCheckTerminalProvenanceAndDeduplicateBuilds(t *testing.T) {
	var index []*runspb.RunInfo
	receipts := map[string]*runspb.RunInfo{}
	add := func(id, tree, config string) *runspb.RunInfo {
		row := &runspb.RunInfo{RunId: id, Target: "web-console", TreeDigest: tree, Status: "passed", CompletedAt: "2026-12-09T00:00:00Z"}
		index = append(index, row)
		receipt := fixtureRun()
		receipt.RunId, receipt.TreeDigest, receipt.CompletedAt = id, tree, row.CompletedAt
		receipt.ExecutionConfigurationFingerprint = config
		receipts[id] = receipt
		return receipt
	}
	add("a", "tree-1", "config-1")
	add("b", "tree-1", "config-1")
	add("retry", "tree-1", "config-1")
	add("c", "tree-1", "config-2")
	add("d", "tree-1", "config-2")
	add("scope-drift", "tree-1", "config-1").SourceScope = "other-scope"
	add("source-changed", "tree-1", "config-1").SourceStable = false
	add("receipt-mismatch", "tree-1", "config-1").TreeDigest = "other-tree"
	add("unique", "tree-2", "config-1")
	index = append(index, index[0])

	result := inventoryPairCandidates("web-console", index, func(id string) (*runspb.RunInfo, error) {
		if id == "unique" {
			t.Fatal("unique builds cannot form a pair and need no terminal reads")
		}
		return receipts[id], nil
	})
	if result.Scanned != 10 || result.RetainedBuilds != 2 || result.CandidateBuilds != 1 || len(result.Groups) != 2 {
		t.Fatalf("wrong grouping or build denominator: %+v", result)
	}
	if !slices.Equal(result.Groups[0].RunIDs, []string{"a", "b", "retry"}) || !slices.Equal(result.Groups[1].RunIDs, []string{"c", "d"}) {
		t.Fatalf("wrong comparable groups: %+v", result.Groups)
	}
	if len(result.MismatchedTrees) != 2 || result.MismatchedTrees["execution_configuration"] != 1 || result.MismatchedTrees["source_scope"] != 1 {
		t.Fatalf("same-build identity differences were lost: %+v", result.MismatchedTrees)
	}
	for _, reason := range []string{"duplicate_run_id", "no_matching_tree", "no_matching_repeat", "source_provenance_unverified", "terminal_receipt_identity_mismatch"} {
		if result.Excluded[reason] != 1 {
			t.Errorf("expected one exclusion for %s: %+v", reason, result.Excluded)
		}
	}
}

func TestPairAuditUsesPredeterminedRunsAndPreservesDifferences(t *testing.T) {
	group := pairCandidate{pairSource: pairSource{
		TreeDigest: "td:build", SourceScope: "scenario:web-console", PhaseSetDigest: "phase-set:build",
		DescriptorSnapshotDigest: "ds:build", ConfigurationFingerprint: "config:build", EvidenceTier: "strict",
	}, RunIDs: []string{"a", "b", "retry"}}
	scenarios := []string{
		"same", "different", "finding identity", "gate attribution", "missing", "unknown policy",
		"skipped requirement", "skipped omission", "invalid receipt", "cache hit", "identity", "capture profile",
	}
	for _, scenario := range scenarios {
		t.Run(scenario, func(t *testing.T) {
			var calls []string
			now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
			proposal := Proposal{Revision: "fixed"}
			if scenario == "skipped omission" {
				proposal.PhaseRules = []PhaseRule{{Phase: "performance", Reason: "check retained coverage", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour)}}
			}
			audit := auditCandidatePair("web-console", group, proposal, now, func(id string) (Receipt, error) {
				calls = append(calls, id)
				receipt := testReceipt()
				receipt.Identity.RunID = id
				receipt.Identity.StartedAt = "2026-12-09T00:00:00Z"
				receipt.Identity.CompletedAt = "2026-12-09T00:01:00Z"
				receipt.Identity.SourceScope = group.SourceScope
				receipt.Identity.ConfigurationFingerprint = group.ConfigurationFingerprint
				if scenario == "gate attribution" {
					receipt.Phases[1].Findings = []Finding{
						{RuleID: "performance.same_rule", StableID: "one", Severity: "error", Gating: id == "a"},
						{RuleID: "performance.same_rule", StableID: "two", Severity: "error", Gating: id == "b"},
					}
				}
				if scenario == "skipped omission" {
					receipt.Phases[1].Status = "skipped"
					receipt.Phases[1].Findings = nil
				}
				if id == "b" {
					switch scenario {
					case "different":
						receipt.Phases[0].Findings[0].RuleID = "unit.other_blocker"
					case "finding identity":
						receipt.Phases[0].Findings[0].StableID = "different-occurrence"
						receipt.Identity.StartedAt = "2026-12-09T00:02:00Z"
					case "missing":
						receipt.FindingsArtifact.State = "missing"
					case "unknown policy":
						receipt.Phases[2].PolicyKnown = false
					case "skipped requirement":
						receipt.Phases[0].Status = "skipped"
						receipt.Identity.RunStatus = "failed"
					case "invalid receipt":
						receipt.Phases = receipt.Phases[1:]
					case "cache hit":
						receipt.Phases[0].CacheHit = true
						receipt.Phases[0].CacheSourceRunID = "a"
					case "identity":
						receipt.Identity.SourceScope = "other-scope"
					case "capture profile":
						receipt.Identity.CaptureProfile = "baseline"
					}
				}
				return receipt, nil
			})
			if !slices.Equal(calls, []string{"a", "b"}) {
				t.Fatalf("audit substituted another retry: %v", calls)
			}
			switch scenario {
			case "missing", "unknown policy", "skipped requirement", "skipped omission":
				if audit.Status != "incomplete" || audit.Reason != "incomplete_replay_evidence" {
					t.Fatalf("incomplete evidence counted as agreement: %+v", audit)
				}
			case "cache hit":
				if audit.Status != "incomplete" || audit.Reason != "reused_phase_evidence" ||
					!strings.Contains(audit.ReasonDetail, "phase unit from run a") || len(audit.Replays) != 2 {
					t.Fatalf("cached evidence was mistaken for a repeat observation: %+v", audit)
				}
			case "invalid receipt":
				if audit.Status != "incomplete" || audit.Reason != "invalid_run_receipt" ||
					!strings.Contains(audit.ReasonDetail, "must cover the frozen plan exactly") {
					t.Fatalf("invalid receipt obscured the structural error: %+v", audit)
				}
			case "identity", "capture profile":
				if audit.Status != "incomplete" || audit.Reason != "run_identity_changed" {
					t.Fatalf("changed receipt counted as agreement: %+v", audit)
				}
			case "gate attribution":
				if audit.Status != "different" || len(audit.FindingsDifferences) != 4 ||
					!sameReplayOutcome(audit.Replays[0].Proposed, audit.Replays[1].Proposed) {
					t.Fatalf("gate attribution drift was hidden by equal rule verdicts: %+v", audit)
				}
				for _, diff := range audit.FindingsDifferences {
					if diff.GateDisposition != "blocking" && diff.GateDisposition != "advisory" {
						t.Fatalf("comparison lost gate disposition: %+v", diff)
					}
				}
			case "finding identity":
				if audit.Status != "different" || len(audit.FindingsDifferences) != 2 ||
					!sameReplayOutcome(audit.Replays[0].Proposed, audit.Replays[1].Proposed) {
					t.Fatalf("finding identity drift was hidden by equal rule verdicts: %+v", audit)
				}
				if len(audit.RetainedWallClock) != 2 || audit.RetainedWallClock[0].DurationMS == nil ||
					*audit.RetainedWallClock[0].DurationMS != 60000 || audit.RetainedWallClock[1].DurationMS != nil {
					t.Fatalf("missing or invalid wall clock was misrepresented: %+v", audit.RetainedWallClock)
				}
			default:
				if audit.Status != scenario || len(audit.Replays) != 2 {
					t.Fatalf("replay comparisons lost a decision difference: %+v", audit)
				}
			}
		})
	}
}

func TestPairInventoryWithNoRepeatedBuildReportsNoQualification(t *testing.T) {
	result := inventoryPairCandidates("web-console", []*runspb.RunInfo{{
		Target: "web-console", RunId: "only-run", TreeDigest: "td:one", Status: "passed", CompletedAt: "2026-12-09T00:00:00Z",
	}}, func(string) (*runspb.RunInfo, error) {
		t.Fatal("an unmatched tree should not trigger a receipt read")
		return nil, nil
	})
	if result.CandidateBuilds != 0 || result.IndependentExposurePairs != 0 || result.Qualification != "no_candidate_builds" {
		t.Fatalf("unmatched inventory suggested a comparison existed: %+v", result)
	}
}

func TestPairCandidatesSeparateCaptureProfilesForTheSameBuild(t *testing.T) {
	var index []*runspb.RunInfo
	receipts := map[string]*runspb.RunInfo{}
	for id, profile := range map[string]string{"default": "", "baseline": "baseline"} {
		run := fixtureRun()
		run.RunId, run.CompletedAt, run.CaptureProfile = id, "2026-12-09T00:00:00Z", profile
		index = append(index, run)
		receipts[id] = run
	}
	result := inventoryPairCandidates("web-console", index, func(id string) (*runspb.RunInfo, error) {
		return receipts[id], nil
	})
	if len(result.Groups) != 0 || result.CandidateBuilds != 0 || result.MismatchedTrees["capture_profile"] != 1 {
		t.Fatalf("different capture profiles were treated as comparable: %+v", result)
	}
}

func TestPairAuditReplaysIntermittentRuleAndProtectsEitherSide(t *testing.T) {
	group := pairCandidate{pairSource: pairSource{
		TreeDigest: "td:build", SourceScope: "scenario:web-console", PhaseSetDigest: "phase-set:build",
		DescriptorSnapshotDigest: "ds:build", ConfigurationFingerprint: "config:build", EvidenceTier: "strict",
	}, RunIDs: []string{"a", "b"}}
	for _, protected := range []bool{false, true} {
		now := time.Now()
		proposal := Proposal{Revision: "intermittent", RuleGroups: []RuleGroup{{
			Name: "example", RuleIDs: []string{"performance.intermittent"}, Owner: "fleet", Reason: "shadow", ExpiresAt: now.Add(time.Hour),
		}}}
		audit := auditCandidatePair("web-console", group, proposal, now, func(id string) (Receipt, error) {
			receipt := testReceipt()
			receipt.Identity.RunID = id
			receipt.Identity.CompletedAt = "2026-12-09T00:01:00Z"
			receipt.Identity.SourceScope = group.SourceScope
			receipt.Identity.ConfigurationFingerprint = group.ConfigurationFingerprint
			if id == "b" {
				receipt.Phases[1].Findings = append(receipt.Phases[1].Findings, Finding{
					RuleID: "performance.intermittent", StableID: "afid:intermittent", Severity: "warning", Gating: protected,
				})
			}
			return receipt, nil
		})
		if protected {
			if audit.Status != "incomplete" || audit.Reason != "invalid_proposal" || len(audit.Replays) != 0 ||
				!strings.Contains(audit.ReasonDetail, `rule "performance.intermittent" is a critical or potentially gating finding`) {
				t.Fatalf("the other receipt's blocker escaped protection: %+v", audit)
			}
			continue
		}
		if audit.Status != "different" || len(audit.Replays) != 2 || len(audit.FindingsDifferences) != 1 ||
			len(audit.Replays[0].Proposed.SuppressedRuleIDs) != 0 || len(audit.Replays[1].Proposed.SuppressedRuleIDs) != 1 ||
			audit.Replays[0].Proposed.PolicyDigest != audit.Replays[1].Proposed.PolicyDigest {
			t.Fatalf("intermittent rule did not replay under the same policy: %+v", audit)
		}
	}
}
