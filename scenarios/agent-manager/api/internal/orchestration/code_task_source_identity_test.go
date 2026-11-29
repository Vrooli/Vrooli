package orchestration

import (
	"context"
	"strings"
	"testing"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/domain"
	agentidentity "agent-manager/internal/identity"
	"agent-manager/internal/repository"
	"github.com/google/uuid"
)

type sourceIdentityRunRepo struct {
	repository.RunRepository
	run *domain.Run
}

func (r sourceIdentityRunRepo) Get(_ context.Context, id uuid.UUID) (*domain.Run, error) {
	if r.run.ID != id {
		return nil, domain.NewNotFoundError("Run", id)
	}
	return r.run, nil
}

type sourceIdentityEventStore struct {
	event.Store
	metadata event.Metadata
	present  bool
}

func (s sourceIdentityEventStore) GetCodeTaskSourceMetadata(_ context.Context, _, _ uuid.UUID) (event.Metadata, bool, error) {
	return s.metadata, s.present, nil
}

func TestIssueCodeTaskSourceIdentityReceiptUsesExactOwnerMetadataOnly(t *testing.T) {
	runID := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	eventID := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	conversationID := "00000000-0000-4000-8000-000000000003"
	h := strings.Repeat("a", 64)
	metadata := event.Metadata{RunID: runID, EventID: eventID, Sequence: 9, EventType: string(domain.EventTypeMessage), Role: "user", Source: domain.MessageSourceOperator, ConversationID: conversationID, Sender: domain.MessageSenderPerson, SenderSubjectSHA256: strings.Repeat("b", 64), SenderSubjectDigestVersion: agentidentity.CodeTaskSourceSubjectDigestVersion, MessageSHA256: h}
	key := []byte("0123456789abcdef0123456789abcdef")
	owner := &Orchestrator{runs: sourceIdentityRunRepo{run: &domain.Run{ID: runID, Status: domain.RunStatusComplete}}, events: sourceIdentityEventStore{metadata: metadata, present: true}, identitySecret: key}
	binding := agentidentity.CodeTaskSourceIdentityBinding{Purpose: agentidentity.CodeTaskSourceIdentityPurpose, RunID: runID.String(), EventID: eventID.String(), Sequence: 9, ConversationID: conversationID, MessageSHA256: h, TaskSpecSHA256: h, RepositoryID: "vrooli", RepositoryRevision: strings.Repeat("c", 40), RepositoryTreeSHA256: strings.Repeat("d", 64)}
	first, err := owner.IssueCodeTaskSourceIdentityReceipt(context.Background(), binding)
	if err != nil {
		t.Fatal(err)
	}
	if first.ActorSubjectSHA256 != metadata.SenderSubjectSHA256 || first.ActorIdentityReceiptID == "" || first.ActorIdentityReceiptSHA256 == "" {
		t.Fatalf("receipt incomplete: %+v", first)
	}
	changed := binding
	changed.RepositoryRevision = strings.Repeat("e", 40)
	second, err := owner.IssueCodeTaskSourceIdentityReceipt(context.Background(), changed)
	if err != nil {
		t.Fatal(err)
	}
	if second.ActorIdentityReceiptSHA256 == first.ActorIdentityReceiptSHA256 {
		t.Fatal("receipt failed to bind repo revision")
	}
	changed = binding
	changed.TaskSpecSHA256 = strings.Repeat("f", 64)
	if _, err := owner.IssueCodeTaskSourceIdentityReceipt(context.Background(), changed); err == nil {
		t.Fatal("receipt accepted task digest not equal to exact source digest")
	}
	owner.events = sourceIdentityEventStore{metadata: metadata, present: false}
	if _, err := owner.IssueCodeTaskSourceIdentityReceipt(context.Background(), binding); err == nil {
		t.Fatal("receipt accepted missing or deleted source event")
	}
	owner.events = sourceIdentityEventStore{metadata: metadata, present: true}
	owner.runs = sourceIdentityRunRepo{run: &domain.Run{ID: runID, Status: domain.RunStatusRunning}}
	if _, err := owner.IssueCodeTaskSourceIdentityReceipt(context.Background(), binding); err == nil {
		t.Fatal("receipt accepted non-complete run")
	}
}
