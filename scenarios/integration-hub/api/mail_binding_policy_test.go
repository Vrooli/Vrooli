package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestMailBindingLifecyclePolicyIsSharedAndVersionBound(t *testing.T) {
	owner, id := "owner", "connection"
	record := ConnectionRecord{
		ID: id, Owner: owner, ConnectorID: "gmail",
		Status:        commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED,
		MailBindingID: "binding", AccountIdentity: "provider-account", AccountLabel: "owner@example.test",
		CredentialAuthorityRef: googleCandidateCredential(owner, strings.Repeat("x", 43)),
		CredentialVersion:      "version", GoogleCandidateID: strings.Repeat("x", 43), GoogleProfileID: "profile",
		Scopes:   []*commonv1.ConnectionScope{{Name: "https://www.googleapis.com/auth/gmail.readonly", Granted: true}},
		Bindings: []*commonv1.ConnectionBinding{{ScenarioSlug: "vrooli-mail", Context: "mailbox"}},
	}
	for name, mutate := range map[string]func(*ConnectionRecord){
		"disconnected":               func(r *ConnectionRecord) { r.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED },
		"wrong binding":              func(r *ConnectionRecord) { r.MailBindingID = "other" },
		"missing read scope":         func(r *ConnectionRecord) { r.Scopes[0].Granted = false },
		"wrong candidate ref":        func(r *ConnectionRecord) { r.CredentialAuthorityRef = "legacy/ref" },
		"missing credential version": func(r *ConnectionRecord) { r.CredentialVersion = "" },
		"blank credential version":   func(r *ConnectionRecord) { r.CredentialVersion = " \t" },
		"blank provider account":     func(r *ConnectionRecord) { r.AccountIdentity = " \t" },
		"blank account label":        func(r *ConnectionRecord) { r.AccountLabel = " \t" },
	} {
		candidate := record
		candidate.Scopes = []*commonv1.ConnectionScope{{Name: record.Scopes[0].Name, Granted: record.Scopes[0].Granted}}
		mutate(&candidate)
		if validMailBindingRecord(candidate, owner, id, record.MailBindingID) {
			t.Fatalf("%s accepted by shared lifecycle policy", name)
		}
	}
	if !validMailBindingRecord(record, owner, id, record.MailBindingID) {
		t.Fatal("valid current binding rejected")
	}

	blankBinding := record
	blankBinding.MailBindingID = " \t"
	if validMailBindingRecord(blankBinding, owner, id, "") {
		t.Fatal("blank stored binding passed without a requested binding ID")
	}
	if validMailBindingRecord(record, owner, id, " "+record.MailBindingID) {
		t.Fatal("padded binding ID matched the unpadded stored identity")
	}

	store, err := NewStore(filepath.Join(t.TempDir(), "connections.json"))
	if err != nil {
		t.Fatal(err)
	}
	creds := &candidateCredentials{}
	store.mu.Lock()
	store.data.Connections[connectionStoreKey(owner, id)] = record
	store.mu.Unlock()
	if _, err := NewHub(store, creds).loadCurrentMailBinding(context.Background(), owner, id, record.MailBindingID); err == nil {
		t.Fatal("binding with unavailable/version-mismatched authority accepted")
	}
	rotating := &mailBindingStatusStub{readStatus: func() CredentialStatus {
		store.mu.Lock()
		defer store.mu.Unlock()
		rotated := record
		rotated.MailBindingID = "replacement-binding"
		store.data.Connections[connectionStoreKey(owner, id)] = rotated
		return CredentialStatus{Configured: true, Version: record.CredentialVersion, ProviderState: "available"}
	}}
	if _, err := NewHub(store, rotating).loadCurrentMailBinding(context.Background(), owner, id, record.MailBindingID); err == nil {
		t.Fatal("binding replaced during the authority check was accepted")
	}
}

type mailBindingStatusStub struct {
	candidateCredentials
	readStatus func() CredentialStatus
}

func (s *mailBindingStatusStub) Status(context.Context, string, string) (CredentialStatus, error) {
	return s.readStatus(), nil
}
