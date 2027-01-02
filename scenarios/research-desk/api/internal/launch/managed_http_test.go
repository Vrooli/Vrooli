package launch

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
)

func TestManagedHTTPAuthenticatesAndClosesCallback(t *testing.T) {
	request := ManagedRequest{HandoffContract: handoffContractID, CommissionID: "one-window", Revision: strings.Repeat("a", 64)}
	transport := &ManagedHTTP{
		VerifyHandoff: func(context.Context, string, string, string, string) error { return nil },
		Authorization: func(context.Context) (string, error) { return "Bearer desk-service", nil },
	}
	desk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ManagedApprovalPath || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		// The production authentication middleware supplies this principal
		// after verifying the Agent Manager service credential.
		if r.Header.Get("Authorization") == "Bearer manager-service" {
			p := identity.Principal{
				Kind: identity.ActorService, Subject: "agent-manager-research-desk", Verified: true,
				Source: identity.SourceScenarioAuthenticator, Audience: "scenario-authenticator:research-desk",
				ExpiresAt: time.Now().Add(time.Minute), Scopes: []string{"research-desk:read"},
			}
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		}
		transport.Approval(w, r)
	}))
	defer desk.Close()

	callback := func(exchange managedExchange, token string) (int, ManagedApproval) {
		var approval ManagedApproval
		body, err := json.Marshal(exchange)
		if err != nil {
			t.Error(err)
			return 0, approval
		}
		req, err := http.NewRequest(http.MethodPost, desk.URL+ManagedApprovalPath, bytes.NewReader(body))
		if err != nil {
			t.Error(err)
			return 0, approval
		}
		req.Header.Set("Authorization", token)
		resp, err := desk.Client().Do(req)
		if err != nil {
			t.Error(err)
			return 0, approval
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			if err := decodeManagedJSON(resp.Body, &approval); err != nil {
				t.Error(err)
			}
		}
		return resp.StatusCode, approval
	}
	sent := make(chan managedExchange, 1)
	var ready atomic.Bool
	ready.Store(true)
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ManagedDispatchPath || r.Header.Get("Authorization") != "Bearer desk-service" {
			http.Error(w, "wrong route or credential", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]bool{"ready": ready.Load()})
			return
		}
		var exchange managedExchange
		if err := decodeManagedJSON(r.Body, &exchange); err != nil || exchange.ManagedRequest != request || exchange.CallbackID == uuid.Nil {
			t.Errorf("request = %+v, %v", exchange, err)
			http.Error(w, "bad dispatch", http.StatusBadRequest)
			return
		}
		if code, _ := callback(exchange, ""); code != http.StatusForbidden {
			t.Errorf("unauthenticated callback HTTP %d", code)
		}
		if code, approval := callback(exchange, "Bearer manager-service"); code != http.StatusOK || approval.ManagedRequest != request ||
			len(approval.AdmissionContracts) != 1 {
			t.Errorf("callback HTTP %d, approval %+v", code, approval)
		} else if raw, err := base64.StdEncoding.DecodeString(approval.AdmissionContracts[0].JSONSnapshotBase64); err != nil || string(raw) != "{\"target\": \"fixed\"}\n" {
			t.Errorf("callback changed exact snapshot bytes: %q, %v", raw, err)
		}
		sent <- exchange
		_ = json.NewEncoder(w).Encode(ManagedReceipt{ManagedRequest: request, RunID: "manager-run", SessionID: "session", ThreadID: "thread"})
	}))
	defer manager.Close()
	transport.BaseURL = func(context.Context) (string, error) { return manager.URL, nil }
	if err := transport.ReadyFor(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	receipt, err := transport.Run(context.Background(), request, func(_ context.Context, value ManagedRequest) (ManagedApproval, error) {
		raw := []byte("{\"target\": \"fixed\"}\n")
		return ManagedApproval{ManagedRequest: value, AdmissionContracts: []admissionContractWireSnapshot{{
			ContractID: "research:topic:RS1", JSONSnapshotBase64: base64.StdEncoding.EncodeToString(raw), SHA256: "digest",
		}}}, nil
	})
	if err != nil || receipt.ManagedRequest != request || receipt.RunID != "manager-run" {
		t.Fatalf("receipt = %+v, %v", receipt, err)
	}
	if code, _ := callback(<-sent, "Bearer manager-service"); code != http.StatusForbidden {
		t.Fatalf("closed callback replay HTTP %d", code)
	}
	ready.Store(false)
	if err := transport.ReadyFor(context.Background(), "", ""); err == nil {
		t.Fatal("false readiness admitted a managed launch")
	}
}

