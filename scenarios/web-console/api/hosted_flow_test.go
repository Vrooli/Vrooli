package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"web-console/internal/sessionstore"
)

type hostedVault struct {
	credentialclient.Client
	values map[string]string
}

func (v *hostedVault) Status(_ context.Context, id, field string) (credentialclient.CredentialStatus, error) {
	return credentialclient.CredentialStatus{ProviderState: "available", Configured: v.values[id+"/"+field] != ""}, nil
}
func (v *hostedVault) Provision(_ context.Context, in credentialclient.ProvisionRequest) (credentialclient.ProvisionResponse, error) {
	v.values[in.Identity+"/"+in.Field] = in.Value
	return credentialclient.ProvisionResponse{}, nil
}
func (v *hostedVault) Resolve(_ context.Context, id, field string) (string, error) {
	return v.values[id+"/"+field], nil
}
func (v *hostedVault) Delete(_ context.Context, id, field string) error {
	delete(v.values, id+"/"+field)
	return nil
}

func TestHostedFlowRestoresAndDisconnects(t *testing.T) {
	ctx := context.Background()
	sessions := sessionstore.NewInMemory()
	p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "local-user", ExpiresAt: time.Now().Add(time.Hour), Scopes: []string{"web-console:write"}}
	for _, id := range []string{"first", "second"} {
		if err := sessions.Save(ctx, sessionstore.Metadata{ID: id, Owner: p.Subject, Status: sessionstore.StatusLive}); err != nil {
			t.Fatal(err)
		}
	}
	vault := &hostedVault{values: map[string]string{}}
	secret := strings.Repeat("S", 43)
	id := strings.Repeat("A", 43)
	expiry := time.Now().Add(5 * time.Minute)
	var challenge string
	var transfer atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in lpbsidentity.HostedRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Workspace != "first" {
			t.Error("wrong workspace")
		}
		out := lpbsidentity.HostedResponse{ExpiresAt: &expiry}
		switch in.Action {
		case "begin":
			challenge = in.Challenge
			out.Status, out.RequestID = "pending", id
		case "resume":
			digest := sha256.Sum256([]byte(in.Verifier))
			if in.RequestID != id || base64.RawURLEncoding.EncodeToString(digest[:]) != challenge {
				t.Error("lost verifier")
			}
			out.Status, out.Secret = "consumed", secret
		case "summary", "disconnect":
			if in.Secret != secret || in.Verifier != "" {
				t.Error("wrong credential")
			}
			if in.Action == "summary" {
				if transfer.Swap(false) {
					if err := sessions.Save(ctx, sessionstore.Metadata{ID: "first", Owner: "replacement", Status: sessionstore.StatusLive}); err != nil {
						t.Error(err)
					}
				}
				out.Status = "connected"
				out.Summary = &lpbsidentity.HostedSummary{BalanceCredits: 42}
			} else {
				out.Status = "disconnected"
			}
		default:
			t.Error("unexpected action")
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer server.Close()
	client := hostedAccountClient{sessions: sessions, authority: server.URL, transport: server.Client().Transport, token: func(context.Context) (string, error) { return "fixture", nil }}
	call := func(workspace, action, want string) {
		t.Helper()
		f := client.flow("web-console-one", vault)
		req := httptest.NewRequest("POST", "https://console.example.test/api/v1/auth/hosted/account", strings.NewReader(`{"action":"`+action+`","workspace":"`+workspace+`"}`))
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("Origin", "https://console.example.test")
		rec := httptest.NewRecorder()
		f.ServeHTTP(rec, req.WithContext(identity.WithPrincipal(ctx, p)))
		body := rec.Body.String()
		if rec.Code != 200 || !strings.Contains(body, `"status":"`+want+`"`) || strings.Contains(body, secret) || strings.Contains(strings.ToLower(body), "verifier") || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected response for %s, status %d", action, rec.Code)
		}
		if want == "pending" && !strings.Contains(body, server.URL+"/auth/hosted#"+id) {
			t.Fatal("missing trusted approval destination")
		}
		if want == "connected" && !strings.Contains(body, `"balance_credits":"42"`) {
			t.Fatal("missing balance")
		}
	}
	call("first", "begin", "pending")
	call("second", "resume", "disconnected")
	call("first", "resume", "connected")
	call("first", "resume", "connected")
	transfer.Store(true)
	view, err := client.flow("web-console-one", vault).Run(identity.WithPrincipal(ctx, p), "first", "resume")
	if err == nil || view.Summary != nil {
		t.Fatal("returned private account facts after the session changed hands")
	}
	if err := sessions.Save(ctx, sessionstore.Metadata{ID: "first", Owner: p.Subject, Status: sessionstore.StatusLive}); err != nil {
		t.Fatal(err)
	}
	call("first", "disconnect", "disconnected")
	call("first", "resume", "disconnected")
	if len(vault.values) != 0 {
		t.Fatal("credential retained")
	}
	meta, err := sessions.Get(ctx, "first")
	if err != nil || meta.Status != sessionstore.StatusLive {
		t.Fatal("local session lost")
	}
}
