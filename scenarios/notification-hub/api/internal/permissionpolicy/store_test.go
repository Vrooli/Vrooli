package permissionpolicy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultsAreSecureAndTheStewardMayPropose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	store := newTestStore(path, &now)
	policy, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if policy.UpdatedAt != formatTime(now) {
		t.Fatalf("default updatedAt = %q, want injected clock %q", policy.UpdatedAt, formatTime(now))
	}
	if !policy.Allows(StewardActor, "permission_policy", "propose", now) {
		t.Fatal("the steward proposal permission should be enabled by default; it is proposal-only")
	}
	if policy.Allows(AgentActor, "decisions", "manage", now) {
		t.Fatal("unlisted agent grant did not fail closed")
	}
	if policy.Status != "ready" || policy.CatalogDigest == "" {
		t.Fatalf("policy signal fields not populated: status=%q digest=%q", policy.Status, policy.CatalogDigest)
	}
	if policy.ProtectionsSuspendedUntil != "" {
		t.Fatalf("defaults must not suspend protections: %q", policy.ProtectionsSuspendedUntil)
	}
}

func TestWriteGrantAlsoAllowsReadOnlyForTheSameActorAndResource(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	policy := Policy{Permissions: []Permission{{
		ID: "agent.answer_decisions", Actor: AgentActor, Resource: "decisions",
		Action: "answer", Level: LevelWrite, Enabled: true,
	}}}
	if !policy.Allows(AgentActor, "decisions", "read", now) {
		t.Fatal("an active decision write grant must imply decision reads")
	}
	if !policy.Allows(AgentActor, "decisions", "answer", now) {
		t.Fatal("an active write grant must allow its declared write action")
	}
	if policy.Allows(AgentActor, "notifications", "read", now) {
		t.Fatal("decision write access must not imply notification reads")
	}
	if policy.Allows(OwnerActor, "decisions", "read", now) {
		t.Fatal("an agent grant must not imply owner reads")
	}
}

func TestUpdatePolicyUsesRevisionAndCooldownErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	// A permission carrying a future disabled-until cannot be enabled early.
	base, err := DefaultPolicy()
	if err != nil {
		t.Fatalf("DefaultPolicy: %v", err)
	}
	base.Revision = 1
	base.UpdatedAt = formatTime(now)
	base.UpdatedBy = "owner-1"
	for i := range base.Permissions {
		if base.Permissions[i].ID == "agent.answer_decisions" {
			base.Permissions[i].Enabled = false
			base.Permissions[i].DisabledUntil = formatTime(now.Add(24 * time.Hour))
		}
	}
	encoded, err := json.Marshal(document{Policy: base, Proposals: []Proposal{}, History: []AuditEntry{}})
	if err != nil {
		t.Fatalf("encode policy: %v", err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	store := newTestStore(path, &now)
	_, err = store.UpdatePolicy(context.Background(), 1, "owner-1", []PermissionGrant{{PermissionID: "agent.answer_decisions", Enabled: true}})
	if !IsKind(err, ErrorCooldownActive) {
		t.Fatalf("UpdatePolicy error = %v, want cooldown error", err)
	}
	_, err = store.UpdatePolicy(context.Background(), 2, "owner-1", []PermissionGrant{{PermissionID: "agent.answer_decisions", Enabled: false}})
	if !IsKind(err, ErrorRevisionConflict) {
		t.Fatalf("UpdatePolicy error = %v, want revision conflict", err)
	}
}

func TestCatalogMigrationAddsNewWriteGrantsDisabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	base, err := DefaultPolicy()
	if err != nil {
		t.Fatalf("DefaultPolicy: %v", err)
	}
	steward, ok := findPermission(base, StewardProposalPermissionID)
	if !ok {
		t.Fatal("default catalog omitted steward proposal permission")
	}
	legacy := Policy{
		Revision: 4, UpdatedAt: formatTime(now), UpdatedBy: "legacy-policy",
		Permissions: []Permission{steward},
	}
	encoded, err := json.Marshal(document{Policy: legacy, Proposals: []Proposal{}, History: []AuditEntry{}})
	if err != nil {
		t.Fatalf("encode legacy policy: %v", err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write legacy policy: %v", err)
	}
	store := newTestStore(path, &now)
	policy, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load migrated policy: %v", err)
	}
	if policy.Allows(AgentActor, "decisions", "answer", now) {
		t.Fatal("migration silently enabled a newly introduced agent write grant")
	}
	if !policy.Allows(AgentActor, "notifications", "read", now) {
		t.Fatal("migration should preserve the catalog's declared read-only default")
	}
	if policy.Revision != 5 || len(policy.History) != 1 || policy.History[0].ChangedBy != "system-catalog-migration" {
		t.Fatalf("catalog migration was not audited: revision=%d history=%+v", policy.Revision, policy.History)
	}
}

