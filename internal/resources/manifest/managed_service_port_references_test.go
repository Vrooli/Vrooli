package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Feature: a launch template cannot name a port the launcher never exports
//
//	The reranker restart failed only at run time because its metrics port had
//	host 0, so ${RESOURCE_PORT_METRICS} reached the service as literal text.

func portReferenceManifest(args []string, env map[string]string, network *ResourceActivityNetwork, ports ...ResourcePort) ResourceManifest {
	return ResourceManifest{
		Ports:           ports,
		ActivityNetwork: network,
		ManagedService:  &ResourceManagedService{Arguments: args, Environment: env},
	}
}

func TestPortReferenceWithoutRuntimeValueIsRefused(t *testing.T) {
	m := portReferenceManifest(
		[]string{"--port=${RESOURCE_PORT_UPSTREAM}", "--prometheus-port=${RESOURCE_PORT_METRICS}"}, nil,
		&ResourceActivityNetwork{UpstreamPortName: "upstream"},
		ResourcePort{Name: "upstream", Container: 21453},
		ResourcePort{Name: "metrics", Container: 9000}, // host 0: never exported
	)
	err := validateManagedServicePortReferences(m)
	if err == nil || !strings.Contains(err.Error(), "RESOURCE_PORT_METRICS") || !strings.Contains(err.Error(), "managed_service.arguments[1]") {
		t.Fatalf("error = %v, want the unexported metrics reference named at its argument", err)
	}
	if strings.Contains(err.Error(), "RESOURCE_PORT_UPSTREAM") {
		t.Fatalf("error = %v; the activity-network upstream resolves to its container port", err)
	}
}

func TestPortReferenceToUndeclaredPortIsRefused(t *testing.T) {
	m := portReferenceManifest(nil, map[string]string{"METRICS_URL": "http://127.0.0.1:${RESOURCE_PORT_ADMIN}"}, nil, ResourcePort{Name: "http", Host: 8080})
	err := validateManagedServicePortReferences(m)
	if err == nil || !strings.Contains(err.Error(), "managed_service.environment.METRICS_URL") || !strings.Contains(err.Error(), "no declared port") {
		t.Fatalf("error = %v, want the undeclared port reported at its environment key", err)
	}
}

func TestPortReferenceToAnExportedPortIsAccepted(t *testing.T) {
	m := portReferenceManifest(
		[]string{"--port=${RESOURCE_PORT_HTTP}", "--data=${RESOURCE_DATA_DIR}/x"}, map[string]string{"A": "$RESOURCE_PORT_HTTP"}, nil,
		ResourcePort{Name: "http", Host: 8080},
	)
	if err := validateManagedServicePortReferences(m); err != nil {
		t.Fatalf("error = %v, want accepted", err)
	}
}

func TestPortReferenceInPlatformArgumentsIsChecked(t *testing.T) {
	m := portReferenceManifest(nil, nil, nil, ResourcePort{Name: "http", Host: 8080})
	m.ManagedService.ArgumentsByPlatform = map[string][]string{"windows": {"--p=${RESOURCE_PORT_NOPE}"}}
	if err := validateManagedServicePortReferences(m); err == nil || !strings.Contains(err.Error(), "arguments_by_platform[windows]") {
		t.Fatalf("error = %v, want the platform override checked", err)
	}
}

// Every managed-service manifest in the repository passes today, and keeps
// passing: this reads them from disk so a new reference is checked at once.
func TestEveryRealManagedServiceManifestResolvesItsPortReferences(t *testing.T) {
	root := os.Getenv("VROOLI_TEST_REPO_ROOT")
	if root == "" {
		root = filepath.Join("..", "..", "..")
	}
	paths, err := filepath.Glob(filepath.Join(root, "resources", "*", "resource.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no resource manifests under %s: %v", root, err)
	}
	checked := 0
	for _, path := range paths {
		loaded, err := Load(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if loaded.ManagedService == nil {
			continue
		}
		checked++
		if err := validateManagedServicePortReferences(loaded); err != nil {
			t.Errorf("%s: %v", filepath.Base(filepath.Dir(path)), err)
		}
	}
	if checked == 0 {
		t.Fatal("no managed-service manifest was checked")
	}
	t.Logf("checked %d managed-service manifests", checked)
}
