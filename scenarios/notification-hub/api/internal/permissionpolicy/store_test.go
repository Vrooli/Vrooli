package permissionpolicy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultsAreSecureAndElapsedTimeDoesNotEnableSteward(t *testing.T) {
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
	if policy.StewardChangePermissionDisabledUntil != "2026-12-17T14:50:15Z" {
		t.Fatalf("steward disabled-until = %q", policy.StewardChangePermissionDisabledUntil)
	}
	if policy.Allows(StewardActor, "permission_policy", "propose", now) {
		t.Fatal("elapsed disabled-until timestamp enabled the steward grant")
	}
	if policy.Allows(AgentActor, "decisions", "manage", now) {
		t.Fatal("unlisted agent grant did not fail closed")
	}
	if policy.Status != "steward_proposals_disabled" || policy.CatalogDigest == "" {
		t.Fatalf("policy signal fields not populated: status=%q digest=%q", policy.Status, policy.CatalogDigest)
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
	store := newTestStore(path, &now)
	_, err := store.UpdatePolicy(context.Background(), 1, "owner-1", []PermissionGrant{{PermissionID: StewardProposalPermissionID, Enabled: true}})
	if !IsKind(err, ErrorCooldownActive) {
		t.Fatalf("UpdatePolicy error = %v, want cooldown error", err)
	}
	_, err = store.UpdatePolicy(context.Background(), 2, "owner-1", []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: false}})
	if !IsKind(err, ErrorRevisionConflict) {
		t.Fatalf("UpdatePolicy error = %v, want revision conflict", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed update persisted a file: stat error=%v", err)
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
		StewardChangePermissionDisabledUntil: base.StewardChangePermissionDisabledUntil,
		Permissions:                          []Permission{steward},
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
	err := store.RecordProposal(context.Background(), "ask-disabled", 1, "steward-1", StewardActor, "owner-1", "needs permission", []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: true}})
	if !IsKind(err, ErrorPermissionDisabled) {
		t.Fatalf("RecordProposal error = %v, want disabled permission", err)
	}

	if _, err := store.UpdatePolicy(context.Background(), 1, "owner-1", []PermissionGrant{{PermissionID: StewardProposalPermissionID, Enabled: true}}); err != nil {
		t.Fatalf("enable after cooldown: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 2, "steward-1", StewardActor, "wrong-owner", "needs permission", []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: false}}); !IsKind(err, ErrorForbidden) {
		t.Fatalf("wrong recipient error = %v, want forbidden", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 2, "steward-1", StewardActor, "owner-1", "needs permission", []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: false}}); err != nil {
		t.Fatalf("RecordProposal: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 2, "steward-1", StewardActor, "owner-1", "needs permission", []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: false}}); err != nil {
		t.Fatalf("idempotent RecordProposal retry: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 2, "steward-1", StewardActor, "owner-1", "different reason", []PermissionGrant{{PermissionID: "owner.answer_decisions", Enabled: false}}); !IsKind(err, ErrorProposalConflict) {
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
		t.Fatalf("enable after cooldown: %v", err)
	}
	if err := store.RecordProposal(context.Background(), "ask-1", 2, "steward-1", StewardActor, "owner-1", "temporary access", []PermissionGrant{{PermissionID: "owner.dismiss_decisions", Enabled: false}}); err != nil {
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
