package targetproxy

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/api-core/targetmodel"
	repocontract "github.com/vrooli/repo-contract-go"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
)

type declaredScopes map[string]string

func (s declaredScopes) DeclaredScope(scenario, procedure string) (string, bool, error) {
	value, ok := s[scenario+" "+procedure]
	return value, ok, nil
}

func liveTarget(id string, scopes ...string) targetmodel.Target {
	return targetmodel.Target{
		ID: id, Label: id, Platform: "desktop", OS: "linux", DeviceKind: "desktop", NodeID: id,
		Scopes: scopes, Available: true,
		Transport: targetmodel.Transport{Kind: targetmodel.TransportBridge, ID: id, Trust: "bridge", Available: true},
		Health:    targetmodel.TargetHealth{Status: "online"},
	}
}

func TestResolveSharedHostSelectsExplicitAuthorizedDestination(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	catalog := declaredScopes{"personal-planner " + watch: "personal-planner:read"}
	inventory := targetmodel.Inventory{Targets: []targetmodel.Target{liveTarget("node-1", "personal-planner:read", "vrooli-bridge:read")}}
	got, err := ResolveHost(inventory, catalog, AuthorityRequest{App: "personal-planner", Host: "node-1"})
	if err != nil {
		t.Fatal(err)
	}
	want := targetmodel.TargetRef{OwnerScenario: "personal-planner", ResourceID: "personal-planner", HostNodeID: "node-1"}
	if got.Ref != want {
		t.Fatalf("destination = %+v, want %+v", got, want)
	}
	if err := got.Ref.Validate(); err != nil {
		t.Fatalf("destination ref is not a typed target ref: %v", err)
	}
}

func TestResolveSharedHostDeniesInventoryPermissionAlone(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	catalog := declaredScopes{"personal-planner " + watch: "personal-planner:read"}
	inventory := targetmodel.Inventory{Targets: []targetmodel.Target{liveTarget("node-1", "vrooli:read", "vrooli-bridge:read", "vrooli-onboarding:read")}}
	_, err := ResolveHost(inventory, catalog, AuthorityRequest{App: "personal-planner", Host: "node-1"})
	if connect.CodeOf(err) != connect.CodePermissionDenied || !strings.Contains(err.Error(), "inventory permission alone") {
		t.Fatalf("inventory-only grant = %v, want permission denied", err)
	}
}

func TestResolveSharedHostRequiresReadAndTransportGrants(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	catalog := declaredScopes{"personal-planner " + watch: "personal-planner:read"}
	for name, scopes := range map[string][]string{
		"missing app read grant":   {"vrooli-bridge:read"},
		"missing bridge transport": {"personal-planner:read"},
		"wrong effect for app":     {"personal-planner:write", "vrooli-bridge:read"},
		"wrong transport effect":   {"personal-planner:read", "vrooli-bridge:write"},
		"unrelated app grant only": {"web-studio:read", "vrooli-bridge:read"},
	} {
		inventory := targetmodel.Inventory{Targets: []targetmodel.Target{liveTarget("node-1", scopes...)}}
		if _, err := ResolveHost(inventory, catalog, AuthorityRequest{App: "personal-planner", Host: "node-1"}); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("%s: %v, want permission denied", name, err)
		}
	}
}

func TestResolveSharedHostRequiresDeclaredKnownProcedure(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	inventory := targetmodel.Inventory{Targets: []targetmodel.Target{liveTarget("node-1", "personal-planner:read", "vrooli-bridge:read")}}
	for name, test := range map[string]struct {
		catalog ProcedureScope
		request AuthorityRequest
	}{
		"unscoped app":        {declaredScopes{}, AuthorityRequest{App: "personal-planner", Host: "node-1"}},
		"unknown procedure":   {declaredScopes{}, AuthorityRequest{App: "personal-planner", Host: "node-1", Procedure: "/vrooli.demo.v1.Unknown/Do"}},
		"malformed procedure": {declaredScopes{"personal-planner " + watch: "personal-planner:read"}, AuthorityRequest{App: "personal-planner", Host: "node-1", Procedure: "not-a-procedure"}},
		"catalog absent":      {nil, AuthorityRequest{App: "personal-planner", Host: "node-1"}},
	} {
		_, err := ResolveHost(inventory, test.catalog, test.request)
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
		if name == "malformed procedure" && connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v, want invalid argument", name, err)
		}
		if name != "malformed procedure" && connect.CodeOf(err) != connect.CodePermissionDenied && connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Errorf("%s: %v, want denial", name, err)
		}
	}
}

