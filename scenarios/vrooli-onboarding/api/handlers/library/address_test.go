package library

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	exposure "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
	"google.golang.org/protobuf/proto"
)

// tunnels is the app that publishes others, with what it published.
type tunnels struct {
	exposureconnect.UnimplementedExposureServiceHandler
	open map[string]string
}

func (s tunnels) IsExposed(_ context.Context, request *connect.Request[exposure.IsExposedRequest]) (*connect.Response[exposure.IsExposedResponse], error) {
	address := s.open[request.Msg.GetScenario()]
	return connect.NewResponse(&exposure.IsExposedResponse{Exposed: address != "", PublicUrl: address}), nil
}

func tunnelServer(t *testing.T, open map[string]string) string {
	t.Helper()
	router := http.NewServeMux()
	router.Handle(exposureconnect.NewExposureServiceHandler(tunnels{open: open}))
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return server.URL
}

// published is the resolver that every app shares, in front of a stand-in for the
// app that publishes others.
func published(t *testing.T, open map[string]string) Addresses {
	return discovery.NewResolver(discovery.ResolverConfig{StaticBaseURL: tunnelServer(t, open)})
}

// The address depends on the device that asks. One that opens nothing there is
// never given.
func TestAnAppOpensOnTheDeviceThatAsks(t *testing.T) {
	public := map[string]string{"demo": "https://demo.example.org", publisher: "https://tunnels.example.org"}
	for name, test := range map[string]struct {
		origin string
		open   map[string]string
		want   string
		says   []string
	}{
		"a program on this computer":         {want: "http://demo.test"},
		"the browser on this computer":       {origin: "http://localhost:4100", open: public, want: "http://localhost:"},
		"a phone, and the app is published":  {origin: "https://cepheus.example.org", open: public, want: "https://demo.example.org"},
		"a phone, and it is not":             {origin: "https://cepheus.example.org", open: map[string]string{publisher: "https://tunnels.example.org"}, says: []string{"not open to other devices yet", "https://tunnels.example.org"}},
		"a phone, and nothing is published":  {origin: "https://cepheus.example.org", says: []string{"not open to other devices yet", "at the computer itself"}},
		"a phone, and the address is unsafe": {origin: "https://cepheus.example.org", open: map[string]string{"demo": "http://demo.example.org"}, says: []string{"not open to other devices yet"}},
	} {
		desk := serveWith(t, nil, nil, published(t, test.open))
		request := connect.NewRequest(&libraryv1.OpenAppRequest{AppId: "demo"})
		if test.origin != "" {
			request.Header().Set("Origin", test.origin)
		}
		opened, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), request)
		if test.want != "" && (err != nil || !strings.HasPrefix(opened.Msg.GetUrl(), test.want)) {
			t.Errorf("%s: %v, %v", name, opened, err)
		}
		if test.want == "" && connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("%s: %v, %v", name, opened, err)
		}
		for _, words := range test.says {
			if !strings.Contains(err.Error(), words) {
				t.Errorf("%s: %q does not say %q", name, err, words)
			}
		}
	}
}

// Another computer answers with an address that works there. Here it is worth
// nothing, so its published one is given, or the reason.
func TestAnAppOnAnotherComputerOpensWhereItIsPublished(t *testing.T) {
	for name, open := range map[string]map[string]string{"published": {"demo": "https://demo.attic.example.org"}, "not published": nil} {
		attic, there := serve(t, "attic", nil)
		there.address = "http://localhost:4100"
		desk := serveWith(t, relay{endpoint: attic.URL, tunnels: tunnelServer(t, open)}, nil, published(t, nil))
		opened, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo"}, true))
		if want := open["demo"]; want != "" && (err != nil || opened.Msg.GetUrl() != want || opened.Msg.GetComputer().GetTarget() != "node-1") {
			t.Errorf("%s: %v, %v", name, opened, err)
		} else if want == "" && (err == nil || !strings.Contains(err.Error(), "not open to other devices yet")) {
			t.Errorf("%s: %v, %v", name, opened, err)
		}
	}
}

// pages knows one plan.
type pages struct {
	Changes
	// asked are the wishes of the last plan.
	asked *[]*libraryv1.Wish
}

func (pages) PageOf(id string) (string, bool) { return "/plan?wishes=" + id, id == "known" }

func (p pages) PlanChange(_ context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	if p.asked != nil {
		*p.asked = wishes
	}
	return &libraryv1.PlanChangeResponse{Computer: &libraryv1.Computer{Target: "local", Id: "node-1"}, PlanId: "known", PlanDigest: "x"}, nil
}

// An app that asks for a change shows a person this page. For another computer the
// page is still one of this app, here.
func TestAPlanSaysWhereAPersonSaysYes(t *testing.T) {
	attic := serveWith(t, nil, pages{}, published(t, nil))
	desk := serveWith(t, relay{endpoint: attic}, pages{}, published(t, nil))
	for target, want := range map[string]string{"local": "/plan?wishes=known", "node-1": "/plan?wishes=known&target=node-1"} {
		wish := &libraryv1.Wish{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "demo"}}}
		plan, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).PlanChange(t.Context(), ask(&libraryv1.PlanChangeRequest{Target: target, Wishes: []*libraryv1.Wish{wish}}, true))
		if err != nil || plan.Msg.GetPage() != want || plan.Msg.GetPlanDigest() != "x" {
			t.Errorf("%s: %v, %v", target, plan, err)
		}
	}
}

// asAgent makes every caller an agent.
func asAgent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(provenance.NewContext(r.Context(), provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "run-1"})))
	})
}

