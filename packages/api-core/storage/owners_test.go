package storage

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOwnerInventoryDiscoversAllOwnerKindsDeterministically(t *testing.T) {
	root := t.TempDir()
	writeOwnerFixture(t, filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha"},"storage":{"entries":{"data":{"rung":"owned","path":"db","kind":"file","class":"data"}}},"retention":{"budgets":{"events":{"target":{"kind":"directory","path":"events"},"max_bytes":"1MiB"}}}}`)
	writeOwnerFixture(t, filepath.Join(root, "resources", "postgres", "resource.json"), `{"name":"postgres","storage":{"entries":{"main":{"rung":"pinned","path":{"linux":"$USER_HOME/data","windows":"%USERPROFILE%\\data"},"kind":"dir","reacquisition":{"command":"resource postgres acquire","evidence":"resource.json#/artifacts","requires_authorization":true,"authorization_rationale":"operator credential"},"reclaim":{"artifact_names":["medium-model"]}}}},"durable_data":{"base":"$USER_HOME","entries":{"config":{"path":"config","regenerable":false}}}}`)
	writeOwnerFixture(t, filepath.Join(root, "internal", "tools", "go", "tool.json"), `{"name":"go","storage":{"entries":{"cache":{"rung":"relocatable","path":"$USER_CACHE_DIR/go-build","kind":"dir","relocation":{"key":"GOCACHE","scope":"process-tree"}}}}}`)
	writeOwnerFixture(t, filepath.Join(root, "internal", "safeguards", "clock", "safeguard.json"), `{"name":"clock","description":"clock","handler":"clock","privilege":"none","bundling":"prohibited","deployment":{"profiles":{}}}`)
	writeOwnerFixture(t, filepath.Join(root, "internal", "safeguards", "unmanifested", "handler.go"), "package unmanifested")

	first, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux, PlatformSeams: PlatformSeams{
		UserHomeDir:   func() (string, error) { return "/home/test", nil },
		UserCacheDir:  func() (string, error) { return "/home/test/.cache", nil },
		UserConfigDir: func() (string, error) { return "/home/test/.config", nil },
	}})
	if err != nil {
		t.Fatalf("LoadOwnerInventory: %v", err)
	}
	second, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux})
	if err != nil {
		t.Fatalf("LoadOwnerInventory second: %v", err)
	}
	if len(first.Owners) != 6 {
		t.Fatalf("owners = %d, want 6 including control-plane and project subjects", len(first.Owners))
	}
	if first.Owners[0].Kind != OwnerControlPlane || first.Owners[0].ID != "control-plane" {
		t.Fatalf("owners are not sorted by kind/id: %#v", first.Owners)
	}
	resource := ownerByKind(first.Owners, OwnerResource)
	if resource == nil || !resource.StorageDeclared || len(resource.StorageEntries) != 1 || resource.StorageEntries[0].Path.ByOS[PlatformLinux] == nil {
		t.Fatalf("resource storage declaration was not normalized: %#v", resource)
	}
	reacquisition := resource.StorageEntries[0].Reacquisition
	if reacquisition == nil || reacquisition.Command != "resource postgres acquire" || reacquisition.Evidence != "resource.json#/artifacts" || !reacquisition.RequiresAuthorization || reacquisition.AuthorizationRationale != "operator credential" {
		t.Fatalf("reacquisition decision was not normalized: %#v", reacquisition)
	}
	if resource.StorageEntries[0].Regenerable {
		t.Fatal("reacquisition evidence must not change the generic cleanup-safety flag")
	}
	if reclaim := resource.StorageEntries[0].Reclaim; reclaim == nil || len(reclaim.ArtifactNames) != 1 || reclaim.ArtifactNames[0] != "medium-model" {
		t.Fatalf("artifact-scoped reclaim declaration was lost: %#v", reclaim)
	}
	if len(resource.DurableData) != 1 || resource.DurableData[0].Regenerable {
		t.Fatalf("durable_data was not normalized: %#v", resource.DurableData)
	}
	scenario := ownerByKind(first.Owners, OwnerScenario)
	if scenario == nil || !scenario.StorageDeclared || len(scenario.Retention) != 1 || scenario.Retention[0].Name != "events" {
		t.Fatalf("legacy retention was not normalized: %#v", scenario)
	}
	if !hasFinding(first.Findings, "missing_manifest", OwnerSafeguard, "unmanifested") {
		t.Fatalf("missing safeguard manifest finding absent: %#v", first.Findings)
	}
	if len(first.Findings) != len(second.Findings) {
		t.Fatalf("finding order/count changed between runs: %d vs %d", len(first.Findings), len(second.Findings))
	}
}

func TestLoadOwnerInventoryPreservesExplicitEmptyDeclaration(t *testing.T) {
	root := t.TempDir()
	writeOwnerFixture(t, filepath.Join(root, "scenarios", "empty", ".vrooli", "service.json"), `{"service":{"name":"empty"},"storage":{"entries":{}}}`)
	inventory, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux})
	if err != nil {
		t.Fatalf("LoadOwnerInventory: %v", err)
	}
	owner := ownerByKind(inventory.Owners, OwnerScenario)
	if owner == nil || !owner.StorageDeclared || len(owner.StorageEntries) != 0 {
		t.Fatalf("explicit empty declaration = %#v", owner)
	}
	if len(inventory.Findings) != 0 {
		t.Fatalf("explicit empty declaration findings = %#v", inventory.Findings)
	}
}

