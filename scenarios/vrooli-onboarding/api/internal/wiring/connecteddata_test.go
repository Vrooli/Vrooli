package wiring

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/targetmodel"
	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appinstall"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
)

type connectedEnv map[string]string

func (e connectedEnv) Getenv(key string) string { return e[key] }

type fakeDesktopScopes map[string]string

func (f fakeDesktopScopes) LiveReadScope(app string) (string, bool) {
	scope, ok := f[app]
	return scope, ok
}

func useConnectedEnvironment(t *testing.T, env connectedEnv) {
	t.Helper()
	previous := installation.Environment
	installation.Environment = env
	t.Cleanup(func() { installation.Environment = previous })
}

func useDesktopBundleEnvironment(t *testing.T) (bundle, catalog string) {
	t.Helper()
	bundle = t.TempDir()
	catalog = filepath.Join(bundle, "catalog")
	if err := os.MkdirAll(catalog, 0o755); err != nil {
		t.Fatal(err)
	}
	useConnectedEnvironment(t, connectedEnv{
		"VROOLI_STORAGE_ROOT": t.TempDir(),
		"BUNDLE_ROOT":         bundle,
	})
	return bundle, catalog
}

func minimalManifest(name string, commands, omitted []any) map[string]any {
	manifest := map[string]any{
		"name": name,
		"groups": []any{map[string]any{
			"name":     "demo",
			"commands": commands,
		}},
	}
	if len(omitted) > 0 {
		manifest["omitted"] = omitted
	}
	return manifest
}

func localCommand() map[string]any {
	return map[string]any{
		"name":       "ping",
		"binding":    map[string]any{"kind": "local", "handler": "ping"},
		"governance": map[string]any{"effect": "read", "run_eligible": false},
	}
}

