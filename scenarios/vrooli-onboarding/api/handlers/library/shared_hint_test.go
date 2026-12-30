package library

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	exposure "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
	"google.golang.org/protobuf/proto"
)

const watchProcedure = livechangev1connect.ChangeFeedServiceWatchChangesProcedure

// hintReach answers the origin's forwarded detail and publication questions
// without a live remote computer.
type hintReach struct {
	appID     string
	state     libraryv1.AppState
	desktop   bool
	onOpen    func()
	forged    bool
	published string
	gets      int
	publishes int
	launches  int
	lastGet   *libraryv1.GetAppRequest
}

func (r *hintReach) CallScenario(_ context.Context, request nodereach.ScenarioRequest) ([]byte, error) {
	switch request.Procedure {
	case libraryconnect.LibraryServiceGetAppProcedure:
		r.gets++
		asked := &libraryv1.GetAppRequest{}
		if err := proto.Unmarshal(request.Body, asked); err != nil {
			return nil, err
		}
		r.lastGet = asked
		return proto.Marshal(&libraryv1.GetAppResponse{
			Computer: &libraryv1.Computer{Id: "node-1", Target: "local"},
			Detail: &libraryv1.AppDetail{
				App:                  &libraryv1.App{Id: r.appID, State: r.state, Eligibility: &libraryv1.Eligibility{RequiresDesktopWindow: r.desktop}},
				CanOpenSharedDataset: r.forged,
			},
		})
	case libraryconnect.LibraryServiceOpenAppProcedure:
		r.launches++
		if r.onOpen != nil {
			r.onOpen()
		}
		return proto.Marshal(&libraryv1.OpenAppResponse{
			Computer: &libraryv1.Computer{Id: "node-1", Target: "local"},
			State:    r.state,
			Url:      "http://localhost:4100",
		})
	case exposureconnect.ExposureServiceIsExposedProcedure:
		r.publishes++
		return proto.Marshal(&exposure.IsExposedResponse{Exposed: r.published != "", PublicUrl: r.published})
	default:
		return nil, errors.New("unexpected procedure " + request.Procedure)
	}
}

type mutableDirectory struct{ nodes []*registryv1.Node }

func (d *mutableDirectory) List(context.Context, time.Duration) ([]*registryv1.Node, error) {
	return d.nodes, nil
}

type countingDirectory struct {
	authorityDirectory
	calls *int
}

func (d countingDirectory) List(ctx context.Context, timeout time.Duration) ([]*registryv1.Node, error) {
	*d.calls = *d.calls + 1
	return d.authorityDirectory.List(ctx, timeout)
}

func eligibleAuthority(nodes ...*registryv1.Node) *targetproxy.Authority {
	if len(nodes) == 0 {
		nodes = []*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}
	}
	return authorityFor(nodes, authorityScopes{"demo " + watchProcedure: "demo:read"})
}

func TestSharedHintIsComputedOnOriginForEligibleRemoteApp(t *testing.T) {
	reach := &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"}
	desk := sharedAuthorityServer(t, reach, eligibleAuthority())
	request := ask(&libraryv1.GetAppRequest{Target: "node-1", AppId: "demo"}, true)
	found, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).GetApp(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if !found.Msg.GetDetail().GetCanOpenSharedDataset() {
		t.Fatalf("eligible remote detail did not offer shared data: %v", found.Msg)
	}
	if reach.gets != 1 || reach.publishes != 1 {
		t.Fatalf("lookups = %d gets, %d publications", reach.gets, reach.publishes)
	}
	if request.Msg.GetTarget() != "node-1" {
		t.Fatalf("read mutated the request target to %q", request.Msg.GetTarget())
	}
}

func TestSharedHintClearsForgedRemoteValue(t *testing.T) {
	reach := &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, forged: true, published: "https://demo.shared.example"}
	inventoryOnly := authorityFor([]*registryv1.Node{onlineNode("node-1", "vrooli:read", "vrooli-bridge:read", "vrooli-onboarding:write")}, authorityScopes{"demo " + watchProcedure: "demo:read"})
	desk := sharedAuthorityServer(t, reach, inventoryOnly)
	found, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).GetApp(t.Context(), ask(&libraryv1.GetAppRequest{Target: "node-1", AppId: "demo"}, true))
	if err != nil {
		t.Fatal(err)
	}
	if found.Msg.GetDetail().GetCanOpenSharedDataset() {
		t.Fatalf("forged remote hint survived without a grant: %v", found.Msg)
	}
	if reach.publishes != 0 {
		t.Fatalf("denied app still asked for a publication %d times", reach.publishes)
	}
}