func TestProposalRequiresEnabledStewardGrantAndConfiguredOwnerRecipient(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	store := newTestStore(path, &now)
	changes := []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: true}}

	// With the steward proposal capability disabled, no proposal is accepted.
	if _, err := store.UpdatePolicy(context.Background(), 1, "owner-1", []PermissionGrant{{PermissionID: StewardProposalPermissionID, Enabled: false}}); err != nil {
		t.Fatalf("disable steward: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-disabled", 2, "steward-1", StewardActor, "owner-1", "needs permission", changes, 0); !IsKind(err, ErrorPermissionDisabled) {
		t.Fatalf("RecordProposal error = %v, want disabled permission", err)
	}

	if _, err := store.UpdatePolicy(context.Background(), 2, "owner-1", []PermissionGrant{{PermissionID: StewardProposalPermissionID, Enabled: true}}); err != nil {
		t.Fatalf("re-enable steward: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 3, "steward-1", StewardActor, "wrong-owner", "needs permission", changes, 0); !IsKind(err, ErrorForbidden) {
		t.Fatalf("wrong recipient error = %v, want forbidden", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 3, "steward-1", StewardActor, "owner-1", "needs permission", changes, 0); err != nil {
		t.Fatalf("RecordProposal: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 3, "steward-1", StewardActor, "owner-1", "needs permission", changes, 0); err != nil {
		t.Fatalf("idempotent RecordProposal retry: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 3, "steward-1", StewardActor, "owner-1", "different reason", changes, 0); !IsKind(err, ErrorProposalConflict) {
		t.Fatalf("conflicting request id error = %v, want proposal conflict", err)
	}
	proposals, err := store.Proposals(context.Background())
	if err != nil {
		t.Fatalf("Proposals: %v", err)
	}
	if len(proposals) != 1 {
		t.Fatalf("idempotent retries stored %d proposals", len(proposals))
	}
}

func TestApplyRequiresExactApprovedAskAndPersistsHistoryAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	store := newTestStore(path, &now)
	if _, err := store.UpdatePolicy(context.Background(), 1, "owner-1", []PermissionGrant{{PermissionID: StewardProposalPermissionID, Enabled: true}}); err != nil {
		t.Fatalf("enable steward: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 2, "steward-1", StewardActor, "owner-1", "temporary access", []PermissionGrant{{PermissionID: "owner.dismiss_decisions", Enabled: false}}, 0); err != nil {
		t.Fatalf("RecordProposal: %v", err)
	}
	evidence := ApprovalEvidence{
		AskID: "ask-other", Recipient: "owner-1", RequesterSource: StewardActor,
		Status: ExpectedApprovalStatus, Answer: ExpectedApprovalAnswer,
		ApprovedBy: "owner-1", ApprovedAt: formatTime(now),
	}
	if _, err := store.ApplyApprovedChange(context.Background(), "ask-1", "owner-1", evidence); !IsKind(err, ErrorApprovalRequired) {
		t.Fatalf("ApplyApprovedChange mismatch error = %v, want approval required", err)
	}
	evidence.AskID = "ask-1"
	updated, err := store.ApplyApprovedChange(context.Background(), "ask-1", "owner-1", evidence)
	if err != nil {
		t.Fatalf("ApplyApprovedChange: %v", err)
	}
	if updated.Revision != 3 || updated.Allows(OwnerActor, "decisions", "dismiss", now) {
		t.Fatalf("updated policy = %#v", updated)
	}
	if len(updated.History) != 2 || updated.History[1].ApprovalAskID != "ask-1" {
		t.Fatalf("projected history = %#v", updated.History)
	}
	proposals, err := store.Proposals(context.Background())
	if err != nil {
		t.Fatalf("Proposals: %v", err)
	}
	if len(proposals) != 1 || proposals[0].Status != ProposalApplied || proposals[0].Approval == nil || proposals[0].Approval.AskID != "ask-1" {
		t.Fatalf("proposal record = %#v", proposals)
	}
}

func TestProtectionSuspensionOpensCatalogChecksThenExpires(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	clock := now
	store := newTestStore(path, &clock)
	policy, err := store.SetProtectionsSuspension(context.Background(), 1, "owner-1", 3600, "testing the onboarding flow")
	if err != nil {
		t.Fatalf("SetProtectionsSuspension: %v", err)
	}
	if policy.Revision != 2 {
		t.Fatalf("revision = %d, want 2", policy.Revision)
	}
	if !policy.ProtectionsSuspended(now) {
		t.Fatal("a fresh suspension should be active")
	}
	// Any catalogued actor/resource/action is allowed while suspended...
	if policy.Allows(AgentActor, "decisions", "manage", now) || policy.Allows("unknown", "decisions", "answer", now) {
		t.Fatal("a window may only relax catalogued actions")
	}
	for i := range policy.Permissions {
		if policy.Permissions[i].ID == "agent.answer_decisions" {
			policy.Permissions[i].Enabled = false
		}
	}
	if !policy.Allows(AgentActor, "decisions", "answer", now) || policy.Allows(AgentActor, "decisions", "answer", now.Add(time.Hour)) {
		t.Fatal("suspension did not allow an otherwise-forbidden action")
	}
	// ...but the catalog's per-permission enabled bits are untouched.
	for _, permission := range policy.Permissions {
		if permission.ID == "owner.answer_decisions" && !permission.Enabled {
			t.Fatal("suspension must not change the catalog's enabled bits")
		}
	}
	// Time passing past the window re-closes the catalog.
	clock = now.Add(2 * time.Hour)
	loaded, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.ProtectionsSuspended(clock) {
		t.Fatal("expired suspension still active")
	}
	if loaded.Allows(AgentActor, "decisions", "manage", clock) {
		t.Fatal("expired suspension still allowed a forbidden action")
	}
	if len(loaded.History) == 0 || loaded.History[len(loaded.History)-1].ChangedBy != "owner-1" {
		t.Fatalf("suspension not audited: %+v", loaded.History)
	}
}

func TestTwoWeekSuspensionIsAllowedByDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	store := newTestStore(path, &now)
	twoWeeks := uint32((14 * 24 * time.Hour) / time.Second)
	policy, err := store.SetProtectionsSuspension(context.Background(), 1, "owner-1", twoWeeks, "repairing the permission model")
	if err != nil {
		t.Fatalf("a two-week repair window must be allowed by default: %v", err)
	}
	if !policy.ProtectionsSuspended(now.Add(13 * 24 * time.Hour)) {
		t.Fatal("two-week suspension is not active mid-window")
	}
	if policy.ProtectionsSuspended(now.Add(15 * 24 * time.Hour)) {
		t.Fatal("two-week suspension outlived its window")
	}
}

func TestSetProtectionsSuspensionValidatesBoundsReasonAndRevision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	t.Setenv(MaxProtectionSuspensionEnv, "1h")
	store := newTestStore(path, &now)
	tooLong := uint32((2 * time.Hour) / time.Second)
	if _, err := store.SetProtectionsSuspension(context.Background(), 1, "owner-1", tooLong, "too long"); !IsKind(err, ErrorInvalidRequest) {
		t.Fatalf("over-long suspension error = %v, want invalid request", err)
	}
	if _, err := store.SetProtectionsSuspension(context.Background(), 1, "owner-1", 3600, "   "); !IsKind(err, ErrorInvalidRequest) {
		t.Fatalf("missing reason error = %v, want invalid request", err)
	}
	if _, err := store.SetProtectionsSuspension(context.Background(), 99, "owner-1", 3600, "reason"); !IsKind(err, ErrorRevisionConflict) {
		t.Fatalf("revision conflict error = %v, want revision conflict", err)
	}
	if _, err := store.SetProtectionsSuspension(context.Background(), 1, "owner-1", 0, ""); err != nil {
		t.Fatalf("clearing an inactive suspension should succeed: %v", err)
	}
}

func TestStewardCanProposeAndOwnerAppliesSuspension(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	store := newTestStore(path, &now)
	if err := store.RecordProposal(context.Background(), "ask-susp", 1, "steward-1", StewardActor, "owner-1", "unblock testing", nil, 1800); err != nil {
		t.Fatalf("RecordProposal suspension: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-both", 1, "steward-1", StewardActor, "owner-1", "bad", []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: true}}, 1800); !IsKind(err, ErrorInvalidRequest) {
		t.Fatalf("grant+suspension error = %v, want invalid request", err)
	}
	evidence := ApprovalEvidence{
		AskID: "ask-susp", Recipient: "owner-1", RequesterSource: StewardActor,
		Status: ExpectedApprovalStatus, Answer: ExpectedApprovalAnswer,
		ApprovedBy: "owner-1", ApprovedAt: formatTime(now),
	}
	updated, err := store.ApplyApprovedChange(context.Background(), "ask-susp", "owner-1", evidence)
	if err != nil {
		t.Fatalf("ApplyApprovedChange: %v", err)
	}
	if !updated.ProtectionsSuspended(now) || updated.ProtectionsSuspendedReason != "unblock testing" {
		t.Fatalf("approved suspension not applied: %+v", updated)
	}
	if updated.ProtectionsSuspendedBy != "owner-1" {
		t.Fatalf("suspension attribution = %q, want the approving owner", updated.ProtectionsSuspendedBy)
	}
}

func TestDeploymentProtectionWindowSuspendsAndFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	clock := now
	store := newTestStore(path, &clock)

	t.Setenv(ProtectionsOffUntilEnv, formatTime(now.Add(14*24*time.Hour)))
	policy, err := store.Load(context.Background())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !policy.ProtectionsSuspended(now) || policy.ProtectionsSuspendedBy != "deployment" {
		t.Fatalf("deployment window not applied: %+v", policy)
	}

	// Over the ceiling, and a past instant, both fail closed to the catalog.
	t.Setenv(ProtectionsOffUntilEnv, formatTime(now.Add(40*24*time.Hour)))
	if over, _ := store.Load(context.Background()); over.ProtectionsSuspended(now) {
		t.Fatal("over-ceiling deployment window must fail closed")
	}
	t.Setenv(ProtectionsOffUntilEnv, formatTime(now.Add(-time.Hour)))
	if past, _ := store.Load(context.Background()); past.ProtectionsSuspended(now) {
		t.Fatal("past deployment window must be inactive")
	}
}