func TestResolveSharedHostNeverGuessesOrAllowsAmbiguousDestinations(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	catalog := declaredScopes{"personal-planner " + watch: "personal-planner:read"}
	authorized := liveTarget("node-1", "personal-planner:read", "vrooli-bridge:read")
	cases := map[string]struct {
		request   AuthorityRequest
		inventory targetmodel.Inventory
		code      connect.Code
	}{
		"no explicit host": {AuthorityRequest{App: "personal-planner"}, targetmodel.Inventory{Targets: []targetmodel.Target{authorized}}, connect.CodeInvalidArgument},
		"local host":       {AuthorityRequest{App: "personal-planner", Host: "local"}, targetmodel.Inventory{Targets: []targetmodel.Target{authorized}}, connect.CodeInvalidArgument},
		"unknown host":     {AuthorityRequest{App: "personal-planner", Host: "node-9"}, targetmodel.Inventory{Targets: []targetmodel.Target{authorized}}, connect.CodeFailedPrecondition},
		"offline host": {
			AuthorityRequest{App: "personal-planner", Host: "node-1"},
			targetmodel.Inventory{Targets: []targetmodel.Target{func() targetmodel.Target { t := authorized; t.Available = false; t.Reason = "offline"; return t }()}},
			connect.CodeFailedPrecondition,
		},
		"revoked host": {
			AuthorityRequest{App: "personal-planner", Host: "node-1"},
			targetmodel.Inventory{Targets: []targetmodel.Target{func() targetmodel.Target { t := authorized; t.Revoked = true; return t }()}},
			connect.CodeFailedPrecondition,
		},
		"ambiguous host identity": {
			AuthorityRequest{App: "personal-planner", Host: "node-1"},
			targetmodel.Inventory{Targets: []targetmodel.Target{authorized, authorized}},
			connect.CodeFailedPrecondition,
		},
	}
	for name, tc := range cases {
		if _, err := ResolveHost(tc.inventory, catalog, tc.request); connect.CodeOf(err) != tc.code {
			t.Errorf("%s: %v, want %s", name, err, tc.code)
		}
	}
}

type fakeDirectory struct {
	nodes []*registryv1.Node
	err   error
	calls int
}

func (d *fakeDirectory) List(context.Context, time.Duration) ([]*registryv1.Node, error) {
	d.calls++
	return d.nodes, d.err
}

func TestAuthorityResolvesThroughLiveDirectoryAndFailsClosed(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	directory := &fakeDirectory{nodes: []*registryv1.Node{{
		Id: "node-1", Name: "attic", Os: "linux", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE,
		Scopes: []string{"personal-planner:read", "vrooli-bridge:read"},
	}}}
	authority := &Authority{Directory: directory, Catalog: declaredScopes{"personal-planner " + watch: "personal-planner:read"}}
	destination, err := authority.Resolve(t.Context(), AuthorityRequest{App: "personal-planner", Host: "node-1"})
	if err != nil || destination.Ref.HostNodeID != "node-1" || destination.Ref.ResourceID != "personal-planner" {
		t.Fatalf("destination = %+v, err = %v", destination, err)
	}
	if directory.calls != 1 {
		t.Fatalf("directory calls = %d, want 1", directory.calls)
	}

	failed := &fakeDirectory{err: errors.New("bridge unavailable")}
	if _, err := (&Authority{Directory: failed, Catalog: authority.Catalog}).Resolve(t.Context(), AuthorityRequest{App: "personal-planner", Host: "node-1"}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("directory failure = %v, want unavailable", err)
	}
	if _, err := (&Authority{Directory: directory}).Resolve(t.Context(), AuthorityRequest{App: "personal-planner", Host: "node-1"}); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("missing catalog = %v, want failed precondition", err)
	}
	if _, err := (*Authority)(nil).Resolve(t.Context(), AuthorityRequest{App: "personal-planner", Host: "node-1"}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("nil authority = %v, want unavailable", err)
	}
}

func TestInventoryFromNodesProjectsOnlineAndGrants(t *testing.T) {
	inventory := InventoryFromNodes([]*registryv1.Node{
		nil,
		{Id: "online", Online: true, Status: registryv1.NodeStatus_NODE_STATUS_ONLINE, Scopes: []string{"personal-planner:read"}},
		{Id: "offline", Online: false, Status: registryv1.NodeStatus_NODE_STATUS_OFFLINE},
	})
	if len(inventory.Targets) != 2 {
		t.Fatalf("targets = %d, want 2", len(inventory.Targets))
	}
	byID := map[string]targetmodel.Target{}
	for _, target := range inventory.Targets {
		byID[target.ID] = target
	}
	if !byID["online"].Available || !scopecatalog.Resolve(byID["online"].Scopes, "personal-planner:read") {
		t.Fatalf("online target = %+v", byID["online"])
	}
	if byID["offline"].Available || byID["offline"].Reason == "" {
		t.Fatalf("offline target = %+v", byID["offline"])
	}
}

