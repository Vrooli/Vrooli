package wiring

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy/heldcopy_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/neighbours"
)

type receiptOwner struct {
	rpc.UnimplementedHeldCopyServiceHandler
	t *testing.T
}

func (o receiptOwner) GetRecovery(ctx context.Context, in *connect.Request[v1.GetRecoveryRequest]) (*connect.Response[v1.GetRecoveryResponse], error) {
	if _, err := authn.RequireIndependentHuman(ctx); err != nil {
		o.t.Error("receiver could not verify desktop proof")
	}
	if in.Header().Get("X-Vrooli-Local-Session") != "desktop" || in.Header().Get("Cookie") != "" || in.Header().Get("X-Forwarded-For") != "" {
		o.t.Error("forward only the owner's proof")
	}
	return connect.NewResponse(&v1.GetRecoveryResponse{Recovery: &v1.Recovery{Id: in.Msg.Id}}), nil
}

func TestRecoveryRelayRequiresPermissionAndProofBeforeWaking(t *testing.T) {
	cfg := func(scope string) authn.Config {
		return authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("desktop", scope)}}
	}
	owner := cfg(authz.MutationCapability)
	_, service := rpc.NewHeldCopyServiceHandler(receiptOwner{t: t})
	remote := httptest.NewServer(authn.Middleware(owner)(service))
	defer remote.Close()
	for _, tc := range []struct {
		name, token, extra, scope string
		allow                     bool
	}{
		{"nothing", "", "", authz.MutationCapability, false},
		{"look only", "desktop", "", "vrooli-onboarding:read", false},
		{"proof rejected by receiver", "wrong", "", authz.MutationCapability, false},
		{"foreign origin", "desktop", "Origin", authz.MutationCapability, false},
		{"agent operation", "desktop", "X-Agent-Operation-Token", authz.MutationCapability, false},
		{"agent identity", "desktop", "X-Agent-Identity-Token", authz.MutationCapability, false},
		{"independent desktop", "desktop", "", authz.MutationCapability, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reached atomic.Int32
			router := mux.NewRouter()
			mountRecovery(router, owner, neighbours.App{ID: "backup", Address: func(context.Context, string) (string, error) { reached.Add(1); return remote.URL, nil }})
			relay := httptest.NewServer(authn.Middleware(cfg(tc.scope))(router))
			defer relay.Close()
			client := rpc.NewHeldCopyServiceClient(relay.Client(), relay.URL)
			req := connect.NewRequest(&v1.GetRecoveryRequest{Id: "receipt"})
			req.Header().Set("Cookie", "never-forward=unrelated")
			if tc.token != "" {
				req.Header().Set("X-Vrooli-Local-Session", tc.token)
			}
			if tc.extra != "" {
				req.Header().Set(tc.extra, "https://elsewhere.invalid")
			}
			resp, err := client.GetRecovery(context.Background(), req)
			if !tc.allow {
				if err == nil || reached.Load() != 0 {
					t.Fatalf("expected refusal before contact, got %v after %d resolutions", err, reached.Load())
				}
				return
			}
			if err != nil || resp.Msg.GetRecovery().GetId() != "receipt" || reached.Load() != 1 {
				t.Fatalf("request was not relayed once: %v, %v, %d", resp, err, reached.Load())
			}
			r, err := relay.Client().Post(relay.URL+"/arbitrary.Method/StartRecovery", "application/json", http.NoBody)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Body.Close()
			if r.StatusCode != http.StatusNotFound || reached.Load() != 1 {
				t.Fatal("forwarded an arbitrary path")
			}
		})
	}
}
