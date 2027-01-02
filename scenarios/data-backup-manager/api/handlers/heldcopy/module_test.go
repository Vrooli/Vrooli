package heldcopy

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/heldcopy/heldcopy_v1connect"

	"data-backup-manager/internal/heldcopy"
)

func TestEachCallRequiresAnIndependentOwner(t *testing.T) {
	router := mux.NewRouter()
	Module(&heldcopy.RecoveryService{Root: t.TempDir()}, authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("desktop")}}).Mount(router)
	srv := httptest.NewServer(router)
	defer srv.Close()
	api := rpc.NewHeldCopyServiceClient(srv.Client(), srv.URL)
	ctx := context.Background()
	for _, tc := range []struct {
		name, token, other, value string
		want                      connect.Code
	}{
		{"loopback alone", "", "", "", connect.CodeUnauthenticated},
		{"wrong token", "wrong", "", "", connect.CodeUnauthenticated},
		{"cross origin", "desktop", "Origin", "https://elsewhere.invalid", connect.CodePermissionDenied},
		{"agent identity", "desktop", "X-Agent-Identity-Token", "agent", connect.CodePermissionDenied},
		{"agent operation", "desktop", "X-Agent-Operation-Token", "operation", connect.CodePermissionDenied},
		{"owner", "desktop", "", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := connect.NewRequest(&v1.GetRecoveryRequest{})
			if tc.token != "" {
				req.Header().Set("X-Vrooli-Local-Session", tc.token)
			}
			if tc.other != "" {
				req.Header().Set(tc.other, tc.value)
			}
			resp, err := api.GetRecovery(ctx, req)
			if tc.want != 0 {
				if connect.CodeOf(err) != tc.want {
					t.Fatalf("got %v, want %s", err, tc.want)
				}
			} else if err != nil || resp.Msg.Recovery != nil || !strings.Contains(resp.Header().Get("Cache-Control"), "no-store") {
				t.Fatalf("first owner receipt: %v, %v", resp, err)
			}
		})
	}
	check := func(err error) {
		t.Helper()
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("protected method: %v", err)
		}
	}
	_, err := api.DescribeCopy(ctx, connect.NewRequest(&v1.DescribeCopyRequest{}))
	check(err)
	_, err = api.ListCopy(ctx, connect.NewRequest(&v1.ListCopyRequest{}))
	check(err)
	_, err = api.StartRecovery(ctx, connect.NewRequest(&v1.StartRecoveryRequest{}))
	check(err)
	req := connect.NewRequest(&v1.DescribeCopyRequest{Folder: "relative"})
	req.Header().Set("X-Vrooli-Local-Session", "desktop")
	if _, err := api.DescribeCopy(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("wrong path: %v", err)
	}
}

func TestWireErrorNeverIncludesRepositoryDiagnostics(t *testing.T) {
	for _, err := range []error{errors.New("repository /private path"), heldcopy.ErrNotACopy{Why: "/private path"}} {
		if strings.Contains(wireError(err).Error(), "private") {
			t.Fatal("repository details were returned")
		}
	}
}