// Only a person may give up a copy of what they made, or set aside what they
// changed. An agent's plan is made as if it had not asked, here and elsewhere.
func TestAnAgentCannotAllowWhatAPersonHasTo(t *testing.T) {
	wishes := []*libraryv1.Wish{
		{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "demo", WithoutCopy: true}}},
		{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "demo", SetMineAside: true, WithoutCopy: true}}},
		{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: "demo", Release: "r1", WithoutCopy: true}}},
	}
	plain := []*libraryv1.Wish{
		{Wish: &libraryv1.Wish_AddApp{AddApp: &libraryv1.AddApp{AppId: "demo"}}},
		{Wish: &libraryv1.Wish_UpdateApp{UpdateApp: &libraryv1.UpdateApp{AppId: "demo"}}},
		{Wish: &libraryv1.Wish_GoBack{GoBack: &libraryv1.GoBack{AppId: "demo", Release: "r1"}}},
	}
	same := func(a, b *libraryv1.Wish) bool { return proto.Equal(a, b) }
	var asked []*libraryv1.Wish
	attic := serveWith(t, nil, pages{asked: &asked}, published(t, nil))
	person := serveWith(t, relay{endpoint: attic}, pages{asked: &asked}, published(t, nil))
	agent := serveWith(t, relay{endpoint: attic}, pages{asked: &asked}, published(t, nil), asAgent)
	for _, test := range []struct {
		desk string
		want []*libraryv1.Wish
	}{{person, wishes}, {agent, plain}} {
		for _, target := range []string{"local", "node-1"} {
			asked = nil
			_, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, test.desk).PlanChange(t.Context(), ask(&libraryv1.PlanChangeRequest{Target: target, Wishes: wishes}, true))
			if err != nil || !slices.EqualFunc(asked, test.want, same) {
				t.Errorf("%s: planned %v, want %v, %v", target, asked, test.want, err)
			}
		}
	}
}

func TestAnAgentIsToldWhereAPersonCanSayYes(t *testing.T) {
	desk := serveWith(t, nil, pages{}, published(t, map[string]string{thisApp: "https://cepheus.example.org"}), asAgent)
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk)
	for name, test := range map[string]struct{ target, plan, way string }{
		"here":              {"local", "known", "https://cepheus.example.org/plan?wishes=known"},
		"on another":        {"node-1", "known", "https://cepheus.example.org/plan?wishes=known&target=node-1"},
		"a plan of nowhere": {"local", "made-up", ""},
	} {
		_, err := client.ApplyChange(t.Context(), ask(&libraryv1.ApplyChangeRequest{Target: test.target, PlanId: test.plan, PlanDigest: "x", IdempotencyKey: "x"}, true))
		if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), authz.ErrNeedsPerson.Error()) || !strings.HasSuffix(err.Error(), test.way) {
			t.Errorf("%s: %v", name, err)
		}
		var refused *connect.Error
		if errors.As(err, &refused) && refused.Meta().Get(WayHeader) != test.way {
			t.Errorf("%s: the way is %q", name, refused.Meta().Get(WayHeader))
		}
	}
	if _, err := client.GetOverview(t.Context(), ask(&libraryv1.GetOverviewRequest{}, false)); err != nil {
		t.Errorf("an agent may not look: %v", err)
	}
}

func serveWith(t *testing.T, reacher targetproxy.Reacher, changes Changes, addresses Addresses, around ...func(http.Handler) http.Handler) string {
	t.Helper()
	service, _, state := deskLibrary(t, "desk")
	router := mux.NewRouter()
	Module(service, changes, Others{Reach: reacher, Memory: &library.Remembered{Dir: func(context.Context) (string, error) { return state, nil }}, Addresses: addresses}).Mount(router)
	var handler http.Handler = router
	for _, wrap := range around {
		handler = wrap(handler)
	}
	server := httptest.NewServer(signedIn(handler))
	t.Cleanup(server.Close)
	return server.URL
}

// A link that opens nothing on the device that asks is left out, and never costs
// the rest of the page.
func TestLogsAreLinkedWhereTheyCanBeOpened(t *testing.T) {
	logs := func(desk, target, origin string) string {
		request := ask(&libraryv1.GetAppRequest{Target: target, AppId: "demo"}, true)
		if origin != "" {
			request.Header().Set("Origin", origin)
		}
		found, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).GetApp(t.Context(), request)
		if err != nil || found.Msg.GetDetail().GetApp().GetId() != "demo" {
			t.Fatalf("GetApp = %v, %v", found, err)
		}
		return found.Msg.GetDetail().GetLogsUrl()
	}
	const phone = "https://cepheus.example.org"
	open := serveWith(t, nil, nil, published(t, map[string]string{"demo": "https://demo.example.org"}))
	if here, there := logs(open, "", ""), logs(open, "", phone); here != "http://demo.test/logs/demo" || there != "https://demo.example.org/logs/demo" {
		t.Errorf("here %q, on a phone %q", here, there)
	}
	if got := logs(serveWith(t, nil, nil, published(t, nil)), "", phone); got != "" {
		t.Errorf("a phone that cannot open it is sent to %q", got)
	}
	attic, there := serve(t, "attic", nil)
	there.address = "http://localhost:4100"
	if got := logs(serveWith(t, relay{endpoint: attic.URL, tunnels: tunnelServer(t, nil)}, nil, published(t, nil)), "node-1", ""); got != "" {
		t.Errorf("another computer's own address is given here: %q", got)
	}
}
