package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	credentials "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials/credentials_v1connect"
)

// [REQ:SEC-BROKER-001]
func TestCredentialBrokerConnectContractUsesAuthorityAndRedactsResults(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("received Authorization: Bearer broker-secret"))
	}))
	defer target.Close()

	handlers := newPasswordManagerHandlers(nil)
	item, err := handlers.manager.createItem(context.Background(), "local", "personal", "local-owner", "typed-idem", createItemInput{
		Type: "api_credential", Name: "Typed broker fixture", Fields: map[string]string{"token": "broker-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	principal := "agent-run:typed-fixture"
	grant, err := handlers.manager.createGrant(context.Background(), "local", "local-owner", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: principal, SelectorMode: "current_snapshot",
		Operations: []string{"use"}, ExpiresAt: time.Now().UTC().Add(time.Hour), Target: target.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	path, transport := credentialsconnect.NewCredentialBrokerServiceHandler(newCredentialBrokerConnectHandler(handlers))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if strings.HasPrefix(r.URL.Path, path) {
			transport.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	client := credentialsconnect.NewCredentialBrokerServiceClient(server.Client(), server.URL)
	request := connect.NewRequest(&credentials.RequestAccessRequest{GrantId: grant.ID, ItemId: item.ID, Operation: "use"})
	setTypedIdentity(request, principal)
	access, err := client.RequestAccess(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if access.Msg.GetRequestedBy() != principal || access.Msg.GetStatus() != "pending" {
		t.Fatalf("access request = %+v", access.Msg)
	}
	statusRequest := connect.NewRequest(&credentials.GetAccessRequestRequest{RequestId: access.Msg.GetId()})
	setTypedIdentity(statusRequest, principal)
	status, err := client.GetAccessRequest(context.Background(), statusRequest)
	if err != nil {
		t.Fatal(err)
	}
	if status.Msg.GetId() != access.Msg.GetId() || status.Msg.GetStatus() != "pending" {
		t.Fatalf("typed access status = %+v", status.Msg)
	}

	sessionRequest := connect.NewRequest(&credentials.CreateBrokerSessionRequest{
		GrantId: grant.ID, ItemId: item.ID, TargetOrigin: target.URL, AllowInternal: true, DurationSeconds: 60,
	})
	setTypedIdentity(sessionRequest, principal)
	session, err := client.CreateBrokerSession(context.Background(), sessionRequest)
	if err != nil {
		t.Fatal(err)
	}
	if session.Msg.GetSessionToken() == "" || session.Msg.GetSecretExposure() != "brokered" {
		t.Fatalf("session = %+v", session.Msg)
	}

	operation := connect.NewRequest(&credentials.ExecuteBrokerOperationRequest{
		SessionId: session.Msg.GetSessionId(), SessionToken: session.Msg.GetSessionToken(), Method: http.MethodGet, Path: "/health",
	})
	setTypedIdentity(operation, principal)
	result, err := client.ExecuteBrokerOperation(context.Background(), operation)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(result.Msg.GetBody(), "broker-secret") || !strings.Contains(result.Msg.GetBody(), "[REDACTED]") {
		t.Fatalf("broker result leaked credential: %q", result.Msg.GetBody())
	}

	revoke := connect.NewRequest(&credentials.RevokeBrokerSessionRequest{SessionId: session.Msg.GetSessionId()})
	setTypedIdentity(revoke, principal)
	if _, err := client.RevokeBrokerSession(context.Background(), revoke); err != nil {
		t.Fatal(err)
	}
}

// [REQ:SEC-BROKER-001]
func TestCredentialBrokerConnectUsesVerifiedAgentIdentityBoundary(t *testing.T) {
	runID := uuid.NewString()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()
	identityServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["token"] != "agent-capability" {
			t.Fatalf("identity verification body = %+v, err=%v", body, err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"valid": true, "claims": map[string]string{"run_id": runID, "workspace_id": "local"}})
	}))
	defer identityServer.Close()

	handlers := newPasswordManagerHandlers(nil)
	item, err := handlers.manager.createItem(context.Background(), "local", "personal", "local-owner", "agent-boundary-idem", createItemInput{
		Type: "api_credential", Name: "Agent boundary fixture", Fields: map[string]string{"token": "boundary-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	principal := "agent-run:" + runID
	grant, err := handlers.manager.createGrant(context.Background(), "local", "local-owner", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: principal, SelectorMode: "current_snapshot",
		Operations: []string{"use"}, ExpiresAt: time.Now().UTC().Add(time.Hour), Target: target.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	path, transport := credentialsconnect.NewCredentialBrokerServiceHandler(newCredentialBrokerConnectHandler(handlers))
	wrapped := ownerAuthBoundary(transport, nil, &agentIdentityVerifier{baseURL: identityServer.URL, client: identityServer.Client()})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, path) {
			wrapped.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	client := credentialsconnect.NewCredentialBrokerServiceClient(server.Client(), server.URL)
	request := connect.NewRequest(&credentials.CreateBrokerSessionRequest{
		GrantId: grant.ID, ItemId: item.ID, TargetOrigin: target.URL, AllowInternal: true, DurationSeconds: 60,
	})
	request.Header().Set("X-Agent-Identity-Token", "agent-capability")
	request.Header().Set("X-Workspace-ID", "local")
	session, err := client.CreateBrokerSession(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if session.Msg.GetSessionId() == "" || session.Msg.GetSecretExposure() != "brokered" {
		t.Fatalf("verified agent session = %+v", session.Msg)
	}
}

func setTypedIdentity[T any](request *connect.Request[T], principal string) {
	request.Header().Set("X-Workspace-ID", "local")
	request.Header().Set("X-Actor-ID", principal)
}

// [REQ:SEC-JOB-001]
func TestConnectJobRoundTrip(t *testing.T) {
	h := newPasswordManagerHandlers(nil)
	a, b := seedAskingItem(t, h.manager), seedAskingItem(t, h.manager)
	_, handler := credentialsconnect.NewCredentialBrokerServiceHandler(newCredentialBrokerConnectHandler(h))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := credentialsconnect.NewCredentialBrokerServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	ask := func() *credentials.AccessRequest {
		t.Helper()
		request := connect.NewRequest(&credentials.RequestAccessRequest{
			Places: []*credentials.RequestedPlace{{ItemId: a.ID, Operation: "use"}, {ItemId: b.ID, Operation: "use"}},
			Reason: "check both accounts", IdempotencyKey: "job-retry", DurationSeconds: 7200,
		})
		setTypedIdentity(request, "agent-echo")
		result, err := client.RequestAccess(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		return result.Msg
	}
	job := ask()
	if job.GetId() == "" || ask().GetId() != job.GetId() || len(job.GetPlaces()) != 2 || job.GetReason() != "check both accounts" || job.GetGrantId() != "" {
		t.Fatal("typed job did not preserve scope and retry identity")
	}
	_, err := h.manager.decideAccessRequest(ctx, "local", "owner", job.GetId(), job.GetRequestDigest(), "approved", "both accounts")
	if err != nil {
		t.Fatal(err)
	}
	wait := connect.NewRequest(&credentials.WaitAccessRequestRequest{RequestId: job.GetId(), TimeoutSeconds: 1})
	setTypedIdentity(wait, "agent-echo")
	result, err := client.WaitAccessRequest(ctx, wait)
	if err != nil {
		t.Fatal(err)
	}
	approved := result.Msg.GetRequest()
	if result.Msg.GetTimedOut() || approved.GetStatus() != "approved" || len(approved.GetGrantIds()) != 2 || approved.GetDecidedAt() == nil || approved.GetDecisionReason() != "both accounts" {
		t.Fatal("typed job omitted its decision or resulting grants")
	}
	for i, place := range approved.GetPlaces() {
		if place.GetGrantId() == "" || place.GetGrantId() != approved.GetGrantIds()[i] {
			t.Fatal("missing place-to-grant binding")
		}
	}
}

// [REQ:SEC-JOB-001]
func TestConnectJobKinds(t *testing.T) {
	h := newPasswordManagerHandlers(nil)
	item := seedAskingItem(t, h.manager)
	_, handler := credentialsconnect.NewCredentialBrokerServiceHandler(newCredentialBrokerConnectHandler(h))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := credentialsconnect.NewCredentialBrokerServiceClient(server.Client(), server.URL)
	ctx := t.Context()
	const actor = "agent-fixture"
	ask := func(input *credentials.RequestAccessRequest) *credentials.AccessRequest {
		t.Helper()
		input.Reason = "test the preview"
		request := connect.NewRequest(input)
		setTypedIdentity(request, actor)
		response, err := client.RequestAccess(ctx, request)
		if err != nil {
			t.Fatal(err)
		}
		job := response.Msg
		if job.GetKind() != input.Kind || job.GetOrigin() != input.Origin || job.GetUsername() != input.Username || job.GetSensitiveAction() != input.SensitiveAction || job.GetRefusedId() != input.RefusedId || job.GetReplacesId() != input.ReplacesId || job.GetStatus() != "pending" {
			t.Fatalf("lost job metadata %+v", job)
		}
		return job
	}
	answer := func(job *credentials.AccessRequest, decision string, login jobLoginInput) *credentials.AccessRequest {
		t.Helper()
		if _, err := h.manager.answerJob(ctx, "local", "owner", job.GetId(), job.GetRequestDigest(), decision, "", "job", login); err != nil {
			t.Fatal(err)
		}
		wait := connect.NewRequest(&credentials.WaitAccessRequestRequest{RequestId: job.GetId(), TimeoutSeconds: 1})
		setTypedIdentity(wait, actor)
		answer, err := client.WaitAccessRequest(ctx, wait)
		if err != nil {
			t.Fatal(err)
		}
		if answer.Msg.GetTimedOut() != (job.GetKind() == "hands") || answer.Msg.GetRequest().GetKind() != job.GetKind() {
			t.Fatal("missing typed answer")
		}
		return answer.Msg.GetRequest()
	}
	tonight := ask(&credentials.RequestAccessRequest{Kind: "tonight", ItemId: item.ID, Operation: "use", DurationSeconds: 3600, SensitiveAction: "send"})
	if tonight.GetAlwaysAllowed() {
		t.Fatal("sensitive request offers persistent access")
	}
	revised := ask(&credentials.RequestAccessRequest{Kind: "scope_change", ReplacesId: tonight.GetId(), ItemId: item.ID, Operation: "inject"})
	refused := answer(revised, "denied", jobLoginInput{})
	if refused.GetStatus() != "denied" {
		t.Fatal("expected refusal")
	}
	proposal := &credentials.MoneyProposal{Amount: "12.50", Currency: "USD", Purpose: "Refund", Counterparty: "Example", Reference: "synthetic-42"}
	authorized := answer(ask(&credentials.RequestAccessRequest{Kind: "money", SensitiveAction: "money", Proposal: proposal}), "approved", jobLoginInput{})
	if authorized.GetStatus() != "authorized" || authorized.GetProposal().GetAmount() != "12.50" || len(authorized.GetGrantIds()) > 0 {
		t.Fatal("lost proposal or issued general grant")
	}
	consume := connect.NewRequest(&credentials.ConsumeAccessRequestRequest{RequestId: authorized.Id, RequestDigest: authorized.RequestDigest, Proposal: proposal, Result: "simulated"})
	setTypedIdentity(consume, actor)
	result, err := client.ConsumeAccessRequest(ctx, consume)
	if err != nil || result.Msg.Status != "consumed" || result.Msg.Result != "simulated" {
		t.Fatal("wrong receipt", err)
	}
	hands := answer(ask(&credentials.RequestAccessRequest{Kind: "hands", Origin: "https://example.invalid"}), "approved", jobLoginInput{})
	if hands.Status != "owner_turn" || len(hands.GrantIds) != 0 {
		t.Fatal("wrong handoff")
	}
	for _, input := range []*credentials.RequestAccessRequest{
		{Kind: "odd", RefusedId: refused.GetId()},
	} {
		got := answer(ask(input), "approved", jobLoginInput{})
		if got.GetStatus() != "acknowledged" || len(got.GetGrantIds()) != 0 || got.GetGrantId() != "" {
			t.Fatalf("acknowledgement authorized access %+v", got)
		}
	}
	for _, kind := range []string{"missing_login", "new_account"} {
		login := jobLoginInput{VaultID: "personal"}
		if kind == "missing_login" {
			login.LoginPassword = "invented password"
		}
		req := ask(&credentials.RequestAccessRequest{Kind: kind, Origin: "https://example.invalid", Username: kind + "@example.invalid"})
		got := answer(req, "approved", login)
		if got.GetStatus() != "approved" || got.GetItemId() == "" || got.GetOperation() != "inject" || len(got.GetGrantIds()) != 1 || got.GetGrantId() == "" || strings.Contains(got.String(), "invented password") {
			t.Fatal("incorrect signup receipt")
		}
	}
}