func TestCorruptPolicyReturnsCategorizedSignal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, []byte(`{"unexpected":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store := newTestStore(path, nil)
	if _, err := store.Load(context.Background()); !IsKind(err, ErrorCorruptState) {
		t.Fatalf("Load error = %v, want corrupt state", err)
	}
}

func newTestStore(path string, clock *time.Time) *Store {
	return NewStore(Options{
		ResolvePath:   func(context.Context) (string, error) { return path, nil },
		OwnerIdentity: func(context.Context) string { return "owner-1" },
		Now: func() time.Time {
			if clock == nil {
				return time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
			}
			return *clock
		},
	})
}

func TestOwnerCanEndDeploymentWindowAcrossRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "policy.json")
	t.Setenv(ProtectionsOffUntilEnv, formatTime(now.Add(14*24*time.Hour)))
	store := newTestStore(path, &now)
	changed, err := store.UpdatePolicy(ctx, 1, "owner-1", []PermissionGrant{{PermissionID: "agent.answer_decisions", Enabled: false}})
	if err != nil || !changed.ProtectionsSuspended(now) {
		t.Fatal("write hid deployment window", err)
	}
	resumed, err := store.SetProtectionsSuspension(ctx, 2, "owner-1", 0, "finished")
	if err != nil || resumed.ProtectionsSuspended(now) {
		t.Fatal("resume failed", err)
	}
	store = newTestStore(path, &now)
	if ok, err := store.IsAllowed(ctx, AgentActor, "decisions", "answer"); err != nil || ok {
		t.Fatal("deployment reopened after restart", err)
	}
	t.Setenv(ProtectionsOffUntilEnv, formatTime(now.Add(2*time.Hour)))
	if ok, err := store.IsAllowed(ctx, AgentActor, "decisions", "answer"); err != nil || !ok {
		t.Fatal("new deployment window ignored", err)
	}
}

func TestApprovalRechecksCurrentCeilingAndExpiresFromHumanAnswer(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)
	store := newTestStore(filepath.Join(t.TempDir(), "policy.json"), &now)
	t.Setenv(ProtectionsOffUntilEnv, "")
	t.Setenv(MaxProtectionSuspensionEnv, "336h")
	if err := store.RecordProposal(ctx, "window", 1, StewardActor, StewardActor, "owner-1", "repair", nil, 14*86400); err != nil {
		t.Fatal(err)
	}
	proof := ApprovalEvidence{AskID: "window", RequesterSource: StewardActor, Recipient: "owner-1", Status: ExpectedApprovalStatus, Answer: ExpectedApprovalAnswer, ApprovedBy: "owner-1", ApprovedAt: formatTime(now)}
	t.Setenv(MaxProtectionSuspensionEnv, "1h")
	if _, err := store.ApplyApprovedChange(ctx, "window", "owner-1", proof); !IsKind(err, ErrorInvalidRequest) {
		t.Fatalf("smaller ceiling: %v", err)
	}
	t.Setenv(MaxProtectionSuspensionEnv, "336h")
	now = now.Add(14 * 24 * time.Hour)
	if _, err := store.ApplyApprovedChange(ctx, "window", "owner-1", proof); !IsKind(err, ErrorInvalidRequest) {
		t.Fatalf("expired approval: %v", err)
	}
	policy, err := store.Load(ctx)
	if err != nil || policy.Revision != 1 || policy.ProtectionsSuspended(now) {
		t.Fatalf("stale approval changed policy: %v", err)
	}
}