func TestManagedHTTPRefusesRedirectOutsideService(t *testing.T) {
	wrong := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed a dispatch redirect")
	}))
	defer wrong.Close()
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, wrong.URL, http.StatusTemporaryRedirect)
	}))
	defer manager.Close()
	transport := &ManagedHTTP{
		BaseURL:       func(context.Context) (string, error) { return manager.URL, nil },
		Authorization: func(context.Context) (string, error) { return "Bearer desk-service", nil },
	}
	if err := transport.ReadyFor(context.Background(), "", ""); err == nil {
		t.Fatal("redirect reported ready")
	}
	if err := decodeManagedJSON(strings.NewReader(`{"ready":true} {"ready":false}`), &struct{ Ready bool }{}); err == nil {
		t.Fatal("trailing JSON was accepted")
	}
}

func TestManagedHTTPReadinessDiagnostics(t *testing.T) {
	for _, tc := range []struct{ body, hint string }{
		{`{"ready":false,"reason":"goal_loop_disabled","error":"private"}`, "goalLoop.enabled"},
		{`{"ready":false,"reason":"callback_unavailable"}`, "agent-manager-research-desk"},
		{`{"ready":false,"reason":"goal_loop_disabled","reasons":["goal_loop_disabled","callback_unavailable","private"]}`, "goalLoop.enabled is false). Check Research Desk discovery"},
		{`{"ready":false,"reason":"native_loopback_unsupported"}`, "localhost-only"},
		{`{"ready":false,"reason":"private"}`, "HTTP 503"},
		{`{"ready":false}`, "HTTP 503"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("manager_runner") != "opencode" {
				t.Error("missing runner")
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(tc.body))
		}))
		transport := ManagedHTTP{BaseURL: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer desk-service", nil }}
		err := transport.ReadyFor(context.Background(), "opencode", "")
		server.Close()
		if err == nil || !strings.Contains(err.Error(), tc.hint) || strings.Count(err.Error(), "goalLoop.enabled") > 1 || strings.Contains(err.Error(), "private") {
			t.Errorf("body %s yielded %v", tc.body, err)
		}
	}
}

func TestHandoffPreflightRequiresMatchingWorkerAdmission(t *testing.T) {
	_, spec := readSpec([]byte(`{"manager_runner":"opencode","handoffs":[{"consumers":["AU2"]}]}`))
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"ready":true}`, false},
		{`{"ready":true,"handoff_contract":"other"}`, false},
		{`{"ready":true,"handoff_contract":"research-handoffs:v1"}`, true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("handoff_contract") != "research-handoffs:v1" || r.URL.Query().Get("manager_runner") != "opencode" {
				t.Error("missing route or contract")
			}
			w.Write([]byte(tc.body))
		}))
		transport := ManagedHTTP{BaseURL: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer desk-service", nil }}
		if err := transport.ReadyFor(t.Context(), spec.ManagerRunner, spec.HandoffContract); err == nil {
			t.Fatal("missing local verifier admitted")
		}
		transport.VerifyHandoff = func(context.Context, string, string, string, string) error { return nil }
		err := transport.ReadyFor(t.Context(), spec.ManagerRunner, spec.HandoffContract)
		server.Close()
		if (err == nil) != tc.ok {
			t.Fatalf("%s: %v", tc.body, err)
		}
	}
}
