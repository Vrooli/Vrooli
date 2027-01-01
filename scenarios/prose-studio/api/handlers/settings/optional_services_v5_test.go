package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	"github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/packages/monetization-go/accountview"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	"prose-studio/internal/prose"
)

func TestOptionalServicesLocalWriting(t *testing.T) {
	t.Run("allows local writing and settings without an account [REQ:PS-P0-043]", func(t *testing.T) {
		s := setup(t)
		if res := call(s, "GET", "defaults", ""); res.Code != http.StatusOK {
			t.Fatalf("defaults without account: %d %s", res.Code, res.Body)
		}
		if res := call(s, "PUT", "defaults", `{"voice":"amy","revision":0}`); res.Code != http.StatusOK {
			t.Fatalf("save defaults without account: %d %s", res.Code, res.Body)
		}
		studio := prose.NewStudio(prose.New(s.db))
		ctx := t.Context()
		created, err := studio.DeskWrite(ctx, prose.DeskMutation{Input: &prose.DeskNewProject{
			Title: "Private", Pieces: []prose.DeskNewPiece{{Title: "Draft", Text: "Local words."}},
		}})
		require.NoError(t, err)
		piece := created.(prose.DeskProject).Pieces[0]
		edited := "Edited locally."
		updated, err := studio.DeskWrite(ctx, prose.DeskMutation{ID: piece.ID, Generation: 1, Input: &prose.DeskEdit{Text: &edited}})
		require.NoError(t, err)
		require.Equal(t, edited, updated.(prose.DeskPiece).Text)
	})
}

func TestOptionalServicesAvailability(t *testing.T) {
	t.Run("reports verified availability from the owning service [REQ:PS-P0-043]", func(t *testing.T) {
		healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "/health", r.URL.Path)
			_, _ = w.Write([]byte(`{"status":"healthy","version":"1.2.3"}`))
		}))
		defer healthy.Close()
		var info struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}
		require.NoError(t, readHealth(context.Background(), healthy.URL+"/health", &info))
		require.Equal(t, "healthy", info.Status)
		require.Equal(t, "1.2.3", info.Version)
		unavailable := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}))
		defer unavailable.Close()
		require.ErrorContains(t, readHealth(context.Background(), unavailable.URL+"/health", &struct{}{}), "owner unavailable")
		if got, ok := trustedIntegrationID("ai-gateway"); !ok || got != "ai-gateway" {
			t.Fatalf("known integration rejected: %q %v", got, ok)
		}
		if got, ok := trustedIntegrationID("http://127.0.0.1"); ok || got != "" {
			t.Fatalf("arbitrary URL accepted as integration: %q %v", got, ok)
		}
		req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/settings/integration?id=unknown", nil)
		res := httptest.NewRecorder()
		integration(res, req)
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.Contains(t, res.Body.String(), "Unknown integration")
	})
}

func TestOptionalServicesBackup(t *testing.T) {
	t.Run("keeps credentials and running grants out of portable backups [REQ:PS-P0-043]", func(t *testing.T) {
		s := setup(t)
		_, err := s.db.Exec(`
 INSERT INTO desk_projects(owner,id,title,artwork,format,updated_at) VALUES('local','p','Private','book','book','now');
 INSERT INTO desk_pieces(owner,id,project_id,position,generation,head_id,title,format,text,words,run_id,version,updated_at) VALUES('local','d','p',0,1,'v','A','book','Portable text',2,'private-run',1,'now');
 INSERT INTO desk_versions(owner,id,piece_id,title,format,text,label,actor,created_at,parent_id,restore_id,run_id,version) VALUES('local','v','d','A','book','Portable text','First','writer','now','','','private-run',1);
 INSERT INTO desk_requests(owner,id,piece_id,base_id,run_id,created_at,status,payload) VALUES('local','q','d','v','private-run','now','pending','{"message":"edit","token":"secret-token"}');
 INSERT INTO desk_intake(owner,generation,draft) VALUES('local',1,'{"title":"Partial","text":"Draft","runId":"private-run"}');`)
		require.NoError(t, err)
		res := call(s, "GET", "backup", "")
		raw := res.Body.String()
		require.Equal(t, http.StatusOK, res.Code)
		require.Contains(t, raw, `"format":"prose-studio/library/1"`)
		require.Contains(t, raw, "Portable text")
		for _, secret := range []string{"secret-token", "private-run", "Authorization", "Bearer"} {
			require.NotContains(t, raw, secret)
		}
		restored := call(s, "POST", "restore", raw)
		require.Equal(t, http.StatusOK, restored.Code, restored.Body)
		var leaked, saved, pieces, intake int
		require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM desk_requests WHERE id!='q' AND (payload LIKE '%secret-token%' OR run_id!='')`).Scan(&leaked))
		require.Zero(t, leaked)
		require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM desk_requests WHERE id!='q' AND status='saved'`).Scan(&saved))
		require.Equal(t, 1, saved)
		require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM desk_pieces WHERE id!='d' AND run_id!=''`).Scan(&leaked))
		require.Zero(t, leaked)
		require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM desk_pieces WHERE id!='d' AND text='Portable text'`).Scan(&pieces))
		require.Equal(t, 1, pieces)
		require.NoError(t, s.db.QueryRow(`SELECT count(*) FROM desk_pieces p JOIN desk_projects j ON j.id=p.project_id WHERE j.unfiled=1 AND p.title='Partial' AND p.text='Draft' AND p.run_id=''`).Scan(&intake))
		require.Equal(t, 1, intake)
	})
}

