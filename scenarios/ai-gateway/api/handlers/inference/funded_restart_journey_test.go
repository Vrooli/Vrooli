//go:build journey

package inference

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"ai-gateway/internal/catalog"
	"ai-gateway/internal/identity"
	internalinference "ai-gateway/internal/inference"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/consumeridentity"
	apidb "github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
)

// LPBS runs the real funded Run handler in two independent processes. Its
// fixture holds the only signing key and the only allowed provider endpoint.
// The SQL ledgers survive process exit. No service-manager call is made here.
func TestFundedRestartJourneyProcess(t *testing.T) {
	if os.Getenv("VROOLI_FUNDED_RESTART_PROCESS") != "1" {
		t.Skip("invoked by LPBS receipt restart journey")
	}
	var cfg struct{ Door, Device, Issuer, JWKS, Ledger string }
	if err := json.NewDecoder(os.Stdin).Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(cfg.Door)
	if err != nil || target.Scheme != "http" || target.Hostname() != "127.0.0.1" || target.User != nil || cfg.Device == "" || cfg.Ledger == "" {
		t.Fatal("expected a private loopback provider and ledger")
	}
	keyset, err := os.ReadFile(cfg.JWKS)
	if err != nil {
		t.Fatal(err)
	}
	cache := consumeridentity.NewCache(cfg.Issuer, 0, time.Hour, func(*http.Request) ([]byte, error) { return keyset, nil })
	verifier := identity.NewLPBSConsumerProviderWithCache(cfg.Issuer, cache)
	db, err := sql.Open("sqlite", cfg.Ledger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err = apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(internalinference.AttemptSchema)); err != nil {
		t.Fatal(err)
	}
	bundle, err := catalog.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	var roles rolecatalog.RoleCatalog
	if err = json.Unmarshal(bundle.Roles, &roles); err != nil {
		t.Fatal(err)
	}
	door := &providers.HostedDoorClient{BaseURL: cfg.Door, ResolveDeviceKey: func(context.Context) (string, error) { return cfg.Device, nil }}
	adapters := []providers.Adapter{{Provider: providers.ProviderMetered, Locality: "remote", Door: door}}
	repo, err := internalinference.NewResourceRepository(roles, adapters, internalinference.NewSQLAttemptLedger(db))
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(Deps{Service: internalinference.NewService(repo), RunCallerVerifier: verifier, RunBudgetLedger: internalinference.NewSQLRunBudgetLedger(db)}).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	fmt.Println("FUNDED_GATEWAY_URL=" + server.URL)
	_, _ = io.Copy(io.Discard, os.Stdin)
}
