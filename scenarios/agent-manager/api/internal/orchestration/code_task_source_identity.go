// This file issues source identity receipts for exact completed code task events.
package orchestration

import (
	"context"
	"fmt"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/domain"
	agentidentity "agent-manager/internal/identity"
	"github.com/google/uuid"
)

// IssueCodeTaskSourceIdentityReceipt binds Agent Manager's keyed source-author
// pseudonym to the exact completed source event, exact source task digest, and
// immutable repository revision. It queries only scalar event metadata; source
// text and raw sender subject are never loaded for this receipt.
func (o *Orchestrator) IssueCodeTaskSourceIdentityReceipt(ctx context.Context, binding agentidentity.CodeTaskSourceIdentityBinding) (agentidentity.CodeTaskSourceIdentityReceipt, error) {
	if len(o.identitySecret) < 32 {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("source identity receipt key unavailable")
	}
	runID, err := uuid.Parse(binding.RunID)
	if err != nil {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("invalid run identity")
	}
	eventID, err := uuid.Parse(binding.EventID)
	if err != nil {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("invalid event identity")
	}
	run, err := o.GetStoredRun(ctx, runID)
	if err != nil {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("read source run owner: %w", err)
	}
	if run.Status != domain.RunStatusComplete || binding.Sequence > uint64(^uint64(0)>>1) {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("source run must be complete and sequence representable")
	}
	reader, ok := o.events.(event.CodeTaskSourceMetadataReader)
	if !ok {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("payload-free source identity metadata reader unavailable")
	}
	metadata, present, err := reader.GetCodeTaskSourceMetadata(ctx, runID, eventID)
	if err != nil {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("read exact source metadata: %w", err)
	}
	if !present || metadata.RunID != runID || metadata.EventID != eventID || metadata.Sequence != int64(binding.Sequence) ||
		metadata.EventType != string(domain.EventTypeMessage) || metadata.Role != "user" || metadata.Source != domain.MessageSourceOperator || metadata.EvidenceOnly ||
		metadata.ConversationID != binding.ConversationID || metadata.Sender != domain.MessageSenderPerson ||
		metadata.MessageSHA256 != binding.MessageSHA256 || metadata.MessageSHA256 != binding.TaskSpecSHA256 ||
		metadata.SenderSubjectSHA256 == "" || metadata.SenderSubjectDigestVersion != agentidentity.CodeTaskSourceSubjectDigestVersion {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, fmt.Errorf("exact operator-authored source identity evidence unavailable or mismatched")
	}
	return agentidentity.IssueCodeTaskSourceIdentityReceipt(o.identitySecret, binding, metadata.SenderSubjectSHA256)
}