func TestCatalogDeclaredScopeReadsBindingsAndOmittedResolutions(t *testing.T) {
	catalog := Catalog{Scopes: scopecatalog.Catalog{
		Scopes: []scopecatalog.Scope{{
			Scenario: "demo", Value: "demo:read", Effect: scopecatalog.EffectRead,
			Service: "DemoService", Method: "Get",
		}},
		OmittedResolutions: []scopecatalog.OmittedResolution{{
			Scenario: "demo", Service: "ChangeFeedService", Method: "WatchChanges",
			Scope: "demo:read", Effect: scopecatalog.EffectRead,
		}, {
			Scenario: "demo", Service: "ChangeFeedService", Method: "Undeclared",
			Scope: "demo:read",
		}},
	}}
	for procedure, want := range map[string]string{
		"/vrooli.demo.v1.DemoService/Get":                          "demo:read",
		livechangev1connect.ChangeFeedServiceWatchChangesProcedure: "demo:read",
	} {
		got, ok, err := catalog.DeclaredScope("demo", procedure)
		if err != nil || !ok || got != want {
			t.Errorf("%s: %q, %v, %v; want %q", procedure, got, ok, err, want)
		}
	}
	if _, ok, _ := catalog.DeclaredScope("demo", "/vrooli.demo.v1.ChangeFeedService/Undeclared"); ok {
		t.Fatal("omitted resolution without a declared effect was accepted")
	}
	if _, ok, _ := catalog.DeclaredScope("other", livechangev1connect.ChangeFeedServiceWatchChangesProcedure); ok {
		t.Fatal("another scenario's scope was accepted")
	}
}

func TestCatalogLiveFeedUsesExplicitReadOnlyProjectionAndKeepsDeclaredPermissions(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	catalog := Catalog{Scopes: scopecatalog.Catalog{
		Scopes: []scopecatalog.Scope{
			{Scenario: "reader", Value: "reader:read", Effect: scopecatalog.EffectRead, Service: "ChangeFeedService", Method: "WatchChanges"},
			{Scenario: "writer", Value: "writer:write", Effect: scopecatalog.EffectWrite, Service: "ChangeFeedService", Method: "WatchChanges"},
			{Scenario: "nonlive", Value: "nonlive:write", Effect: scopecatalog.EffectWrite, Service: "OtherService", Method: "Do"},
		},
		OmittedResolutions: []scopecatalog.OmittedResolution{
			{Scenario: "omitted-read", Service: "ChangeFeedService", Method: "WatchChanges", Scope: "omitted-read:read", Effect: scopecatalog.EffectRead},
			{Scenario: "undeclared", Service: "ChangeFeedService", Method: "WatchChanges", Scope: "undeclared:read"},
		},
	}}
	for scenario, want := range map[string]struct {
		scope    string
		declared bool
	}{
		"reader":       {"reader:read", true},
		"omitted-read": {"omitted-read:read", true},
		"writer":       {"", false},
		"undeclared":   {"", false},
		"missing":      {"", false},
	} {
		scope, declared, err := catalog.DeclaredScope(scenario, watch)
		if err != nil || scope != want.scope || declared != want.declared {
			t.Errorf("live feed %s: scope=%q declared=%v err=%v; want %q %v", scenario, scope, declared, err, want.scope, want.declared)
		}
	}
	scope, declared, err := catalog.DeclaredScope("nonlive", "/vrooli.demo.v1.OtherService/Do")
	if err != nil || !declared || scope != "nonlive:write" {
		t.Fatalf("non-live procedure = %q, %v, %v; want existing declared permission", scope, declared, err)
	}
}

func TestLazyCatalogLoadsOnlyWhenResolving(t *testing.T) {
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	loads := 0
	lazy := NewLazyCatalog(func() (ProcedureScope, error) {
		loads++
		return declaredScopes{"personal-planner " + watch: "personal-planner:read"}, nil
	})
	if loads != 0 {
		t.Fatalf("loader ran before resolution: %d", loads)
	}
	for range 2 {
		if scope, ok, err := lazy.DeclaredScope("personal-planner", watch); err != nil || !ok || scope != "personal-planner:read" {
			t.Fatalf("declared = %q, %v, %v", scope, ok, err)
		}
	}
	if loads != 1 {
		t.Fatalf("loader calls = %d, want 1", loads)
	}
	failing := NewLazyCatalog(func() (ProcedureScope, error) { return nil, errors.New("catalog missing") })
	if _, _, err := failing.DeclaredScope("personal-planner", watch); err == nil {
		t.Fatal("lazy catalog failure was not surfaced")
	}
}

func TestRealCatalogAuthorizesPlannerSharedWatchRead(t *testing.T) {
	root, err := repocontract.FindRepoRootFromEnvOrCWD()
	if err != nil {
		t.Skipf("repository root unavailable: %v", err)
	}
	catalog, err := scopecatalog.BuildResilient(root)
	if err != nil {
		t.Fatal(err)
	}
	watch := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	resolver := Catalog{Scopes: catalog}
	for _, app := range []string{"personal-planner", "nutrition-planner"} {
		scope, declared, err := resolver.DeclaredScope(app, watch)
		if err != nil || !declared || scope != app+":read" {
			t.Fatalf("%s real catalog scope = %q, %v, %v; want %s:read", app, scope, declared, err, app)
		}
		inventory := targetmodel.Inventory{Targets: []targetmodel.Target{liveTarget("node-1", app+":read", "vrooli-bridge:read")}}
		if _, err := ResolveHost(inventory, resolver, AuthorityRequest{App: app, Host: "node-1"}); err != nil {
			t.Fatalf("%s accepted leased authority: %v", app, err)
		}
	}
}
