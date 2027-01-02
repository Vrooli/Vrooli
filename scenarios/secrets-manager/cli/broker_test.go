package main

import (
	"context"
	"net/http"
	"secrets-manager/cli/internal/testutil"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
	credentials "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials/credentials_v1connect"
)

// [REQ:SEC-FINISH-001]
func TestBrokerFinishForwardsWorkerIdentityAndReport(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000014"
	worker := testutil.Worker(t)
	var calls atomic.Int32
	handler := connect.NewUnaryHandler(credentialsconnect.CredentialBrokerServiceFinishAccessRequestProcedure, func(_ context.Context, req *connect.Request[credentials.FinishAccessRequestRequest]) (*connect.Response[credentials.AccessRequest], error) {
		calls.Add(1)
		if req.Msg.GetRequestId() != id || req.Msg.GetReport() != "checked preview" || req.Header().Get(cliutil.HeaderAgentIdentityToken) != worker {
			t.Error("worker, job or report lost in transit")
		}
		return connect.NewResponse(&credentials.AccessRequest{Id: id, Status: "finished"}), nil
	})
	mux := http.NewServeMux()
	mux.Handle(credentialsconnect.CredentialBrokerServiceFinishAccessRequestProcedure, handler)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	})
	server := cliapptest.NewHTTPServer(t, mux)
	t.Setenv("SECRETS_MANAGER_API_BASE", server.URL)
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"--api-base", server.URL, "broker", "finish-access-request", "--request-id", id, "--report", "checked preview", "--json"}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("expected exactly one finish request")
	}
}

// [REQ:SEC-CLI-001]
func TestBrokerTypedHumanSteps(t *testing.T) {
	worker := testutil.Worker(t)
	var asks, uses atomic.Int32
	mux := http.NewServeMux()
	check := func(p *credentials.MoneyProposal, headers http.Header) {
		if p.GetAmount() != "12.300000" || p.GetCurrency() != "USD" || p.GetPurpose() != "sandbox purchase" || p.GetCounterparty() != "example" || p.GetReference() != "test-1" || headers.Get(cliutil.HeaderAgentIdentityToken) != worker {
			t.Error("proposal or identity changed")
		}
	}
	mux.Handle(credentialsconnect.CredentialBrokerServiceRequestAccessProcedure, connect.NewUnaryHandler(credentialsconnect.CredentialBrokerServiceRequestAccessProcedure, func(_ context.Context, req *connect.Request[credentials.RequestAccessRequest]) (*connect.Response[credentials.AccessRequest], error) {
		asks.Add(1)
		switch req.Msg.GetKind() {
		case "hands":
			if req.Msg.GetSessionId() != "session-1" || req.Msg.GetOrigin() != "https://example.invalid" || req.Msg.GetProposal() != nil {
				t.Error("lost browser session or origin")
			}
		case "money":
			check(req.Msg.GetProposal(), req.Header())
			if req.Msg.GetReason() != "review invoice" || req.Msg.GetIdempotencyKey() != "retry-1" || req.Msg.GetSessionId() != "" {
				t.Error("lost request metadata")
			}
		default:
			t.Error("unexpected request kind")
		}
		return connect.NewResponse(&credentials.AccessRequest{Id: "step", Status: "pending"}), nil
	}))
	mux.Handle(credentialsconnect.CredentialBrokerServiceConsumeAccessRequestProcedure, connect.NewUnaryHandler(credentialsconnect.CredentialBrokerServiceConsumeAccessRequestProcedure, func(_ context.Context, req *connect.Request[credentials.ConsumeAccessRequestRequest]) (*connect.Response[credentials.AccessRequest], error) {
		uses.Add(1)
		check(req.Msg.GetProposal(), req.Header())
		if req.Msg.GetRequestId() != "step" || req.Msg.GetRequestDigest() != "reviewed-digest" || req.Msg.GetResult() != "simulated" {
			t.Error("receipt fields changed")
		}
		return connect.NewResponse(&credentials.AccessRequest{Id: "step", Status: "consumed"}), nil
	}))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
	})
	server := cliapptest.NewHTTPServer(t, mux)
	t.Setenv("SECRETS_MANAGER_API_BASE", server.URL)
	run := func(wantErr bool, args ...string) {
		t.Helper()
		app, err := NewApp()
		if err != nil {
			t.Fatal(err)
		}
		err = app.Run(append([]string{"--api-base", server.URL, "broker"}, args...))
		if (err != nil) != wantErr {
			t.Fatalf("unexpected command error %v", err)
		}
	}
	proposal := []string{"--amount", "12.300000", "--currency", "USD", "--purpose", "sandbox purchase", "--counterparty", "example", "--reference", "test-1", "--json"}
	run(false, append([]string{"request-access", "--kind", "money", "--reason", "review invoice", "--idempotency-key", "retry-1"}, proposal...)...)
	run(false, "request-access", "--kind", "hands", "--reason", "take over", "--session-id", "session-1", "--origin", "https://example.invalid")
	run(false, append([]string{"consume-access-request", "--request-id", "step", "--request-digest", "reviewed-digest", "--result", "simulated"}, proposal...)...)
	run(true, "request-access", "--kind", "money", "--amount", "1.00")
	run(true, append([]string{"request-access", "--kind", "money", "--session-id", "session-1"}, proposal...)...)
	run(true, "consume-access-request", "--request-id", "step", "--request-digest", "reviewed-digest", "--result", "simulated")
	if asks.Load() != 2 || uses.Load() != 1 {
		t.Fatal("unexpected RPC count")
	}
}
