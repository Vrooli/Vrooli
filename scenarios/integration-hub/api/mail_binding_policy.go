package main

import (
	"context"
	"errors"
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// errMailBindingUnavailable is deliberately shared by the internal consumers
// of the Mail binding contract. The HTTP and provider adapters translate it to
// their own boundary-specific errors.
var errMailBindingUnavailable = errors.New("current Mail binding is unavailable")

const gmailReadScope = "https://www.googleapis.com/auth/gmail.readonly"

func validMailBindingInput(owner, connection, binding string, requireBinding bool) bool {
	return strings.TrimSpace(owner) != "" && len(owner) <= 512 &&
		strings.TrimSpace(connection) != "" && len(connection) <= 128 &&
		len(binding) <= 128 && (!requireBinding || strings.TrimSpace(binding) != "")
}

// validMailBindingRecord is the metadata half of the lifecycle policy. A
// Gmail connection is usable by Mail only while it is connected, has the
// current binding identity, and still grants the read scope. Credential
// freshness is checked separately by loadCurrentMailBinding because it is an
// external authority query.
func validMailBindingRecord(record ConnectionRecord, owner, id, bindingID string) bool {
	return validMailBindingIdentity(record, owner, id, bindingID) && validMailBindingCredential(record, owner) &&
		hasMailMailboxBinding(record) && hasGrantedScope(record, gmailReadScope)
}

func validMailBindingIdentity(record ConnectionRecord, owner, id, bindingID string) bool {
	return record.Owner == owner && record.ID == id && record.ConnectorID == "gmail" &&
		record.Status == commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED &&
		strings.TrimSpace(record.MailBindingID) != "" && (bindingID == "" || record.MailBindingID == bindingID)
}

func validMailBindingCredential(record ConnectionRecord, owner string) bool {
	return strings.TrimSpace(record.CredentialVersion) != "" && strings.TrimSpace(record.AccountIdentity) != "" &&
		strings.TrimSpace(record.AccountLabel) != "" && validAttemptID(record.GoogleCandidateID) &&
		record.CredentialAuthorityRef == googleCandidateCredential(owner, record.GoogleCandidateID)
}

func hasMailMailboxBinding(record ConnectionRecord) bool {
	for _, binding := range record.Bindings {
		if binding.GetScenarioSlug() == "vrooli-mail" && binding.GetContext() == "mailbox" {
			return true
		}
	}
	return false
}

func hasGrantedScope(record ConnectionRecord, name string) bool {
	for _, s := range record.Scopes {
		if s.GetName() == name && s.GetGranted() {
			return true
		}
	}
	return false
}

// loadCurrentMailBinding is the single read-side lifecycle gate for Mail.
// Callers must use the returned snapshot for the operation and re-run this
// gate before a provider request or response is accepted.
func (h *Hub) loadCurrentMailBinding(ctx context.Context, owner, id, bindingID string) (ConnectionRecord, error) {
	if !h.mailBindingReady(owner, id) {
		return ConnectionRecord{}, errMailBindingUnavailable
	}
	record, err := h.readMailBinding(owner, id)
	if !currentMailBindingRecord(record, err, owner, id, bindingID) {
		return ConnectionRecord{}, errMailBindingUnavailable
	}
	if !h.mailBindingCredentialCurrent(ctx, record) {
		return ConnectionRecord{}, errMailBindingUnavailable
	}
	current, err := h.readMailBinding(owner, id)
	if !sameCurrentMailBinding(record, current, err, owner, id) {
		return ConnectionRecord{}, errMailBindingUnavailable
	}
	return current, nil
}

func (h *Hub) mailBindingReady(owner, id string) bool {
	return h != nil && h.store != nil && h.credentials != nil && strings.TrimSpace(owner) != "" && strings.TrimSpace(id) != ""
}

func currentMailBindingRecord(record ConnectionRecord, err error, owner, id, binding string) bool {
	return err == nil && validMailBindingRecord(record, owner, id, binding) && validProfileID(record.GoogleProfileID)
}

func sameCurrentMailBinding(expected, current ConnectionRecord, err error, owner, id string) bool {
	return err == nil && validMailBindingRecord(current, owner, id, expected.MailBindingID) && sameMailBindingRecord(expected, current)
}

func (h *Hub) readMailBinding(owner, id string) (ConnectionRecord, error) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	return h.authorizedRecord(owner, id)
}

func (h *Hub) mailBindingCredentialCurrent(ctx context.Context, record ConnectionRecord) bool {
	status, err := h.credentials.Status(ctx, record.CredentialAuthorityRef, googleRefreshField)
	return err == nil && status.Configured && status.ProviderState == "available" && status.Version == record.CredentialVersion
}

func sameMailBindingRecord(a, b ConnectionRecord) bool {
	return a.Owner == b.Owner && a.ID == b.ID && a.MailBindingID == b.MailBindingID && a.CredentialAuthorityRef == b.CredentialAuthorityRef && a.CredentialVersion == b.CredentialVersion && a.GoogleCandidateID == b.GoogleCandidateID && a.GoogleProfileID == b.GoogleProfileID && a.AccountIdentity == b.AccountIdentity && a.AccountLabel == b.AccountLabel
}
