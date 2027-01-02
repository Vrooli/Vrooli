package policy

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"test-genie/internal/orchestrator/phasepolicy"
)

func TestReplayShowsOptionalPhaseAndRuleDispositionAndVerifiesRollback(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	receipt := testReceipt()
	proposal := Proposal{
		Revision:   "pilot-2",
		PhaseRules: []PhaseRule{{Phase: "performance", Enabled: false, Reason: "reduce duplicate viewport checks during local edits", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour)}},
		RuleGroups: []RuleGroup{{Name: "legacy-hint-noise", RuleIDs: []string{"experience.legacy_hint"}, Reason: "confirm whether this hint remains actionable", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour)}},
	}
	got, err := Replay(receipt, proposal, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Baseline.Verdict != "fail" || got.Proposed.Verdict != "fail" {
		t.Fatalf("baseline=%s proposed=%s; critical failure must remain blocking", got.Baseline.Verdict, got.Proposed.Verdict)
	}
	if got.Proposed.OmittedPhaseDurationMS != 42000 || len(got.Proposed.DisabledOptional) != 1 {
		t.Fatalf("optional phase disposition not reflected: %+v", got.Proposed)
	}
	if len(got.Proposed.SuppressedRuleIDs) != 1 || got.Proposed.SuppressedRuleIDs[0] != "experience.legacy_hint" {
		t.Fatalf("exact rule disposition not reflected: %+v", got.Proposed.SuppressedRuleIDs)
	}
	if len(got.Proposed.BlockingRuleIDs) != 1 || got.Proposed.BlockingRuleIDs[0] != "unit.test_failure" {
		t.Fatalf("raw critical finding was lost: %+v", got.Proposed.BlockingRuleIDs)
	}
	if !got.Rollback.Verified || got.Rollback.Verdict != got.Baseline.Verdict || got.Rollback.Digest != got.Baseline.PolicyDigest {
		t.Fatalf("rollback did not restore baseline: %+v", got.Rollback)
	}
	if got.Proposal.Revision != proposal.Revision || len(got.Proposal.Active) != 2 {
		t.Fatalf("proposal audit info = %+v", got.Proposal)
	}
}

func TestOmittedPhaseWorkRequiresUsableExecutionTiming(t *testing.T) {
	for _, name := range []string{"cache hit", "cache source", "skipped", "zero time", "unavailable provenance"} {
		t.Run(name, func(t *testing.T) {
			receipt := testReceipt()
			phase := &receipt.Phases[1]
			switch name {
			case "cache hit":
				phase.CacheHit = true
			case "cache source":
				phase.CacheSourceRunID = "older-run"
			case "skipped":
				phase.Status = "skipped"
			case "zero time":
				phase.DurationMS = 0
			case "unavailable provenance":
				receipt.FindingsArtifact.State = "unavailable"
			}
			now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
			proposal := Proposal{Revision: "optional-off", PhaseRules: []PhaseRule{{
				Phase: phase.Name, Reason: "shadow omitted work", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour),
			}}}
			got, err := Replay(receipt, proposal, now)
			if err != nil {
				t.Fatal(err)
			}
			unavailable := got.Proposed.OmittedPhaseDurationUnavailable
			if got.Proposed.OmittedPhaseDurationMS != 0 || len(unavailable) != 1 || unavailable[0] != phase.Name {
				t.Fatalf("proposal timing = %+v", got.Proposed)
			}
			missingExecution := slices.Contains(got.Proposed.EvidenceGaps, "omitted phase has no fresh execution: "+phase.Name)
			if missingExecution != (name == "skipped" || name == "cache hit" || name == "cache source") {
				t.Fatalf("proposal coverage gaps = %v", got.Proposed.EvidenceGaps)
			}
		})
	}
}