func TestLoadOwnerInventoryRejectsIncompleteReacquisitionEvidence(t *testing.T) {
	root := t.TempDir()
	writeOwnerFixture(t, filepath.Join(root, "resources", "partial", "resource.json"), `{"name":"partial","storage":{"entries":{"models":{"rung":"pinned","path":"models","kind":"dir","class":"data","reacquisition":{"command":"resource partial acquire","evidence":"model-lock.json","requires_authorization":true}}}}}`)
	inventory, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux})
	if err != nil {
		t.Fatal(err)
	}
	owner := ownerByKind(inventory.Owners, OwnerResource)
	if owner == nil || len(owner.StorageEntries) != 1 {
		t.Fatalf("owner = %#v", owner)
	}
	if owner.StorageEntries[0].Reacquisition != nil {
		t.Fatalf("incomplete authorization evidence must fail closed: %#v", owner.StorageEntries[0].Reacquisition)
	}
	if !hasFinding(inventory.Findings, "invalid_reacquisition", OwnerResource, "partial") {
		t.Fatalf("invalid reacquisition finding absent: %#v", inventory.Findings)
	}
}

func TestLoadOwnerInventoryAcceptsClassDeclarationWithoutHostPath(t *testing.T) {
	root := t.TempDir()
	writeOwnerFixture(t, filepath.Join(root, "scenarios", "class-only", ".vrooli", "service.json"), `{"service":{"name":"class-only"},"storage":{"entries":{"data":{"rung":"owned","class":"data","subpath":"records","kind":"dir"}}}}`)
	inventory, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux, PlatformSeams: PlatformSeams{UserHomeDir: func() (string, error) { return filepath.Join(root, "home"), nil }}})
	if err != nil {
		t.Fatal(err)
	}
	owner := ownerByKind(inventory.Owners, OwnerScenario)
	if owner == nil || len(owner.StorageEntries) != 1 {
		t.Fatalf("class-only owner = %#v", owner)
	}
	entry := owner.StorageEntries[0]
	if entry.Class != ClassData || entry.Subpath != "records" || entry.Path.Value != "" {
		t.Fatalf("class-only entry = %#v", entry)
	}
	if len(inventory.Findings) != 0 {
		t.Fatalf("class-only findings = %#v", inventory.Findings)
	}
}

func TestLoadOwnerInventoryReportsMalformedManifestWithContext(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "resources", "broken", "resource.json")
	writeOwnerFixture(t, path, "{")
	inventory, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root})
	if err != nil {
		t.Fatalf("LoadOwnerInventory: %v", err)
	}
	if !hasFinding(inventory.Findings, "malformed_manifest", OwnerResource, "") {
		t.Fatalf("malformed manifest finding absent: %#v", inventory.Findings)
	}
	if inventory.Findings[0].ManifestPath != path {
		t.Fatalf("finding path = %q, want %q", inventory.Findings[0].ManifestPath, path)
	}
}

func TestLoadOwnerInventoryFlagsInvalidRelocatableDeclaration(t *testing.T) {
	root := t.TempDir()
	writeOwnerFixture(t, filepath.Join(root, "internal", "tools", "go", "tool.json"), `{"name":"go","storage":{"entries":{"cache":{"rung":"relocatable","path":"$USER_CACHE_DIR/go-build","kind":"dir"}}}}`)
	inventory, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux})
	if err != nil {
		t.Fatalf("LoadOwnerInventory: %v", err)
	}
	if !hasFinding(inventory.Findings, "missing_relocation", OwnerTool, "go") {
		t.Fatalf("missing relocation finding absent: %#v", inventory.Findings)
	}
}

func TestLoadOwnerInventoryLoadsPlatformsAndReportsContradictions(t *testing.T) {
	root := t.TempDir()
	writeOwnerFixture(t, filepath.Join(root, "internal", "tools", "example", "tool.json"), `{"name":"example","platforms":["linux"],"storage":{"entries":{"cache":{"platforms":["windows"],"rung":"owned","path":"C:/cache","kind":"dir","class":"cache"}}}}`)
	inventory, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux})
	if err != nil {
		t.Fatal(err)
	}
	owner := ownerByKind(inventory.Owners, OwnerTool)
	if owner == nil || len(owner.Platforms) != 1 || owner.Platforms[0] != PlatformLinux {
		t.Fatalf("owner platforms = %#v", owner)
	}
	if len(owner.StorageEntries) != 1 || len(owner.StorageEntries[0].Platforms) != 1 || owner.StorageEntries[0].Platforms[0] != PlatformWindows {
		t.Fatalf("entry platforms = %#v", owner.StorageEntries)
	}
	if !hasFinding(inventory.Findings, "contradictory_storage_platforms", OwnerTool, "example") {
		t.Fatalf("contradiction finding absent: %#v", inventory.Findings)
	}
}

func writeOwnerFixture(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func hasFinding(findings []InventoryFinding, code string, kind OwnerKind, id string) bool {
	for _, finding := range findings {
		if finding.Code == code && finding.OwnerKind == kind && (id == "" || finding.OwnerID == id) {
			return true
		}
	}
	return false
}

func ownerByKind(owners []OwnerManifest, kind OwnerKind) *OwnerManifest {
	for i := range owners {
		if owners[i].Kind == kind {
			return &owners[i]
		}
	}
	return nil
}

func TestHiddenScenarioWorkCopiesCannotShadowOwner(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{".alpha-review.abc123", "alpha"} {
		writeOwnerFixture(t, filepath.Join(root, "scenarios", dir, ".vrooli", "service.json"), `{"service":{"name":"alpha"}}`)
	}
	inventory, err := LoadOwnerInventory(InventoryOptions{RepoRoot: root, Platform: PlatformLinux})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, owner := range inventory.Owners {
		if owner.Kind == OwnerScenario {
			paths = append(paths, owner.ManifestPath)
		}
	}
	if len(paths) != 1 || paths[0] != filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json") {
		t.Fatalf("expected only canonical scenario, got %v", paths)
	}
}
