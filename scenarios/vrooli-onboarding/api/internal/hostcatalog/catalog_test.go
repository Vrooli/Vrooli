package hostcatalog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/controlplane"
	hostdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
)

func TestEmbeddedCatalogIsTruthfulWithoutCheckout(t *testing.T) {
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	items, note, err := List(context.Background(), "local", "", hostdomain.PortableCatalog{Supported: true, State: "missing", CostKnown: true, DownloadBytes: 10, InstallBytes: 20, CostNote: "measured cost"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "embedded") {
		t.Fatalf("catalog note does not explain degraded catalog: %q", note)
	}
	found := map[string]hostdomain.CatalogItem{}
	for _, item := range items {
		found[item.ID] = item
	}
	for _, id := range []string{"tool:ffmpeg", "safeguard:kernel_config", "portable_ffmpeg"} {
		if _, ok := found[id]; !ok {
			t.Errorf("embedded catalog missing %s", id)
		}
	}
	portable := found["portable_ffmpeg"]
	if portable.Kind != "tool" || portable.Selected || len(portable.Operations) != 1 || portable.Operations[0] != "portable_media" {
		t.Fatalf("portable row = %+v", portable)
	}
	if !portable.CostKnown || portable.DownloadBytes != 10 || portable.InstallBytes != 20 {
		t.Fatalf("portable cost = %+v", portable)
	}
	tool := found["tool:ffmpeg"]
	if len(tool.Operations) != 0 || !strings.Contains(tool.Actionability, "Portable FFmpeg") {
		t.Fatalf("system ffmpeg row = %+v", tool)
	}
	safeguard := found["safeguard:kernel_config"]
	if safeguard.State != "deferred" || len(safeguard.Operations) != 0 || safeguard.Actionability == "" {
		t.Fatalf("embedded safeguard = %+v", safeguard)
	}
}

func TestCatalogMergesRequirementsResourcesAndSearch(t *testing.T) {
	root := testutil.Root(t)
	testutil.Write(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{
  "service":{"name":"alpha","system_required":true},
  "hostTools":[{"name":"jq","required":true,"reason":"JSON parsing"}],
  "hostSafeguards":[{"name":"kernel_config","required":false,"reason":"kernel tuning"}],
  "dependencies":{"resources":{"demo":{"required":true},"idle":{}}}
}`)
	testutil.Write(t, filepath.Join(root, "internal", "tools", "jq", "tool.json"), `{"name":"jq","description":"JSON parser","commands":["true"]}`)
	testutil.Write(t, filepath.Join(root, "internal", "safeguards", "kernel-config", "safeguard.json"), `{"name":"kernel_config","description":"Kernel tuning","risk":"medium","privilege":"elevated","verificationCheck":{"files":["/definitely-not-present-vrooli"]},"config":{"type":"object","properties":{"limit":{"type":"integer","description":"File watch limit"}}}}`)
	testutil.Write(t, filepath.Join(root, "resources", "demo", "resource.json"), `{"name":"demo","display_name":"Demo Database","plain_name":"Records","description":"Stores records","cli":{"enabled":false},"driver":"external-cli","binary":"demo","privilege":"user","bundling":"host-required","requirements":{"class":"general","weight":1,"ram_mb":512,"disk_mb":1024,"source":"estimated","confidence":"low"}}`)
	testutil.Write(t, filepath.Join(root, "resources", "idle", "resource.json"), `{"name":"idle","display_name":"Idle","description":"Unused","cli":{"enabled":false},"driver":"external-cli","binary":"idle","privilege":"user","bundling":"host-required","requirements":{"class":"general","weight":1,"source":"estimated","confidence":"low"}}`)
	testutil.Write(t, testutil.SettingsFile(t, root), `{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}},"host_safeguards":{"kernel_config":{"opted_in":true,"config":{"limit":4096}}}}`)

	previous := ResourceHealth
	ResourceHealth = func(context.Context) (map[string]controlplane.ResourceHealth, error) {
		return map[string]controlplane.ResourceHealth{"demo": {State: controlplane.StateRunning}}, nil
	}
	t.Cleanup(func() { ResourceHealth = previous })

	items, note, err := List(context.Background(), "local", "", hostdomain.PortableCatalog{Supported: false})
	if err != nil {
		t.Fatal(err)
	}
	if note != "" {
		t.Fatalf("unexpected catalog note: %q", note)
	}
	byID := map[string]hostdomain.CatalogItem{}
	for _, item := range items {
		byID[item.ID] = item
	}
	jq := byID["tool:jq"]
	if jq.State != "ready" || !jq.Selected || !jq.Required || jq.Reason != "JSON parsing" {
		t.Fatalf("jq row = %+v", jq)
	}
	guard := byID["safeguard:kernel_config"]
	if guard.State != "missing" || !guard.Selected || guard.Risk != "medium" || len(guard.Operations) != 1 || guard.Operations[0] != "safeguard_config" {
		t.Fatalf("safeguard row = %+v", guard)
	}
	if guard.Config["limit"] != float64(4096) {
		t.Fatalf("safeguard config = %+v", guard.Config)
	}
	demo := byID["resource:demo"]
	if demo.State != "ready" || !demo.Selected || !demo.CostKnown || demo.InstallBytes != 1024*1024*1024 || !strings.Contains(demo.CostNote, "512 MB") || len(demo.Operations) != 0 {
		t.Fatalf("demo resource = %+v", demo)
	}
	idle := byID["resource:idle"]
	if idle.State != "not_known" || idle.Selected || len(idle.Operations) != 0 || idle.Actionability == "" {
		t.Fatalf("idle resource = %+v", idle)
	}
	portable := byID["portable_ffmpeg"]
	if len(portable.Operations) != 0 || portable.State != "not_applicable" || portable.Actionability == "" {
		t.Fatalf("unsupported portable row = %+v", portable)
	}

	filtered, _, err := List(context.Background(), "local", "stores records", hostdomain.PortableCatalog{})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].ID != "resource:demo" {
		t.Fatalf("search records = %+v", filtered)
	}
}

func TestCatalogDoesNotHideCorruptResourceFile(t *testing.T) {
	root := testutil.Root(t)
	if err := os.MkdirAll(filepath.Join(root, "resources", "broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "resources", "broken", "resource.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, note, err := List(context.Background(), "local", "", hostdomain.PortableCatalog{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "Some shared parts have no valid manifest") {
		t.Fatalf("note = %q", note)
	}
}

func TestCatalogRequirementFailureStillListsEmbeddedOwners(t *testing.T) {
	root := testutil.Root(t)
	previousRoot, previousReq := CatalogRoot, ListRequirements
	CatalogRoot = func() (string, error) { return root, nil }
	ListRequirements = func(context.Context, string) ([]hostdomain.Requirement, []hostdomain.Requirement, error) {
		return nil, nil, errors.New("broken")
	}
	t.Cleanup(func() { CatalogRoot, ListRequirements = previousRoot, previousReq })
	items, note, err := List(context.Background(), "local", "", hostdomain.PortableCatalog{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 || !strings.Contains(note, "Selected requirements") {
		t.Fatalf("items=%d note=%q", len(items), note)
	}
}

func TestCatalogReportsSharedPartCatalogAbsence(t *testing.T) {
	testutil.Root(t)
	items, note, err := List(context.Background(), "local", "", hostdomain.PortableCatalog{})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) == 0 || !strings.Contains(note, "Shared parts are not present") {
		t.Fatalf("items=%d note=%q", len(items), note)
	}
}

func TestCatalogAdvertisesAccountToolOnlyForSupportedEmbeddedNames(t *testing.T) {
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", "")
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	previous := AccountToolReady
	AccountToolReady = func(name string) bool { return name == "node" }
	t.Cleanup(func() { AccountToolReady = previous })

	items, _, err := List(context.Background(), "local", "", hostdomain.PortableCatalog{})
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]hostdomain.CatalogItem{}
	advertised := 0
	for _, item := range items {
		byID[item.ID] = item
		for _, operation := range item.Operations {
			if operation == "account_tool" {
				advertised++
			}
		}
	}
	node, ok := byID["tool:node"]
	if !ok || len(node.Operations) != 1 || node.Operations[0] != "account_tool" ||
		!strings.Contains(node.Actionability, "account-only") || !strings.Contains(node.CostNote, "reviewed plan") {
		t.Fatalf("node row = %+v", node)
	}
	if advertised != 1 {
		t.Fatalf("account tool advertised on %d rows: %+v", advertised, items)
	}
	for _, id := range []string{"tool:go", "tool:pnpm", "tool:git"} {
		for _, operation := range byID[id].Operations {
			if operation == "account_tool" {
				t.Fatalf("%s advertised account tool: %+v", id, byID[id])
			}
		}
	}
}
