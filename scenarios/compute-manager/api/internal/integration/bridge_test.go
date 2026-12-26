package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/proto"

	"connectrpc.com/connect"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
)

type onboardingFixture struct {
	onboardconnect.UnimplementedOnboardServiceHandler
	request *onboardv1.StartOnboardingRequest
}

func (f *onboardingFixture) StartOnboarding(_ context.Context, req *connect.Request[onboardv1.StartOnboardingRequest]) (*connect.Response[onboardv1.StartOnboardingResponse], error) {
	f.request = proto.CloneOf(req.Msg)
	return connect.NewResponse(&onboardv1.StartOnboardingResponse{OpId: "op-1"}), nil
}

func TestStartOnboardingWithPasswordForwardsTransientCredentialAndClearsCallerBuffer(t *testing.T) {
	fixture := &onboardingFixture{}
	mux := http.NewServeMux()
	path, handler := onboardconnect.NewOnboardServiceHandler(fixture)
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := &BridgeClient{BaseURL: server.URL, Client: server.Client(), Token: func(context.Context) (string, error) { return "fixture-owner", nil }}
	password := []byte("synthetic-one-time-password")
	op, err := client.StartOnboardingWithPassword(context.Background(), "vps.example.net", "deploy", "machine-1", password)
	if err != nil {
		t.Fatal(err)
	}
	if op != "op-1" || fixture.request == nil || fixture.request.GetHost() != "vps.example.net" || fixture.request.GetUser() != "deploy" || fixture.request.GetMachineId() != "machine-1" || fixture.request.GetSshPassword() != "synthetic-one-time-password" {
		t.Fatalf("onboarding request = %#v, operation=%q", fixture.request, op)
	}
	for _, value := range password {
		if value != 0 {
			t.Fatal("caller password buffer was not cleared after use")
		}
	}
}

func TestBridgeRefusesMissingOwnerUnsafeOriginsAndRedirect(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			t.Error("followed a redirect")
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture-owner" {
			t.Error("unverified owner")
		}
		calls.Add(1)
		http.Redirect(w, r, "/redirect", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client := &BridgeClient{BaseURL: server.URL, Client: server.Client()}
	if _, _, err := client.GetOnboardingPublicKey(ctx); err == nil || calls.Load() != 0 {
		t.Fatal("missing owner contacted Bridge")
	}
	var resolutions atomic.Int32
	client.Token = func(context.Context) (string, error) { resolutions.Add(1); return "fixture-owner", nil }
	for _, origin := range []string{"http://bridge.invalid", server.URL + "?query=1", server.URL + "/extra", "https://user@bridge.invalid", ""} {
		client.BaseURL = origin
		if _, _, err := client.GetOnboardingPublicKey(ctx); err == nil || resolutions.Load() != 0 {
			t.Fatalf("resolved owner for unsafe origin %q", origin)
		}
	}
	client.BaseURL = server.URL
	if _, err := client.StartOnboarding(ctx, "192.0.2.3", "root", "machine"); err == nil || calls.Load() != 1 || resolutions.Load() != 1 {
		t.Fatal("expected exactly one authorized request")
	}
}
