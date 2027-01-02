package library

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	domainlibrary "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type authorityDirectory struct{ nodes []*registryv1.Node }

func (d authorityDirectory) List(context.Context, time.Duration) ([]*registryv1.Node, error) {
	return d.nodes, nil
}

type authorityScopes map[string]string

func (s authorityScopes) DeclaredScope(scenario, procedure string) (string, bool, error) {
	value, ok := s[scenario+" "+procedure]
	return value, ok, nil
}

type countingRelay struct {
	relay
	calls     int
	launches  int
	lastAsked *libraryv1.OpenAppRequest
}

func (r *countingRelay) CallScenario(ctx context.Context, request nodereach.ScenarioRequest) ([]byte, error) {
	r.calls++
	if request.Procedure == libraryconnect.LibraryServiceOpenAppProcedure {
		r.launches++
		asked := &libraryv1.OpenAppRequest{}
		if err := proto.Unmarshal(request.Body, asked); err != nil {
			r.lastAsked = nil
		} else {
			r.lastAsked = asked
		}
	}
	return r.relay.CallScenario(ctx, request)
}

func sharedAuthorityServer(t *testing.T, relay targetproxy.Reacher, authority *targetproxy.Authority) string {
	t.Helper()
	service, _, state := deskLibrary(t, "desk")
	return mountLibraryServer(t, service, state, relay, authority)
}

func mountLibraryServer(t *testing.T, service *domainlibrary.Library, state string, relay targetproxy.Reacher, authority *targetproxy.Authority) string {
	t.Helper()
	router := mux.NewRouter()
	Module(service, nil, Others{
		Reach: relay,
		Memory: &domainlibrary.Remembered{
			Dir: func(context.Context) (string, error) { return state, nil },
			Now: func() time.Time { return time.Unix(1_800_000_000, 0) },
		},
		Addresses: published(t, nil),
		Authority: authority,
	}).Mount(router)
	server := httptest.NewServer(signedIn(router))
	t.Cleanup(server.Close)
	return server.URL
}

func authorityFor(nodes []*registryv1.Node, scopes authorityScopes) *targetproxy.Authority {
	return &targetproxy.Authority{Directory: authorityDirectory{nodes: nodes}, Catalog: scopes}
}

func onlineNode(id string, scopes ...string) *registryv1.Node {
	return &registryv1.Node{
		Id: id, Name: id, Os: "linux", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE, Scopes: scopes,
	}
}

func TestOrdinaryRemoteOpenDoesNotRequireSharedDataGrant(t *testing.T) {
	attic, there := serve(t, "attic", nil)
	there.address = "http://localhost:4100"
	relay := &countingRelay{relay: relay{endpoint: attic.URL, tunnels: tunnelServer(t, map[string]string{"demo": "https://demo.shared.example"})}}
	desk := sharedAuthorityServer(t, relay, authorityFor([]*registryv1.Node{onlineNode("node-1", "vrooli:read", "vrooli-bridge:read")}, authorityScopes{}))
	opened, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo"}, true))
	if err != nil {
		t.Fatal(err)
	}
	if opened.Msg.GetUrl() != "https://demo.shared.example" || opened.Msg.GetComputer().GetTarget() != "node-1" || relay.launches != 1 {
		t.Fatalf("ordinary remote open = %v launches=%d", opened.Msg, relay.launches)
	}
	if relay.lastAsked == nil || relay.lastAsked.GetSharedDataset() {
		t.Fatalf("ordinary remote launch requested shared data: %v", relay.lastAsked)
	}
}