func TestDisabledOptionalPhaseMakesOtherwisePassingEvidenceIncomplete(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	receipt := testReceipt()
	receipt.Phases[0].Status = "passed"
	receipt.Phases[0].Findings = nil
	proposal := Proposal{Revision: "optional-off", PhaseRules: []PhaseRule{{Phase: "performance", Reason: "reduce duplicate checks", Owner: "owner", ExpiresAt: now.Add(time.Hour)}}}
	got, err := Replay(receipt, proposal, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Baseline.Verdict != "pass" || got.Proposed.Verdict != "incomplete" {
		t.Fatalf("baseline=%s proposed=%s; omission must disclose coverage loss", got.Baseline.Verdict, got.Proposed.Verdict)
	}
}

func TestOmittingAnOptionalPhaseCannotHideItsRetainedBlocker(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	receipt := testReceipt()
	receipt.Phases[0].Status = "passed"
	receipt.Phases[0].Findings = nil
	receipt.Phases[1].Findings = append(receipt.Phases[1].Findings,
		Finding{RuleID: "performance.focus_trap", Critical: true})
	proposal := Proposal{Revision: "optional-off", PhaseRules: []PhaseRule{{
		Phase: "performance", Reason: "shadow reduced scope", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour),
	}}}
	got, err := Replay(receipt, proposal, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Proposed.Verdict != "fail" || len(got.Proposed.OmittedBlockingIDs) != 1 ||
		got.Proposed.OmittedBlockingIDs[0] != "performance.focus_trap" ||
		len(got.Proposed.BlockingRuleIDs) != 1 || len(got.Proposed.OmittedAdvisoryIDs) != 1 {
		t.Fatalf("phase omission lost retained findings: %+v", got.Proposed)
	}
}

func TestExpiredPhaseRuleDoesNotConflictWithActiveReplacement(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	active := PhaseRule{Phase: "performance", Reason: "new trial", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour)}
	expired := active
	expired.ExpiresAt = now
	for _, rules := range [][]PhaseRule{{active, expired}, {expired, active}} {
		report, err := Replay(testReceipt(), Proposal{Revision: "second-trial", PhaseRules: rules}, now)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(report.Proposal.Active, []string{"phase:performance"}) ||
			!slices.Equal(report.Proposal.Expired, []string{"phase:performance"}) ||
			!slices.Equal(report.Proposed.DisabledOptional, []string{"performance"}) {
			t.Fatalf("unexpected replay disposition: %+v", report)
		}
	}
	if _, err := Replay(testReceipt(), Proposal{Revision: "overlap", PhaseRules: []PhaseRule{active, active}}, now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("overlapping active phase rules error = %v", err)
	}
}

func TestExpiredRuleGroupDoesNotConflictWithActiveReplacement(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	active := RuleGroup{Name: "replacement", RuleIDs: []string{"experience.legacy_hint"}, Reason: "new trial", Owner: "ux-fleet", ExpiresAt: now.Add(time.Hour)}
	expired := active
	expired.Name, expired.ExpiresAt = "prior-trial", now
	for _, groups := range [][]RuleGroup{{active, expired}, {expired, active}} {
		report, err := Replay(testReceipt(), Proposal{Revision: "second-trial", RuleGroups: groups}, now)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(report.Proposal.Active, []string{"rule-group:replacement"}) ||
			!slices.Equal(report.Proposal.Expired, []string{"rule-group:prior-trial"}) ||
			!slices.Equal(report.Proposed.SuppressedRuleIDs, active.RuleIDs) {
			t.Fatalf("unexpected replay disposition: %+v", report)
		}
	}
	expired.ExpiresAt = now.Add(time.Hour)
	if _, err := Replay(testReceipt(), Proposal{Revision: "overlap", RuleGroups: []RuleGroup{active, expired}}, now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("overlapping active groups error = %v", err)
	}
}