func TestOptionalServicesPaidCompute(t *testing.T) {
	t.Run("requires a signed capped allowance and keeps paid compute at its owner [REQ:PS-P0-043]", func(t *testing.T) {
		s := setup(t)
		requireRelayInspectionOnly(t, s)
		const identity = "reader@example.invalid"
		signer, err := consumeridentity.GenerateSigner("prose-fixture", "prose-fixture", time.Minute)
		require.NoError(t, err)
		keys, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey}).JWKS()
		require.NoError(t, err)
		lease, err := entitlementclient.Sign(entitlementclient.Payload{
			UserIdentity: identity, BusinessAccountID: "selected", Status: "active", NotAfter: time.Now().Add(time.Minute),
			AppEntitlements: []entitlementclient.AppEntitlement{{AppKey: "compute-manager", BundleKey: "business_suite", Status: "active", Limits: []entitlementclient.Limit{{Key: "compute_minutes", Value: 360, BundleKey: "business_suite"}}}},
		}, signer.KeyID, signer.Private)
		require.NoError(t, err)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/business-accounts":
				fmt.Fprint(w, `{"accounts":[{"id":"selected"}]}`)
			case "/api/v1/auth/me":
				fmt.Fprintf(w, `{"user":{"email":%q}}`, identity)
			case "/api/v1/entitlements":
				_ = json.NewEncoder(w).Encode(map[string]string{"lease": lease})
			case "/.well-known/jwks.json":
				_, _ = w.Write(keys)
			default:
				http.NotFound(w, r)
			}
		}))
		defer server.Close()
		account := service{db: s.db, accountSession: func(ctx context.Context) (*accountview.View, error) {
			return accountview.Read(ctx, server.URL, "pretend-customer")
		}}
		allowed := call(account, "GET", "entitlement?business_account_id=selected", "")
		require.Equal(t, http.StatusOK, allowed.Code, allowed.Body.String())
		require.Contains(t, allowed.Body.String(), "360")
		require.NotContains(t, allowed.Body.String(), identity)
		require.NotContains(t, allowed.Body.String(), "pretend-customer")
		denied := call(account, "GET", "entitlement?business_account_id=other", "")
		require.Equal(t, http.StatusForbidden, denied.Code)
		requireOwningMeter(t, identity)
	})
}

func requireRelayInspectionOnly(t *testing.T, s service) {
	t.Helper()
	relay := s.relay(func(context.Context, string) (string, error) { return "http://127.0.0.1:1", nil })
	for _, route := range relay.Routes {
		require.False(t, route.Free)
		if route.Look {
			require.Equal(t, route.Target+":read", route.Capability)
		} else {
			require.Equal(t, "vrooli-bridge:write", route.Capability)
			require.Equal(t, "vrooli-bridge", route.Target)
		}
		require.NotEqual(t, rentalconnect.RentalServiceApplyChangeProcedure, route.Procedure)
		require.NotContains(t, route.Procedure, "PlanTask")
		require.NotContains(t, route.Procedure, "blobs")
	}
}

func requireOwningMeter(t *testing.T, identity string) {
	t.Helper()
	prose := monetization.NewGateForApp(nil, nil, "business_suite", "prose-studio").CachedMeter(identity, "compute_minutes")
	require.False(t, prose.Allowed)
	require.Equal(t, monetization.ReasonMeterUndeclared, prose.Reason)
	compute := monetization.NewGateForApp(nil, nil, "business_suite", "compute-manager").CachedMeter(identity, "compute_minutes")
	require.False(t, compute.Allowed)
	require.Equal(t, monetization.ReasonMeterRequiresAuthority, compute.Reason)
}