func TestSharedHintFailsClosed(t *testing.T) {
	for name, test := range map[string]struct {
		reach     *hintReach
		authority func(*int) *targetproxy.Authority
		publishes int
	}{
		"no grant": {
			reach: &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"},
			authority: func(*int) *targetproxy.Authority {
				return authorityFor([]*registryv1.Node{onlineNode("node-1", "vrooli:read", "vrooli-bridge:read")}, authorityScopes{"demo " + watchProcedure: "demo:read"})
			},
		},
		"unavailable": {
			reach:     &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"},
			authority: func(*int) *targetproxy.Authority { return nil },
		},
		"missing directory": {
			reach: &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"},
			authority: func(*int) *targetproxy.Authority {
				return &targetproxy.Authority{Catalog: authorityScopes{"demo " + watchProcedure: "demo:read"}}
			},
		},
		"desktop only": {
			reach:     &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, desktop: true, published: "https://demo.shared.example"},
			authority: func(*int) *targetproxy.Authority { return eligibleAuthority() },
		},
		"asleep": {
			reach:     &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ASLEEP, published: "https://demo.shared.example"},
			authority: func(*int) *targetproxy.Authority { return eligibleAuthority() },
		},
		"mismatched app": {
			reach:     &hintReach{appID: "other", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"},
			authority: func(*int) *targetproxy.Authority { return eligibleAuthority() },
		},
		"nonlive app": {
			reach:     &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_STOPPED, published: "https://demo.shared.example"},
			authority: func(*int) *targetproxy.Authority { return eligibleAuthority() },
		},
		"unsupported app": {
			reach: &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"},
			authority: func(calls *int) *targetproxy.Authority {
				return &targetproxy.Authority{
					Directory: countingDirectory{authorityDirectory: authorityDirectory{nodes: []*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}}, calls: calls},
					Catalog:   authorityScopes{},
				}
			},
		},
		"missing canonical publication": {
			reach:     &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON},
			authority: func(*int) *targetproxy.Authority { return eligibleAuthority() },
			publishes: 1,
		},
		"unsafe publication": {
			reach:     &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "http://demo.example.org"},
			authority: func(*int) *targetproxy.Authority { return eligibleAuthority() },
			publishes: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			directoryCalls := 0
			desk := sharedAuthorityServer(t, test.reach, test.authority(&directoryCalls))
			found, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk).GetApp(t.Context(), ask(&libraryv1.GetAppRequest{Target: "node-1", AppId: "demo"}, true))
			if err != nil {
				t.Fatal(err)
			}
			if found.Msg.GetDetail().GetCanOpenSharedDataset() {
				t.Fatalf("hint = true, want false")
			}
			if test.reach.publishes != test.publishes {
				t.Fatalf("publication lookups = %d, want %d", test.reach.publishes, test.publishes)
			}
			if name == "unsupported app" && directoryCalls != 0 {
				t.Fatalf("unsupported app read the directory %d times", directoryCalls)
			}
		})
	}
}

func TestSharedHintPreservesLocalDetailAndNilDependencies(t *testing.T) {
	desk, _ := serve(t, "desk", nil)
	found, err := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk.URL).GetApp(t.Context(), ask(&libraryv1.GetAppRequest{Target: "local", AppId: "demo"}, true))
	if err != nil {
		t.Fatal(err)
	}
	if found.Msg.GetDetail().GetApp().GetId() != "demo" || found.Msg.GetDetail().GetCanOpenSharedDataset() {
		t.Fatalf("local detail = %v", found.Msg)
	}
	if _, _, err := sharedPreflight(t.Context(), eligibleAuthority(), nil, "demo", "node-1", owner); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("nil reach preflight = %v, want failed precondition", err)
	}
}

func TestSharedOpenRechecksWhenHostReplies(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*mutableDirectory, *hintReach)
		want   connect.Code
	}{
		{"read grant withdrawn", func(d *mutableDirectory, _ *hintReach) {
			d.nodes = []*registryv1.Node{onlineNode("node-1", "vrooli-bridge:read")}
		}, connect.CodePermissionDenied},
		{"publication withdrawn", func(_ *mutableDirectory, r *hintReach) { r.published = "" }, connect.CodeFailedPrecondition},
		{"publication moved", func(_ *mutableDirectory, r *hintReach) { r.published = "https://another.example" }, connect.CodeFailedPrecondition},
		{"app unavailable", func(_ *mutableDirectory, r *hintReach) { r.state = libraryv1.AppState_APP_STATE_TROUBLE }, connect.CodeFailedPrecondition},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := &mutableDirectory{nodes: []*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}}
			authority := eligibleAuthority()
			authority.Directory = dir
			reach := &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"}
			reach.onOpen = func() { test.change(dir, reach) }
			desk := sharedAuthorityServer(t, reach, authority)
			client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk)
			resp, err := client.OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo", SharedDataset: true}, true))
			if resp != nil || connect.CodeOf(err) != test.want || reach.launches != 1 {
				t.Fatalf("open = %v, %v after %d launches, want no URL and %v after one launch", resp, err, reach.launches, test.want)
			}
		})
	}
}

func TestSharedHintAndOpenRecheckAuthorityAfterRevocation(t *testing.T) {
	directory := &mutableDirectory{nodes: []*registryv1.Node{onlineNode("node-1", "demo:read", "vrooli-bridge:read")}}
	authority := &targetproxy.Authority{Directory: directory, Catalog: authorityScopes{"demo " + watchProcedure: "demo:read"}}
	reach := &hintReach{appID: "demo", state: libraryv1.AppState_APP_STATE_ON, published: "https://demo.shared.example"}
	desk := sharedAuthorityServer(t, reach, authority)
	client := libraryconnect.NewLibraryServiceClient(http.DefaultClient, desk)

	found, err := client.GetApp(t.Context(), ask(&libraryv1.GetAppRequest{Target: "node-1", AppId: "demo"}, true))
	if err != nil || !found.Msg.GetDetail().GetCanOpenSharedDataset() {
		t.Fatalf("hint before revocation = %v, %v", found, err)
	}
	directory.nodes = []*registryv1.Node{onlineNode("node-1", "vrooli:read", "vrooli-bridge:read")}
	found, err = client.GetApp(t.Context(), ask(&libraryv1.GetAppRequest{Target: "node-1", AppId: "demo"}, true))
	if err != nil || found.Msg.GetDetail().GetCanOpenSharedDataset() {
		t.Fatalf("hint after revocation = %v, %v", found, err)
	}
	_, err = client.OpenApp(t.Context(), ask(&libraryv1.OpenAppRequest{Target: "node-1", AppId: "demo", SharedDataset: true}, true))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("open after revocation = %v, want permission denied", err)
	}
	if reach.launches != 0 {
		t.Fatalf("revoked open launched %d times", reach.launches)
	}
}
