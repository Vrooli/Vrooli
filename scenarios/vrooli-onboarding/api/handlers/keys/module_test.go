package keys

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	keysv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys"
	keysconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys/keysv1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keys"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

// desk asks for one key, and counts how often a key was handed over.
type desk struct{ used int }

func (d *desk) Keys(context.Context) ([]library.KeyUse, error) {
	return []library.KeyUse{{KeyAsk: library.KeyAsk{LogicalID: "voices", Field: "value", Name: "Voices"}, WantedBy: []*libraryv1.Link{{Id: "reader", Name: "Reader"}}}}, nil
}
func (d *desk) ThisComputer() *libraryv1.Computer { return &libraryv1.Computer{Target: "local"} }
func (d *desk) Refresh()                          {}
func (d *desk) Look(context.Context, string, string) (keys.Stored, error) {
	return keys.Stored{Here: true}, nil
}
func (d *desk) Use(context.Context, string, string) (string, error) { d.used++; return "x", nil }

func client(t *testing.T, d *desk, person bool) keysconnect.KeysServiceClient {
	t.Helper()
	dir := t.TempDir()
	router := mux.NewRouter()
	Module(&keys.Service{Asked: d, Store: d, Dir: func(context.Context) (string, error) { return dir, nil }, Now: time.Now}).Mount(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if person {
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
				Kind: identity.ActorHuman, Subject: "owner", Verified: true, Scopes: []string{authz.MutationCapability}, Source: identity.SourceScenarioAuthenticator,
			}))
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return keysconnect.NewKeysServiceClient(server.Client(), server.URL)
}

func TestAnyoneMaySeeTheListAndOnlyAPersonMayTryAKey(t *testing.T) {
	d := &desk{}
	stranger := client(t, d, false)
	list, err := stranger.ListKeys(t.Context(), connect.NewRequest(&keysv1.ListKeysRequest{Target: "local"}))
	if err != nil || len(list.Msg.Keys) != 1 || list.Msg.Computer.CanChange {
		t.Fatalf("list = %v, %v", list, err)
	}
	try := connect.NewRequest(&keysv1.CheckKeyRequest{Target: "local", LogicalId: "voices"})
	if _, err := stranger.CheckKey(t.Context(), try); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a stranger = %v", err)
	}
	if _, err := client(t, d, true).CheckKey(t.Context(), try); connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), keys.ErrNoCheck.Error()) {
		t.Errorf("a key without a free check = %v", err)
	}
	unknown := connect.NewRequest(&keysv1.CheckKeyRequest{Target: "local", LogicalId: "nowhere"})
	if _, err := client(t, d, true).CheckKey(t.Context(), unknown); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("an unknown key = %v", err)
	}
	if d.used != 0 {
		t.Errorf("the key was handed over %d times", d.used)
	}
}