func TestSharedDataOpenRoutesOnlyToPublishedCanonicalHost(t *testing.T) {
	attic, there := serve(t, "attic", nil)
	there.address = "http://localhost:4100"
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	relay := &countingRelay{relay: relay{endpoint: attic.URL, tunnels: tunnelServer(t, map[string]string{"demo": "https://demo.shared.example"})}}
	desk := sharedAuthorityServer(t, relay, authorityFor([]*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}, authorityScopes{"demo " + watch: "demo:read"}))
	opened, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo", SharedDataset: true}, true))
	if err != nil {
		t.Fatal(err)
	}
	if opened.Msg.GetUrl() != "https://demo.shared.example" || opened.Msg.GetComputer().GetTarget() != "node-1" || opened.Msg.GetComputer().GetId() != "node-1" {
		t.Fatalf("accepted shared launch = %v", opened.Msg)
	}
	if relay.launches != 1 {
		t.Fatalf("Bridge launches = %d, want one governed OpenApp", relay.launches)
	}
	if relay.lastAsked == nil || relay.lastAsked.GetSharedDataset() {
		t.Fatalf("forwarded launch retained origin-only shared directive: %v", relay.lastAsked)
	}
}

func TestSharedDataOpenDeniesBeforeBridgeAndStart(t *testing.T) {
	attic, there := serve(t, "attic", nil)
	there.address = "http://localhost:4100"
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	for name, test := range map[string]struct {
		target    string
		authority *targetproxy.Authority
		code      connect.Code
		noLaunch  bool
	}{
		"local host":                 {target: "local", authority: authorityFor([]*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}, authorityScopes{"demo " + watch: "demo:read"}), code: connect.CodeFailedPrecondition, noLaunch: true},
		"missing authority":          {target: "node-1", authority: nil, code: connect.CodeUnavailable, noLaunch: true},
		"missing directory":          {target: "node-1", authority: &targetproxy.Authority{Catalog: authorityScopes{"demo " + watch: "demo:read"}}, code: connect.CodeUnavailable, noLaunch: true},
		"inventory permission alone": {target: "node-1", authority: authorityFor([]*registryv1.Node{onlineNode("node-1", "vrooli:read", "vrooli-bridge:read", "vrooli-onboarding:write")}, authorityScopes{"demo " + watch: "demo:read"}), code: connect.CodePermissionDenied, noLaunch: true},
		"missing bridge transport":   {target: "node-1", authority: authorityFor([]*registryv1.Node{onlineNode("node-1", "demo:read")}, authorityScopes{"demo " + watch: "demo:read"}), code: connect.CodePermissionDenied, noLaunch: true},
		"app does not declare scope": {target: "node-1", authority: authorityFor([]*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}, authorityScopes{}), code: connect.CodePermissionDenied, noLaunch: true},
		"revoked host":               {target: "node-1", authority: authorityFor([]*registryv1.Node{{Id: "node-1", Name: "node-1", Status: registryv1.NodeStatus_NODE_STATUS_ONLINE, Online: true, RevokedAt: timestamppb.Now(), Scopes: []string{"demo:read", "vrooli-bridge:read"}}}, authorityScopes{"demo " + watch: "demo:read"}), code: connect.CodeFailedPrecondition, noLaunch: true},
		"offline host":               {target: "node-1", authority: authorityFor([]*registryv1.Node{{Id: "node-1", Status: registryv1.NodeStatus_NODE_STATUS_OFFLINE, Scopes: []string{"demo:read", "vrooli-bridge:read"}}}, authorityScopes{"demo " + watch: "demo:read"}), code: connect.CodeFailedPrecondition, noLaunch: true},
		"unpublished host":           {target: "node-1", authority: authorityFor([]*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}, authorityScopes{"demo " + watch: "demo:read"}), code: connect.CodeFailedPrecondition, noLaunch: true},
	} {
		t.Run(name, func(t *testing.T) {
			tunnels := map[string]string{"demo": "https://demo.shared.example"}
			if name == "unpublished host" {
				tunnels = nil
			}
			relay := &countingRelay{relay: relay{endpoint: attic.URL, tunnels: tunnelServer(t, tunnels)}}
			desk := sharedAuthorityServer(t, relay, test.authority)
			_, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: test.target, AppId: "demo", SharedDataset: true}, true))
			if connect.CodeOf(err) != test.code {
				t.Fatalf("denied launch = %v, want %s", err, test.code)
			}
			if test.noLaunch && relay.launches != 0 {
				t.Fatalf("denied launch reached OpenApp %d times", relay.launches)
			}
		})
	}
}