func writeManifest(t *testing.T, root, scenario string, manifest map[string]any) {
	t.Helper()
	dir := filepath.Join(root, "cli")
	if scenario != "" {
		dir = filepath.Join(root, "scenarios", scenario, "cli")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func newRepositoryFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	schema, err := os.ReadFile(filepath.Join(repocontracttest.ProjectRoot(t), ".vrooli", "schemas", "cli-manifest.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemaPath := filepath.Join(root, ".vrooli", "schemas", "cli-manifest.schema.json")
	if err := os.MkdirAll(filepath.Dir(schemaPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(schemaPath, schema, 0o600); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, root, "", minimalManifest("vrooli", []any{localCommand()}, nil))
	writeManifest(t, root, "demo", minimalManifest("demo", []any{
		localCommand(),
		map[string]any{
			"name":       "get",
			"binding":    map[string]any{"kind": "connect-rpc", "service": "DemoService", "method": "Get"},
			"governance": map[string]any{"effect": "read", "run_eligible": false},
		},
	}, []any{
		map[string]any{"service": "ChangeFeedService", "method": "WatchChanges", "reason": "live feed", "effect": "read"},
	}))
	writeManifest(t, root, "writer", minimalManifest("writer", []any{localCommand()}, []any{
		map[string]any{"service": "ChangeFeedService", "method": "WatchChanges", "reason": "live write", "effect": "write"},
	}))
	return root
}

func TestConnectedDataDesktopUsesScopesOnlyForGeneratedWatchChanges(t *testing.T) {
	_, catalogRoot := useDesktopBundleEnvironment(t)
	var opened string
	catalog := connectedCatalog(func(root string) (appinstall.DesktopScopes, error) {
		opened = root
		return fakeDesktopScopes{"demo": "demo:read"}, nil
	})
	if opened != "" {
		t.Fatal("desktop catalog opened before the first explicit resolution")
	}
	scope, declared, err := catalog.DeclaredScope("demo", livechangev1connect.ChangeFeedServiceWatchChangesProcedure)
	if err != nil || !declared || scope != "demo:read" {
		t.Fatalf("desktop live feed scope = %q, %v, %v; want demo:read", scope, declared, err)
	}
	if opened != catalogRoot {
		t.Fatalf("desktop catalog root = %q, want %q", opened, catalogRoot)
	}
	for name, procedure := range map[string]string{
		"unsupported change feed method": "/vrooli.live_change.v1.ChangeFeedService/PublishChanges",
		"unsupported other service":      "/vrooli.demo.v1.DemoService/Get",
		"malformed procedure":            "not-a-procedure",
	} {
		if scope, declared, err := catalog.DeclaredScope("demo", procedure); err != nil || declared || scope != "" {
			t.Errorf("%s: scope=%q declared=%v err=%v; want undeclared", name, scope, declared, err)
		}
	}
	if _, declared, err := catalog.DeclaredScope("other", livechangev1connect.ChangeFeedServiceWatchChangesProcedure); err != nil || declared {
		t.Fatalf("unknown app declared=%v err=%v; want undeclared", declared, err)
	}
}

func TestConnectedDataDesktopErrorsPropagate(t *testing.T) {
	useDesktopBundleEnvironment(t)
	catalog := connectedCatalog(func(string) (appinstall.DesktopScopes, error) {
		return nil, errors.New("pinned desktop catalog unavailable")
	})
	if _, _, err := catalog.DeclaredScope("demo", livechangev1connect.ChangeFeedServiceWatchChangesProcedure); err == nil {
		t.Fatal("desktop catalog open failure was not surfaced")
	}
}

func TestConnectedDataDesktopScopeHintDoesNotGrantAccess(t *testing.T) {
	useDesktopBundleEnvironment(t)
	catalog := desktopScopes{scopes: fakeDesktopScopes{"demo": "demo:read"}}

	inventory := func(scopes ...string) targetmodel.Inventory {
		return targetmodel.Inventory{Targets: []targetmodel.Target{{
			ID: "node-1", Label: "attic", Platform: "desktop", OS: "linux", DeviceKind: "desktop", NodeID: "node-1",
			Scopes: scopes, Available: true,
			Transport: targetmodel.Transport{Kind: targetmodel.TransportBridge, ID: "node-1", Trust: "bridge", Available: true},
		}}}
	}
	if _, err := targetproxy.ResolveHost(inventory("vrooli:read", "vrooli-bridge:read"), catalog,
		targetproxy.AuthorityRequest{App: "demo", Host: "node-1"}); err == nil || !strings.Contains(err.Error(), "inventory permission alone") {
		t.Fatalf("scope hint with inventory-only grant = %v, want permission denied", err)
	}
	destination, err := targetproxy.ResolveHost(inventory("demo:read", "vrooli-bridge:read"), catalog,
		targetproxy.AuthorityRequest{App: "demo", Host: "node-1"})
	if err != nil || destination.Ref.HostNodeID != "node-1" || destination.Ref.OwnerScenario != "demo" {
		t.Fatalf("granted destination = %+v, err = %v", destination, err)
	}
}

func TestConnectedDataRepositoryUsesReadProceduresAndDeclaredPermissions(t *testing.T) {
	repo := newRepositoryFixture(t)
	bundle, _ := useDesktopBundleEnvironment(t)
	useConnectedEnvironment(t, connectedEnv{
		"VROOLI_ROOT":         repo,
		"VROOLI_STORAGE_ROOT": filepath.Join(bundle, "storage"),
		"BUNDLE_ROOT":         bundle,
	})
	catalog := ConnectedData(nil).Catalog
	scope, declared, err := catalog.DeclaredScope("demo", livechangev1connect.ChangeFeedServiceWatchChangesProcedure)
	if err != nil || !declared || scope != "demo:read" {
		t.Fatalf("repository live feed scope = %q, %v, %v; want demo:read", scope, declared, err)
	}
	if _, declared, err := catalog.DeclaredScope("writer", livechangev1connect.ChangeFeedServiceWatchChangesProcedure); err != nil || declared {
		t.Fatalf("repository write-only live feed = %v, %v; want undeclared", declared, err)
	}
	scope, declared, err = catalog.DeclaredScope("demo", "/vrooli.demo.v1.DemoService/Get")
	if err != nil || !declared || scope != "demo:read" {
		t.Fatalf("repository non-live declaration = %q, %v, %v; want demo:read", scope, declared, err)
	}
}

var _ targetproxy.ProcedureScope = desktopScopes{}