func TestReplayExpiredDispositionsRestoreBaseline(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	proposal := Proposal{
		Revision:   "expired-pilot",
		PhaseRules: []PhaseRule{{Phase: "performance", Reason: "temporary", Owner: "owner", ExpiresAt: now}},
		RuleGroups: []RuleGroup{{Name: "hint", RuleIDs: []string{"experience.legacy_hint"}, Reason: "temporary", Owner: "owner", ExpiresAt: now}},
	}
	got, err := Replay(testReceipt(), proposal, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Proposed.Verdict != got.Baseline.Verdict || len(got.Proposed.DisabledOptional) != 0 || len(got.Proposed.SuppressedRuleIDs) != 0 {
		t.Fatalf("expired disposition remained effective: %+v", got.Proposed)
	}
	if got.Proposed.PolicyDigest != got.Baseline.PolicyDigest {
		t.Fatalf("expired dispositions did not restore the effective policy digest: baseline=%s proposed=%s", got.Baseline.PolicyDigest, got.Proposed.PolicyDigest)
	}
	if len(got.Proposal.Expired) != 2 || !got.Rollback.Verified {
		t.Fatalf("expiry/rollback not recorded: proposal=%+v rollback=%+v", got.Proposal, got.Rollback)
	}
}

func TestReplayRefusesRequiredPhaseAndGatingRuleOverrides(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	t.Run("required phase", func(t *testing.T) {
		proposal := Proposal{Revision: "unsafe", PhaseRules: []PhaseRule{{Phase: "unit", Reason: "skip", Owner: "owner", ExpiresAt: now.Add(time.Hour)}}}
		if _, err := Replay(testReceipt(), proposal, now); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("required phase override error = %v", err)
		}
	})
	t.Run("gating rule", func(t *testing.T) {
		proposal := Proposal{Revision: "unsafe", RuleGroups: []RuleGroup{{Name: "gate", RuleIDs: []string{"unit.test_failure"}, Reason: "skip", Owner: "owner", ExpiresAt: now.Add(time.Hour)}}}
		if _, err := Replay(testReceipt(), proposal, now); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("gating rule override error = %v", err)
		}
	})
	t.Run("potentially gating error", func(t *testing.T) {
		receipt := testReceipt()
		receipt.Phases[1].Policy.ResultGating = "high_confidence_gating"
		receipt.Phases[1].Findings = []Finding{{RuleID: "performance.unresolved_error", Severity: "error"}}
		proposal := Proposal{Revision: "unsafe", RuleGroups: []RuleGroup{{
			Name: "gate", RuleIDs: []string{"performance.unresolved_error"}, Reason: "skip", Owner: "owner", ExpiresAt: now.Add(time.Hour),
		}}}
		if _, err := Replay(receipt, proposal, now); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("potentially gating rule override error = %v", err)
		}
	})
}

func TestReplayRejectsUnknownRuleAndMissingDispositionOwnership(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	proposal := Proposal{Revision: "unsafe", RuleGroups: []RuleGroup{{Name: "guess", RuleIDs: []string{"not.in.receipt"}, Reason: "noise", Owner: "owner", ExpiresAt: now.Add(time.Hour)}}}
	if _, err := Replay(testReceipt(), proposal, now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unknown rule error = %v", err)
	}
	proposal.RuleGroups[0].RuleIDs = []string{"experience.legacy_hint"}
	proposal.RuleGroups[0].Owner = ""
	if _, err := Replay(testReceipt(), proposal, now); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing owner error = %v", err)
	}
}