func TestSharedDataOpenRejectsUnsafePublishedDestinations(t *testing.T) {
	attic, there := serve(t, "attic", nil)
	there.address = "http://localhost:4100"
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	for _, destination := range []string{
		"http://demo.example.org",
		"https://localhost/demo",
		"https://127.0.0.1/demo",
		"https://10.0.0.8/demo",
		"https://192.168.1.4/demo",
		"https://169.254.1.4/demo",
		"https://user:pass@demo.example.org",
	} {
		relay := &countingRelay{relay: relay{endpoint: attic.URL, tunnels: tunnelServer(t, map[string]string{"demo": destination})}}
		desk := sharedAuthorityServer(t, relay, authorityFor([]*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}, authorityScopes{"demo " + watch: "demo:read"}))
		_, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo", SharedDataset: true}, true))
		if connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("%s: %v, want refused shared destination", destination, err)
		}
		if relay.launches != 0 {
			t.Errorf("%s: unsafe destination started app %d times", destination, relay.launches)
		}
	}
}

func TestSharedDataOpenRejectsRemoteDesktopWindowAndWrongHost(t *testing.T) {
	host := "node-1"
	route := sharedRoute{host: host, app: "demo", published: "https://demo.shared.example"}
	opened := &libraryv1.OpenAppResponse{Computer: &libraryv1.Computer{Id: host, Target: host}, DesktopWindow: true, Url: "http://localhost:4100"}
	if _, err := route.answer(t.Context(), nil, nil, opened, ""); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("desktop window = %v, want failed precondition", err)
	}
	wrong := &libraryv1.OpenAppResponse{Computer: &libraryv1.Computer{Id: "node-2", Target: host}, Url: "https://demo.shared.example"}
	if _, err := route.answer(t.Context(), nil, nil, wrong, ""); connect.CodeOf(err) != connect.CodeDataLoss {
		t.Fatalf("wrong host = %v, want data loss", err)
	}
}

type plannerComputer struct {
	state controlplane.State
	url   string
}

func (c *plannerComputer) Apps(context.Context) ([]controlplane.App, error) {
	return []controlplane.App{{ID: "personal-planner", Mode: operatorstate.ModeAlwaysOn, State: c.state, URL: c.url}}, nil
}
func (*plannerComputer) Engines(context.Context) ([]controlplane.Engine, error) { return nil, nil }
func (*plannerComputer) Library(context.Context) (appinstall.Library, error) {
	return appinstall.Library{}, nil
}
func (c *plannerComputer) Wake(_ context.Context, id string) (controlplane.Woken, error) {
	if id != "personal-planner" {
		return controlplane.Woken{}, controlplane.ErrPutAway
	}
	return controlplane.Woken{App: id, State: controlplane.StateRunning, URL: c.url}, nil
}

func TestSharedDataOpenInProcessWithRealCatalogAndLeasedGrant(t *testing.T) {
	root, err := repocontract.FindRepoRootFromEnvOrCWD()
	if err != nil {
		t.Skipf("repository root unavailable: %v", err)
	}
	catalog, err := scopecatalog.BuildResilient(root)
	if err != nil {
		t.Fatal(err)
	}
	// A real library fixture for personal-planner, whose real CLI manifest
	// declares change-feed watch as an effect-read omission.
	service, state := plannerLibrary(t, "desk", "", "")
	remoteService, _ := plannerLibrary(t, "attic", "node-1", "http://planner.test")
	remoteRouter := mux.NewRouter()
	Module(remoteService, nil, Others{Memory: &domainlibrary.Remembered{Dir: func(context.Context) (string, error) { return t.TempDir(), nil }}}).Mount(remoteRouter)
	attic := httptest.NewServer(signedIn(remoteRouter))
	t.Cleanup(attic.Close)
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	if scope, ok, err := (targetproxy.Catalog{Scopes: catalog}).DeclaredScope("personal-planner", watch); err != nil || !ok || scope != "personal-planner:read" {
		t.Fatalf("real catalog watch scope = %q, %v, %v", scope, ok, err)
	}
	relay := &countingRelay{relay: relay{endpoint: attic.URL, tunnels: tunnelServer(t, map[string]string{"personal-planner": "https://planner.shared.example"})}}
	// A temporary leased grant: only this node carries the app read scope and
	// Bridge read transport during the test.
	authority := &targetproxy.Authority{
		Directory: authorityDirectory{nodes: []*registryv1.Node{onlineNode("node-1", "personal-planner:read", "vrooli-bridge:read")}},
		Catalog:   targetproxy.NewLazyCatalog(func() (targetproxy.ProcedureScope, error) { return targetproxy.Catalog{Scopes: catalog}, nil }),
	}
	desk := mountLibraryServer(t, service, state, relay, authority)
	opened, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "personal-planner", SharedDataset: true}, true))
	if err != nil {
		t.Fatal(err)
	}
	if opened.Msg.GetUrl() != "https://planner.shared.example" || relay.launches != 1 {
		t.Fatalf("real-catalog shared open = %v launches=%d", opened.Msg, relay.launches)
	}
	if relay.lastAsked == nil || relay.lastAsked.GetSharedDataset() || relay.lastAsked.GetAppId() != "personal-planner" {
		t.Fatalf("forwarded shared call = %v", relay.lastAsked)
	}
}

