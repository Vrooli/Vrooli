package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
)

// TestPermissionPolicyApplyIsOneCommandOnePrompt is the WS-37 follow-up
// contract: `permission-policy apply` activates and then projects the catalog in
// one command, and the owner password step-up runs exactly once for the whole
// operation (the reload refusal and the reconcile both reuse one credential).
func TestPermissionPolicyApplyIsOneCommandOnePrompt(t *testing.T) {
	var reloadHits, reconcileHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer owner-credential" {
			w.Header().Set(cliutil.OwnerStepUpHeader, cliutil.OwnerStepUpRequired)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("verified operator required\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case apiconnect.AgentManagerServiceReloadPermissionPolicyCatalogProcedure:
			reloadHits++
			_, _ = w.Write([]byte(`{"activated":true,"status":{"ready":true,"path":"catalog.json","activeDigest":"sha256:aaa"}}`))
		case apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure:
			reconcileHits++
			_, _ = w.Write([]byte(`{"result":{"success":true,"catalogDigest":"sha256:aaa","hardEnforcementSatisfied":true}}`))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	prompts := 0
	httpClient := cliutil.NewHTTPClient(cliutil.HTTPClientOptions{})
	httpClient.SetOwnerStepUp(func(context.Context) (string, error) {
		prompts++
		return "owner-credential", nil
	})
	api := cliutil.NewAPIClient(httpClient, func() cliutil.APIBaseOptions {
		return cliutil.APIBaseOptions{DefaultBase: server.URL}
	}, nil)
	app := &App{services: NewServices(api)}

	if err := app.permissionPolicyApply(nil); err != nil {
		t.Fatalf("permission-policy apply failed: %v", err)
	}
	if reloadHits != 1 || reconcileHits != 1 {
		t.Fatalf("reload hits=%d reconcile hits=%d, want one each", reloadHits, reconcileHits)
	}
	if prompts != 1 {
		t.Fatalf("owner step-up prompts = %d, want exactly 1 for reload+reconcile", prompts)
	}
}

// TestPermissionPolicyStepsUpDespiteAStaleConfiguredCredential is the operator's
// standing rule at the CLI layer: a command that carries a credential the server
// refused must still ask for the password once instead of dead-ending on
// "verified operator required". The password-derived owner credential then
// supersedes the stale one, and the whole apply runs with a single prompt.
func TestPermissionPolicyStepsUpDespiteAStaleConfiguredCredential(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer owner-credential" {
			w.Header().Set(cliutil.OwnerStepUpHeader, cliutil.OwnerStepUpRequired)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("verified operator required\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case apiconnect.AgentManagerServiceReloadPermissionPolicyCatalogProcedure:
			_, _ = w.Write([]byte(`{"activated":true,"status":{"ready":true,"path":"catalog.json","activeDigest":"sha256:aaa"}}`))
		case apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure:
			_, _ = w.Write([]byte(`{"result":{"success":true,"catalogDigest":"sha256:aaa","hardEnforcementSatisfied":true}}`))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	prompts := 0
	httpClient := cliutil.NewHTTPClient(cliutil.HTTPClientOptions{})
	// The exact dead-end the operator hit: a configured credential the server
	// refuses must not suppress the password step-up.
	httpClient.SetToken("stale-configured-credential")
	httpClient.SetOwnerStepUp(func(context.Context) (string, error) {
		prompts++
		return "owner-credential", nil
	})
	api := cliutil.NewAPIClient(httpClient, func() cliutil.APIBaseOptions {
		return cliutil.APIBaseOptions{DefaultBase: server.URL}
	}, nil)
	app := &App{services: NewServices(api)}

	if err := app.permissionPolicyApply(nil); err != nil {
		t.Fatalf("apply with a stale configured credential failed: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("owner step-up prompts = %d, want exactly 1", prompts)
	}
}

// TestPermissionPolicyApplyRefusesAWrongPassword pins that a bad step-up still
// refuses the whole command and never reaches reconcile.
func TestPermissionPolicyApplyRefusesAWrongPassword(t *testing.T) {
	var reconcileHits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ReconcilePermissionPolicy") {
			reconcileHits++
		}
		w.Header().Set(cliutil.OwnerStepUpHeader, cliutil.OwnerStepUpRequired)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("verified operator required\n"))
	}))
	t.Cleanup(server.Close)

	httpClient := cliutil.NewHTTPClient(cliutil.HTTPClientOptions{})
	httpClient.SetOwnerStepUp(func(context.Context) (string, error) {
		return "", errors.New("operator sign-in failed: invalid email or password")
	})
	api := cliutil.NewAPIClient(httpClient, func() cliutil.APIBaseOptions {
		return cliutil.APIBaseOptions{DefaultBase: server.URL}
	}, nil)
	app := &App{services: NewServices(api)}

	if err := app.permissionPolicyApply(nil); err == nil {
		t.Fatal("apply with a wrong owner credential must refuse")
	}
	if reconcileHits != 0 {
		t.Fatalf("apply reached reconcile %d times after a failed activation, want 0", reconcileHits)
	}
}