func TestReplayOutputUsesExistingReceiptIdentity(t *testing.T) {
	var output bytes.Buffer
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	err := writeReplay(&output, testReceipt(), Proposal{Revision: "baseline-only"}, now, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(output.Bytes(), []byte(`"runId": "run-142"`)) || !bytes.Contains(output.Bytes(), []byte(`"treeDigest": "td:build"`)) {
		t.Fatalf("JSON output omitted source identities: %s", output.String())
	}
}

func testReceipt() Receipt {
	return Receipt{
		Identity:         SourceIdentity{Scenario: "web-console", RunID: "run-142", RunStatus: "passed", EvidenceTier: "strict", SourceStable: true, TreeDigest: "td:build", PhaseSetDigest: "phase-set:build", DescriptorSnapshotDigest: "ds:build", PlannedPhases: []string{"unit", "performance", "experience"}},
		FindingsArtifact: ArtifactEvidence{State: "available", Kind: findingsArtifactKind, SHA256: "sha256:findings"},
		Phases: []Phase{
			{PhaseEvidence: PhaseEvidence{Name: "unit", Status: "failed", Required: true, PolicyKnown: true, Policy: PhasePolicy{Selection: "default_when_applicable", ProviderReadiness: "required_when_applicable", ProviderLifecycle: "start_if_needed", Freshness: "require_live_contract", ResultGating: "gating", Unavailable: "fail"}, DurationMS: 12000}, Findings: []Finding{{RuleID: "unit.test_failure", Severity: "error", Gating: true, Critical: true}}},
			{PhaseEvidence: PhaseEvidence{Name: "performance", Status: "passed", Optional: true, PolicyKnown: true, Policy: PhasePolicy{Selection: "explicit_only", ProviderReadiness: "best_effort", ProviderLifecycle: "start_if_needed", Freshness: "require_live_contract", ResultGating: "gating", Unavailable: "fail"}, DurationMS: 42000}, Findings: []Finding{{RuleID: "performance.legacy_hint", Severity: "warning"}}},
			{PhaseEvidence: PhaseEvidence{Name: "experience", Status: "passed", Optional: true, PolicyKnown: true, Policy: PhasePolicy{Selection: "explicit_only", ProviderReadiness: "best_effort", ProviderLifecycle: "start_if_needed", Freshness: "require_live_contract", ResultGating: "advisory", Unavailable: "advisory"}}, Findings: []Finding{{RuleID: "experience.legacy_hint", Severity: "warning"}}},
		},
	}
}

func TestReplayMissingOptionalPhaseCannotProveCoverage(t *testing.T) {
	receipt := testReceipt()
	receipt.Phases[0].Status = "passed"
	receipt.Phases[0].Findings = nil
	receipt.Phases[2].Status = "missing"
	receipt.Phases[2].Findings = nil
	now := time.Now().UTC()
	proposal := Proposal{Revision: "omit-experience", PhaseRules: []PhaseRule{{
		Phase: "experience", Enabled: false, Owner: "ux-fleet", Reason: "shadow comparison", ExpiresAt: now.Add(time.Hour),
	}}}
	report, err := Replay(receipt, proposal, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range []Evaluation{report.Baseline, report.Proposed} {
		if result.Verdict != "incomplete" || !result.EvidenceUnavailable ||
			len(result.EvidenceGaps) != 1 || result.EvidenceGaps[0] != "planned phase result missing: experience" {
			t.Fatalf("missing planned phase must remain visible under either policy: %+v", result)
		}
	}
}

func TestReplayUsesSharedPhaseOutcomeContract(t *testing.T) {
	for _, test := range []struct {
		name           string
		status         string
		resultGating   string
		unavailable    string
		wantVerdict    string
		wantInputError bool
	}{
		{name: "unknown status", status: "completed", resultGating: "advisory", unavailable: "advisory", wantInputError: true},
		{name: "optional gating failure", status: "failed", resultGating: "gating", unavailable: "fail", wantVerdict: "fail"},
		{name: "advisory failure", status: "failed", resultGating: "advisory", unavailable: "advisory", wantVerdict: "pass"},
		{name: "unavailable policy failure", status: "provider_unavailable", resultGating: "advisory", unavailable: "fail", wantVerdict: "fail"},
		{name: "unavailable policy advisory", status: "provider_unavailable", resultGating: "advisory", unavailable: "advisory", wantVerdict: "pass"},
		{name: "partial outcome", status: "skipped", resultGating: "advisory", unavailable: "partial", wantVerdict: "incomplete"},
		{name: "allowed skip", status: "skipped", resultGating: "advisory", unavailable: "skip_without_failing", wantVerdict: "pass"},
	} {
		t.Run(test.name, func(t *testing.T) {
			receipt := testReceipt()
			receipt.Identity.RunStatus = "passed"
			receipt.Phases[0].Status = "passed"
			receipt.Phases[0].Findings = nil
			phase := &receipt.Phases[1]
			phase.Status = test.status
			phase.Policy.ResultGating = phasepolicy.ResultGatingPolicy(test.resultGating)
			phase.Policy.Unavailable = phasepolicy.UnavailablePolicy(test.unavailable)
			if test.wantInputError {
				if _, err := Replay(receipt, Proposal{Revision: "status-contract"}, time.Now()); err == nil {
					t.Fatal("replay accepted an unknown phase status")
				}
				return
			}
			report, err := Replay(receipt, Proposal{Revision: "status-contract"}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if report.Baseline.Verdict != test.wantVerdict {
				t.Fatalf("verdict=%q want %q; evaluation=%+v", report.Baseline.Verdict, test.wantVerdict, report.Baseline)
			}
		})
	}
}

func TestEffectivePolicyDigestBindsFrozenPolicyAndExcludesRunOutcome(t *testing.T) {
	proposal := Proposal{Revision: "review"}
	digest := func(receipt Receipt) string {
		t.Helper()
		report, err := Replay(receipt, proposal, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return report.Baseline.PolicyDigest
	}
	baseline := digest(testReceipt())
	receipt := testReceipt()
	receipt.Identity.RunID = "another-run"
	receipt.Phases[0].Status = "passed"
	receipt.Phases[0].DurationMS++
	receipt.Phases[0].Findings = nil
	if got := digest(receipt); got != baseline {
		t.Fatalf("outcomes changed policy identity: %s != %s", got, baseline)
	}
	receipt.Phases[0].Policy.Unavailable = "advisory"
	if got := digest(receipt); got == baseline {
		t.Fatalf("changed phase policy retained digest %s", got)
	}
	receipt = testReceipt()
	receipt.Identity.DescriptorSnapshotDigest = "ds:changed"
	if got := digest(receipt); got == baseline {
		t.Fatalf("changed descriptor retained digest %s", got)
	}
}

func TestReplayReportsMissingReleaseCoverageAlongsideFailure(t *testing.T) {
	receipt := testReceipt()
	receipt.Phases[0].Status = "skipped"
	report, err := Replay(receipt, Proposal{Revision: "review"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	base := report.Baseline
	if base.Verdict != "fail" || !base.EvidenceUnavailable ||
		len(base.EvidenceGaps) != 1 || base.EvidenceGaps[0] != "required phase outcome unavailable: unit" {
		t.Fatalf("failure obscured missing coverage: %+v", base)
	}
}

func TestReplayRejectsIncompleteOrReorderedPlanProjection(t *testing.T) {
	for _, name := range []string{"missing", "extra", "reordered", "substituted"} {
		t.Run(name, func(t *testing.T) {
			receipt := testReceipt()
			switch name {
			case "missing":
				receipt.Phases = receipt.Phases[1:]
			case "extra":
				receipt.Phases = append(receipt.Phases, Phase{PhaseEvidence: PhaseEvidence{Name: "build", Status: "passed"}})
			case "reordered":
				receipt.Phases[0], receipt.Phases[1] = receipt.Phases[1], receipt.Phases[0]
			case "substituted":
				receipt.Phases[0].Name = "build"
			}
			if _, err := Replay(receipt, Proposal{Revision: "control"}, time.Now()); err == nil {
				t.Fatal("replay accepted a different phase plan")
			}
		})
	}
}

func TestReplayDoesNotTreatUnresolvedProviderErrorsAsCompleteEvidence(t *testing.T) {
	receipt := testReceipt()
	receipt.Phases[0].Status = "passed"
	receipt.Phases[0].Findings = nil
	receipt.Phases[1].Policy.ResultGating = "high_confidence_gating"
	receipt.Phases[1].Findings = []Finding{
		{RuleID: "provider.rule_one", Severity: "error"},
		{RuleID: "provider.rule_two", Severity: "error"},
	}
	now := time.Now()
	proposal := Proposal{Revision: "shadow", PhaseRules: []PhaseRule{{
		Phase: receipt.Phases[1].Name, Reason: "observe omission", Owner: "fleet", ExpiresAt: now.Add(time.Hour),
	}}}
	report, err := Replay(receipt, proposal, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, outcome := range []Evaluation{report.Baseline, report.Proposed} {
		if outcome.Verdict != "incomplete" || !outcome.EvidenceUnavailable || len(outcome.EvidenceGaps) != 1 ||
			outcome.EvidenceGaps[0] != "finding gating unverified: performance" {
			t.Fatalf("unresolved gating lost from policy evaluation: %+v", outcome)
		}
	}
}

func TestReplayUsesExplicitUnappliedProviderGateFromArtifact(t *testing.T) {
	receipt := testReceipt()
	receipt.Phases[0].Status = "passed"
	receipt.Phases[0].Findings = nil
	receipt.Phases[1].Policy.ResultGating = "high_confidence_gating"
	receipt.Phases[1].Findings = nil
	document, err := parseFindingsArtifact([]byte(`{"scenario":"web-console","runId":"run-142","phases":[{"name":"unit","findings":[]},{"name":"performance","providerGateApplied":false,"findings":[{"code":"provider.advisory_error","severity":3}]},{"name":"experience","findings":[]}]}`), "web-console", "run-142")
	if err != nil || !applyFindings(&receipt, document) {
		t.Fatalf("fixture artifact did not project: %v", err)
	}
	now := time.Now()
	report, err := Replay(receipt, Proposal{Revision: "narrow advisory", RuleGroups: []RuleGroup{{
		Name: "example", RuleIDs: []string{"provider.advisory_error"}, Reason: "shadow", Owner: "fleet", ExpiresAt: now.Add(time.Hour),
	}}}, now)
	if err != nil || report.Proposed.Verdict != "pass" || len(report.Proposed.SuppressedRuleIDs) != 1 {
		t.Fatalf("explicit non-gating finding did not replay: %+v, %v", report.Proposed, err)
	}
}

func TestReplayProtectsAttributedProviderFinding(t *testing.T) {
	receipt := testReceipt()
	receipt.Phases[0].Status = "passed"
	receipt.Phases[0].Findings = nil
	receipt.Phases[1].Policy.ResultGating = "high_confidence_gating"
	receipt.Phases[1].Findings = nil
	doc, err := parseFindingsArtifact([]byte(`{"scenario":"web-console","runId":"run-142","phases":[{"name":"unit","findings":[]},{"name":"performance","providerGateApplied":true,"providerGateFindingIds":["afid:gated"],"findings":[{"code":"provider.gated","stable_id":"afid:gated","severity":3},{"code":"provider.advisory","stable_id":"afid:other","severity":3}]},{"name":"experience","findings":[]}]}`), "web-console", "run-142")
	if err != nil || !applyFindings(&receipt, doc) {
		t.Fatalf("valid attribution did not project: %v", err)
	}
	now := time.Now()
	proposal := Proposal{Revision: "protected", RuleGroups: []RuleGroup{{
		Name: "example", RuleIDs: []string{"provider.advisory"}, Reason: "shadow", Owner: "fleet", ExpiresAt: now.Add(time.Hour),
	}}}
	report, err := Replay(receipt, proposal, now)
	if err != nil || report.Proposed.Verdict != "fail" || report.Proposed.EvidenceUnavailable ||
		len(report.Proposed.BlockingRuleIDs) != 1 || report.Proposed.BlockingRuleIDs[0] != "provider.gated" ||
		len(report.Proposed.SuppressedRuleIDs) != 1 {
		t.Fatalf("attributed gate did not preserve exact blocker: %+v, %v", report.Proposed, err)
	}
	proposal.RuleGroups[0].RuleIDs[0] = "provider.gated"
	if _, err := Replay(receipt, proposal, now); err == nil {
		t.Fatal("suppression of the actual gate occurrence was allowed")
	}
	doc.Phases[1].ProviderGateFindingIDs = []string{"afid:missing"}
	if _, ok := verifiedProviderGateFindingIDs(doc.Phases[1]); ok {
		t.Fatal("attribution accepted a missing occurrence")
	}
}
