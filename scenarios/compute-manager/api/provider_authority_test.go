package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"compute-manager/handlers/reconcile"
	"compute-manager/internal/server"
	"compute-manager/internal/setup"
	"compute-manager/internal/store"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	reconciliation "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/reconcile"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/reconcile/reconcile_v1connect"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/setup/setup_v1connect"
	_ "modernc.org/sqlite"
)

type accountGrant struct{}

func (accountGrant) Source() identity.AuthSource { return identity.SourceScenarioAuthenticator }
func (a accountGrant) VerifyRequest(_ context.Context, r *http.Request) (identity.Principal, error) {
	if r.Header.Get("Authorization") != "Bearer tenant" {
		return identity.Principal{}, identity.NewFailure(identity.FailureMissing, a.Source())
	}
	return identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "account", Source: a.Source(), Scopes: []string{"compute-manager:write", "compute-manager:read"}}, nil
}

func TestProviderAdministrationBoundToLocalOperator(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(store.Schema() + setup.Schema() + `INSERT INTO reconcile_findings(id,observed_at,kind,provider,provider_instance_id) VALUES('orphan','2026-12-14T12:00:00Z','unaccounted_at_provider','fake','vm-1')`); err != nil {
		t.Fatal(err)
	}
	var sweeps atomic.Int32
	m, err := reconcile.NewModuleWithRunner(db, func(context.Context) ([]*reconciliation.Finding, error) { sweeps.Add(1); return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	catalogModule := setup.NewModule(db, nil, nil)
	send := func(mode, route string) int {
		provider := authn.NewPersonalLocalProviderWithSessionToken("fixture")
		if mode == "tenant" {
			provider = accountGrant{}
		}
		handler := server.New(server.Deps{Auth: authn.Config{Providers: []authn.Provider{provider}}, Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)}, m, catalogModule).Handler()
		r := httptest.NewRequest("POST", route, bytes.NewBufferString(`{"id":"orphan","providerId":"hetzner"}`))
		r.RemoteAddr = "127.0.0.1:4000"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Connect-Protocol-Version", "1")
		switch mode {
		case "tenant":
			r.Header.Set("Authorization", "Bearer tenant")
		case "local", "agent", "remote":
			r.Header.Set("X-Vrooli-Local-Session", "fixture")
			if mode == "agent" {
				r.Header.Set("X-Agent-Identity-Token", "untrusted")
			}
			if mode == "remote" {
				r.RemoteAddr = "192.0.2.1:4000"
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	for _, mode := range []string{"anonymous", "remote", "agent", "tenant"} {
		for _, group := range [][]string{
			{rpc.ReconcileServiceRunReconciliationProcedure, rpc.ReconcileServiceListFindingsProcedure, rpc.ReconcileServiceGetFindingProcedure, rpc.ReconcileServiceQuarantineFindingProcedure},
			{catalog.SetupServiceBeginSetupStepProcedure, catalog.SetupServiceVerifyProviderProcedure, catalog.SetupServiceGetReadinessProcedure},
		} {
			for _, route := range group {
				if code := send(mode, route); code != 403 {
					t.Errorf("%s %s: got %d, want 403", mode, route, code)
				}
			}
		}
	}
	var status string
	if err := db.QueryRow("SELECT status FROM reconcile_findings WHERE id='orphan'").Scan(&status); err != nil || status != "open" || sweeps.Load() != 0 {
		t.Fatalf("unexpected effects %q %d %v", status, sweeps.Load(), err)
	}
	if code := send("anonymous", catalog.SetupServiceListProvidersProcedure); code != 200 {
		t.Errorf("catalogue: %d", code)
	}
	for _, route := range []string{rpc.ReconcileServiceRunReconciliationProcedure, rpc.ReconcileServiceQuarantineFindingProcedure, catalog.SetupServiceGetReadinessProcedure} {
		if code := send("local", route); code != 200 {
			t.Errorf("operator %s: %d", route, code)
		}
	}
	if sweeps.Load() != 1 {
		t.Fatal("operator did not run sweep")
	}
}
