package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	agentidentity "agent-manager/internal/identity"
	"agent-manager/internal/orchestration"
	coreidentity "github.com/vrooli/api-core/identity"
)

type sourceIdentityReceiptIssuerFake struct {
	orchestration.EventService
	called  int
	receipt agentidentity.CodeTaskSourceIdentityReceipt
}

func (f *sourceIdentityReceiptIssuerFake) IssueCodeTaskSourceIdentityReceipt(_ context.Context, binding agentidentity.CodeTaskSourceIdentityBinding) (agentidentity.CodeTaskSourceIdentityReceipt, error) {
	f.called++
	if f.receipt.Binding != binding {
		return agentidentity.CodeTaskSourceIdentityReceipt{}, context.Canceled
	}
	return f.receipt, nil
}

func TestIssueCodeTaskSourceIdentityReceiptRequiresSearchHubAndReturnsOnlyBoundDigests(t *testing.T) {
	h := strings.Repeat("a", 64)
	binding := agentidentity.CodeTaskSourceIdentityBinding{Purpose: agentidentity.CodeTaskSourceIdentityPurpose, RunID: "00000000-0000-4000-8000-000000000001", EventID: "00000000-0000-4000-8000-000000000002", Sequence: 4, ConversationID: "00000000-0000-4000-8000-000000000003", MessageSHA256: h, TaskSpecSHA256: h, RepositoryID: "vrooli", RepositoryRevision: strings.Repeat("b", 40), RepositoryTreeSHA256: strings.Repeat("c", 64)}
	issuer := &sourceIdentityReceiptIssuerFake{receipt: agentidentity.CodeTaskSourceIdentityReceipt{Binding: binding, ActorSubjectSHA256: strings.Repeat("d", 64), ActorSubjectDigestVersion: agentidentity.CodeTaskSourceSubjectDigestVersion, ActorIdentityReceiptID: "am-source-identity-v1:" + binding.EventID, ActorIdentityReceiptSHA256: strings.Repeat("e", 64)}}
	handler := &Handler{svc: orchestration.HandlerServices{EventService: issuer}}
	body, err := json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/code-task/source-identity-receipts", bytes.NewReader(body))
	ctx := coreidentity.WithPrincipal(req.Context(), coreidentity.Principal{Kind: coreidentity.ActorService, Subject: "search-hub", Verified: true, Scopes: []string{codeTaskSourceIdentityReadScope}})
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	handler.IssueCodeTaskSourceIdentityReceipt(rec, req)
	if rec.Code != 200 || issuer.called != 1 {
		t.Fatalf("status=%d calls=%d body=%s", rec.Code, issuer.called, rec.Body.String())
	}
	for _, forbidden := range []string{"raw-private-subject", "PRIVATE TASK BODY"} {
		if strings.Contains(rec.Body.String(), forbidden) {
			t.Fatalf("receipt leaked %q", forbidden)
		}
	}
	for _, tc := range []struct {
		name      string
		principal coreidentity.Principal
		want      int
	}{
		{"human", coreidentity.Principal{Kind: coreidentity.ActorHuman, Subject: "human", Verified: true}, 403},
		{"other service", coreidentity.Principal{Kind: coreidentity.ActorService, Subject: "other", Verified: true}, 403},
		{"unverified", coreidentity.Principal{Kind: coreidentity.ActorService, Subject: "search-hub"}, 403},
		{"missing capability", coreidentity.Principal{Kind: coreidentity.ActorService, Subject: "search-hub", Verified: true}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/api/v1/code-task/source-identity-receipts", bytes.NewReader(body))
			req = req.WithContext(coreidentity.WithPrincipal(req.Context(), tc.principal))
			rec := httptest.NewRecorder()
			handler.IssueCodeTaskSourceIdentityReceipt(rec, req)
			if rec.Code != tc.want || issuer.called != 1 {
				t.Fatalf("status=%d calls=%d", rec.Code, issuer.called)
			}
		})
	}
}

func TestIssueCodeTaskSourceIdentityReceiptRejectsUnknownBodyContent(t *testing.T) {
	issuer := &sourceIdentityReceiptIssuerFake{}
	handler := &Handler{svc: orchestration.HandlerServices{EventService: issuer}}
	req := httptest.NewRequest("POST", "/api/v1/code-task/source-identity-receipts", strings.NewReader(`{"task_body":"private"}`))
	req = req.WithContext(coreidentity.WithPrincipal(req.Context(), coreidentity.Principal{Kind: coreidentity.ActorService, Subject: "search-hub", Verified: true, Scopes: []string{codeTaskSourceIdentityReadScope}}))
	rec := httptest.NewRecorder()
	handler.IssueCodeTaskSourceIdentityReceipt(rec, req)
	if rec.Code != 400 || issuer.called != 0 {
		t.Fatalf("status=%d calls=%d body=%s", rec.Code, issuer.called, rec.Body.String())
	}
}