func plannerLibrary(t *testing.T, name, id, url string) (*domainlibrary.Library, string) {
	t.Helper()
	root, state := t.TempDir(), t.TempDir()
	app := filepath.Join(root, "scenarios", "personal-planner")
	if err := os.MkdirAll(filepath.Join(app, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, ".vrooli", "service.json"), []byte(`{"service":{"name":"personal-planner","displayName":"Personal Planner"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	here := &plannerComputer{state: controlplane.StateRunning, url: url}
	service := domainlibrary.New(domainlibrary.Config{
		Files: &domainlibrary.Files{Root: root, Home: t.TempDir()}, Control: here, Offers: here,
		House:    &house.Store{Dir: func(context.Context) (string, error) { return state, nil }, Now: time.Now},
		Computer: func() domainlibrary.Computer { return domainlibrary.Computer{Name: name, System: "linux", ID: id} },
	})
	return service, state
}

func TestCanonicalPublishedURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://demo.example.org":                 true,
		"https://deep.example.org/path?q=1":        true,
		"http://demo.example.org":                  false,
		"https://localhost/demo":                   false,
		"https://sub.localhost/demo":               false,
		"https://desktop.local/":                   false,
		"https://desktop/":                         false,
		"https://demo..example.org":                false,
		"https://app.xn--bcher-kva.example/":       true,
		"https://127.1/shared":                     false,
		"https://2130706433/shared":                false,
		"https://[fe80::1%25eth0]/shared":          false,
		"https://192.0.2.5":                        false,
		"https://127.0.0.1/demo":                   false,
		"https://10.1.2.3/demo":                    false,
		"https://172.16.0.2/demo":                  false,
		"https://192.168.2.3/demo":                 false,
		"https://169.254.3.4/demo":                 false,
		"https://[::1]/demo":                       false,
		"https://[fd00::1]/demo":                   false,
		"https://user:pass@demo.example.org":       false,
		"javascript:alert(1)":                      false,
		"":                                         false,
		" https://demo.example.org ":               true,
		"https://DEMO.EXAMPLE.ORG./canonical/path": true,
	} {
		if got := canonicalPublishedURL(raw); got != want {
			t.Errorf("canonicalPublishedURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestSharedDataOpenPreservesLocalOrdinaryOpen(t *testing.T) {
	attic, _ := serve(t, "attic", nil)
	relay := &countingRelay{relay: relay{endpoint: attic.URL}}
	desk := sharedAuthorityServer(t, relay, nil)
	opened, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "local", AppId: "demo"}, true))
	if err != nil || !strings.HasPrefix(opened.Msg.GetUrl(), "http://demo.test") {
		t.Fatalf("local launch = %v, %v", opened, err)
	}
	if relay.launches != 0 {
		t.Fatalf("local launch reached Bridge %d times", relay.launches)
	}
}
