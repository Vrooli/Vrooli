//go:build treasury_rehearsal

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"

	"treasury/handlers/x402receipt"
	"treasury/handlers/x402resource"
	"treasury/internal/ledger"
	"treasury/internal/rail/x402"
)

type journeyLedgerToken string

func (t journeyLedgerToken) Token(context.Context) (string, error) { return string(t), nil }

// The recovery vault lives only in this fixture process. It sees synthetic
// payment messages and is never connected to a credential authority.
type journeyRecovery struct {
	mu       sync.Mutex
	payloads map[string]string
}

func (v *journeyRecovery) StoreSettlementRecoveryInput(_ context.Context, id, payload string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if prior := v.payloads[id]; prior != "" && prior != payload {
		return "", errors.New("fixture payload mismatch")
	}
	v.payloads[id] = payload
	return id, nil
}
func (v *journeyRecovery) ResolveSettlementRecoveryInput(_ context.Context, id string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if value := v.payloads[id]; value != "" {
		return value, nil
	}
	return "", x402.ErrNotFound
}
func (v *journeyRecovery) DeleteSettlementRecoveryInput(_ context.Context, id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.payloads, id)
	return nil
}

// TestWebsiteOrderTreasuryServer runs Treasury's actual order authorization,
// seller outbox and receipt routes. Only the facilitator, service issuer and
// protected payload vault are local doubles.
func TestWebsiteOrderTreasuryServer(t *testing.T) {
	if os.Getenv("VROOLI_ORDER_TREASURY_JOURNEY") != "1" {
		t.Skip("LPBS journey subprocess only")
	}
	parent := bufio.NewReader(os.Stdin)
	line, err := parent.ReadBytes('\n')
	require.NoError(t, err)
	var config map[string]string
	require.NoError(t, json.Unmarshal(line, &config))
	for _, name := range []string{"ledger", "facilitator", "offers", "lpbs"} {
		u, err := url.Parse(config[name])
		require.NoError(t, err)
		require.True(t, u.Scheme == "http" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && net.ParseIP(u.Hostname()).IsLoopback())
	}
	handle := databasetest.NewSQLite(t)
	ctx := t.Context()
	require.NoError(t, database.EnsureSchemas(ctx, handle, database.SchemaProviderFunc(ledger.Schema), database.SchemaProviderFunc(x402.Schema)))
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	facilitator, err := x402.NewHTTPFacilitator(config["facilitator"], client)
	require.NoError(t, err)
	gate, err := x402.NewGate(x402.NewSQLiteInboundRepository(handle), facilitator)
	require.NoError(t, err)
	require.NoError(t, gate.SetRuntimeMode("local-fork"))
	gate.SetRecoveryVault(&journeyRecovery{payloads: make(map[string]string)})
	source, err := x402.NewOfferDeskPriceSource(config["offers"], client)
	require.NoError(t, err)
	price, err := gate.DeclareServiceOrderPrice(ctx, x402.Price{
		ResourceURL: config["lpbs"] + "/api/v1/service-orders", Description: "Isolated website verification order", MIMEType: "application/json",
		Network: "eip155:8453", Scheme: "exact", PayTo: "0x3333333333333333333333333333333333333333",
		Asset: "0x2222222222222222222222222222222222222222", AssetDecimals: 6, MaxTimeoutSeconds: 300,
		ExtraJSON: `{"assetTransferMethod":"eip3009","name":"USD Coin","version":"2"}`,
	}, source, "website-verification", 1)
	require.NoError(t, err)
	require.NotEmpty(t, price.ID)
	destination := ledger.NewDestinationStore(handle)
	require.NoError(t, destination.Set(ctx, ledger.Destination{BookID: config["book"], AccountID: config["account"], Currency: "USD", SetAt: time.Now().UTC()}))
	repo := ledger.NewSQLiteRepository(handle)
	emitter, err := ledger.NewMoneyLedgerEmitter(config["ledger"], destination, journeyLedgerToken(config["token"]), client)
	require.NoError(t, err)
	outbox := ledger.NewService(repo, emitter, time.Now)
	_, _, _, _, _, _, jwks, exchange, closeIssuer := startServiceIdentityFixture(t)
	defer closeIssuer()
	t.Setenv("VROOLI_AUTH_SCENARIO_ISSUER", "scenario-authenticator")
	t.Setenv("VROOLI_AUTH_SCENARIO_JWKS_URL", jwks)
	router := mux.NewRouter()
	x402resource.Module(gate).Mount(router)
	x402receipt.Module(repo).Mount(router)
	router.HandleFunc("/__journey/drain", func(w http.ResponseWriter, r *http.Request) {
		if err := outbox.DrainPending(r.Context()); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods("POST")
	server := httptest.NewServer(router)
	defer server.Close()
	fmt.Printf("TREASURY_URL=%s %s\n", server.URL, exchange)
	_, _ = io.Copy(io.Discard, parent)
}
