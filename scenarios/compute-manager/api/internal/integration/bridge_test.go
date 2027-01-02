package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"compute-manager/internal/enroll"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
)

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
	at := server.URL
	client := &BridgeClient{Address: func(context.Context) (string, error) { return at, nil }, Client: server.Client()}
	if _, err := client.FirstBoot(ctx); err == nil || calls.Load() != 0 {
		t.Fatal("missing owner contacted Bridge")
	}
	var resolutions atomic.Int32
	client.Authorization = func(context.Context) (string, error) { resolutions.Add(1); return "Bearer fixture-owner", nil }
	for _, origin := range []string{"http://bridge.invalid", server.URL + "?query=1", server.URL + "/extra", "https://user@bridge.invalid", ""} {
		at = origin
		if _, err := client.FirstBoot(ctx); err == nil || resolutions.Load() != 0 {
			t.Fatalf("resolved owner for unsafe origin %q", origin)
		}
	}
	at = server.URL
	if _, err := client.StartOnboarding(ctx, enroll.Computer{Host: "192.0.2.3", User: "root", MachineID: "machine"}); err == nil || calls.Load() != 1 || resolutions.Load() != 1 {
		t.Fatal("expected exactly one authorized request")
	}
}

type onboard struct {
	onboardconnect.UnimplementedOnboardServiceHandler
	asked  *onboardv1.StartOnboardingRequest
	refuse error
	answer *onboardv1.StartOnboardingResponse
	dryRun string
}

func (o *onboard) StartOnboarding(_ context.Context, req *connect.Request[onboardv1.StartOnboardingRequest]) (*connect.Response[onboardv1.StartOnboardingResponse], error) {
	o.asked, o.dryRun = req.Msg, req.Header().Get("X-Dry-Run")
	if o.refuse != nil {
		return nil, o.refuse
	}
	if o.answer != nil {
		return connect.NewResponse(o.answer), nil
	}
	return connect.NewResponse(&onboardv1.StartOnboardingResponse{OpId: "op"}), nil
}

// A rented computer is joined as a found one is: with this computer's own files,
// so that nothing has to be published first. A refusal is told apart from a lost
// answer.
func TestARentalIsJoinedWithThisComputersFiles(t *testing.T) {
	bridge := &onboard{}
	_, handler := onboardconnect.NewOnboardServiceHandler(bridge)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := &BridgeClient{Address: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer fixture-owner", nil }}
	rented := enroll.Computer{Host: "203.0.113.3", Port: 40022, User: "root", MachineID: "machine", Rented: true}
	if _, err := client.StartOnboarding(t.Context(), rented); err != nil {
		t.Fatal(err)
	}
	if a := bridge.asked; a.GetSourceMode() != onboardv1.SourceMode_SOURCE_MODE_WORKING_TREE || a.GetTargetRevision() != "@cp" || a.GetSetupPreset() != "rental" || a.GetUser() != "root" || a.GetPort() != 40022 || a.GetReachabilityMode() != "ssh" {
		t.Fatalf("asked %v", a)
	}
	for code, refused := range map[connect.Code]bool{connect.CodeFailedPrecondition: true, connect.CodeInvalidArgument: true, connect.CodeInternal: false, connect.CodeUnavailable: false} {
		bridge.refuse = connect.NewError(code, errors.New("no"))
		if _, err := client.StartOnboarding(t.Context(), rented); errors.Is(err, rental.ErrRefused) != refused {
			t.Errorf("%v: %v", code, err)
		}
	}
}

// Nothing is paid for a server that cannot join. Bridge is asked with the very
// request a join would make, as a try that changes nothing, and only a clear yes
// counts: a Bridge from before rented servers could join refuses it.
func TestOnlyAClearYesLetsARentalBePaid(t *testing.T) {
	for name, tc := range map[string]struct {
		answer *onboardv1.StartOnboardingResponse
		err    error
		joins  bool
	}{
		"yes":                    {answer: &onboardv1.StartOnboardingResponse{DryRun: true}, joins: true},
		"an older Bridge":        {err: connect.NewError(connect.CodeInvalidArgument, errors.New("reachability mode must be lan, tunnel, or manual"))},
		"it cannot be reached":   {err: connect.NewError(connect.CodeUnavailable, errors.New("away"))},
		"it did not just try it": {answer: &onboardv1.StartOnboardingResponse{OpId: "op"}},
	} {
		bridge := &onboard{answer: tc.answer, refuse: tc.err}
		_, handler := onboardconnect.NewOnboardServiceHandler(bridge)
		server := httptest.NewServer(handler)
		client := &BridgeClient{Address: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer fixture-owner", nil }}
		if got := client.JoinsRented(t.Context()); got != tc.joins {
			t.Errorf("%s: joins %v", name, got)
		}
		if bridge.dryRun != "true" || bridge.asked.GetReachabilityMode() != "ssh" || bridge.asked.GetSetupPreset() != "presence" {
			t.Errorf("%s: it was asked for real, or for another way: %q %v", name, bridge.dryRun, bridge.asked)
		}
		if got := client.SendsApps(t.Context()); got != tc.joins || bridge.asked.GetSetupPreset() != "rental" || bridge.dryRun != "true" {
			t.Errorf("%s: sends apps %v, asked %v", name, got, bridge.asked)
		}
		server.Close()
	}
}
