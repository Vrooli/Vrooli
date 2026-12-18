//nolint:goconst // test data deliberately reuses stable scenario fixtures.
package scenario

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

// AI_CHECK: GO_MIGRATION_TEST_QUALITY=6 | LAST: 2026-04-13

func TestReadServiceParsesHostRequirements(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, ".vrooli", "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		HostTools: []hostreqspec.Declaration{{
			Name:     "docker",
			Required: true,
			Reason:   "run containers",
			When:     []string{"setup"},
		}},
		HostSafeguards: []hostreqspec.Declaration{{
			Name:      "remote_session_protection",
			Required:  false,
			Reason:    "protect sessions",
			Platforms: []string{"linux"},
		}},
	})

	manifest, err := ReadService(servicePath)
	if err != nil {
		t.Fatalf("ReadService: %v", err)
	}
	if len(manifest.HostTools) != 1 || manifest.HostTools[0].Name != "docker" {
		t.Fatalf("hostTools = %+v", manifest.HostTools)
	}
	if len(manifest.HostSafeguards) != 1 || manifest.HostSafeguards[0].Name != "remote_session_protection" {
		t.Fatalf("hostSafeguards = %+v", manifest.HostSafeguards)
	}
}

func TestReadServiceRejectsDuplicateHostRequirements(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, ".vrooli", "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		HostTools: []hostreqspec.Declaration{
			{Name: "docker", Required: true, Reason: "one"},
			{Name: "docker", Required: false, Reason: "two"},
		},
	})

	if _, err := ReadService(servicePath); err == nil || !strings.Contains(err.Error(), `duplicate tool declaration "docker"`) {
		t.Fatalf("ReadService error = %v", err)
	}
}

func TestReadServiceRejectsDuplicateCredentialDescriptors(t *testing.T) {
	servicePath := filepath.Join(t.TempDir(), ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(servicePath), 0o755); err != nil {
		t.Fatalf("mkdir service directory: %v", err)
	}
	if err := os.WriteFile(servicePath, []byte(`{"version":"1.0.0","service":{"name":"alpha"},"credentials":{"descriptors":[{"logical_id":"vrooli/demo"},{"logical_id":"vrooli/demo"}]}}`), 0o600); err != nil {
		t.Fatalf("write service manifest: %v", err)
	}

	if _, err := ReadService(servicePath); err == nil || !strings.Contains(err.Error(), "declares credential vrooli/demo:value more than once") {
		t.Fatalf("ReadService error = %v", err)
	}
}

func TestReadServiceAcceptsCredentialConsumerProvenance(t *testing.T) {
	servicePath := filepath.Join(t.TempDir(), ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(servicePath), 0o755); err != nil {
		t.Fatalf("mkdir service directory: %v", err)
	}
	if err := os.WriteFile(servicePath, []byte(`{"version":"1.0.0","service":{"name":"alpha"},"credentials":{"descriptors":[{"logical_id":"vrooli/demo","field":"token"}],"consumers":[{"logical_id":"vrooli/demo","field":"token"}]}}`), 0o600); err != nil {
		t.Fatalf("write service manifest: %v", err)
	}

	if _, err := ReadService(servicePath); err != nil {
		t.Fatalf("ReadService rejected consumer provenance: %v", err)
	}
}

func TestReadServiceAcceptsMultipleTunnelManagerCredentialConsumers(t *testing.T) {
	servicePath := filepath.Join(t.TempDir(), ".vrooli", "service.json")
	if err := os.MkdirAll(filepath.Dir(servicePath), 0o755); err != nil {
		t.Fatalf("mkdir service directory: %v", err)
	}
	manifest := `{"version":"1.0.0","service":{"name":"tunnel-manager"},"credentials":{"descriptors":[{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-account-id"},{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-tunnel-id"},{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-api-token"},{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-connector-token"}],"consumers":[{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-api-token"},{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-account-id"},{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-tunnel-id"},{"logical_id":"vrooli/tunnel-manager","field":"cloudflare-connector-token"}]}}`
	if err := os.WriteFile(servicePath, []byte(manifest), 0o600); err != nil {
		t.Fatalf("write service manifest: %v", err)
	}

	if _, err := ReadService(servicePath); err != nil {
		t.Fatalf("ReadService rejected tunnel-manager credential provenance: %v", err)
	}
}

func TestReadServiceAcceptsGoModuleCLIContract(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, ".vrooli", "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		CLI: &CLIConfig{
			Enabled: true,
			Command: "alpha",
			Adapter: CLIAdapterConfig{
				Kind:      "go_module",
				ModuleDir: "cli",
			},
			SourceBuild: &CLISourceBuildConfig{Kind: "go_module"},
			Freshness:   &CLIFreshnessCheck{Inputs: []string{"cli/**", ".vrooli/service.json"}},
		},
	})

	manifest, err := ReadService(servicePath)
	if err != nil {
		t.Fatalf("ReadService: %v", err)
	}
	if !manifest.CLIEnabled() {
		t.Fatal("expected cli to be enabled")
	}
	if manifest.CLI.Invoke.Kind != "installed_command" {
		t.Fatalf("invoke kind = %q, want installed_command", manifest.CLI.Invoke.Kind)
	}
	if manifest.CLI.Invoke.Command != "alpha" {
		t.Fatalf("invoke command = %q, want alpha", manifest.CLI.Invoke.Command)
	}
	if manifest.CLI.Artifacts.Manifest.Location != CLIArtifactLocationSibling {
		t.Fatalf("manifest artifact location = %q, want %q", manifest.CLI.Artifacts.Manifest.Location, CLIArtifactLocationSibling)
	}
	if manifest.CLI.Artifacts.BuildMetadata.Location != CLIArtifactLocationSibling {
		t.Fatalf("build metadata artifact location = %q, want %q", manifest.CLI.Artifacts.BuildMetadata.Location, CLIArtifactLocationSibling)
	}
}

func TestReadServiceRejectsEnabledCLIWithoutAdapterContract(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, ".vrooli", "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		CLI: &CLIConfig{
			Enabled: true,
			Command: "alpha",
			Adapter: CLIAdapterConfig{
				Kind: "script",
			},
		},
	})

	_, err := ReadService(servicePath)
	if err == nil {
		t.Fatal("expected cli validation error")
	}
	if !strings.Contains(err.Error(), "unsupported cli.adapter.kind") {
		t.Fatalf("unexpected error = %v", err)
	}
}

func TestCLIConfigRequiresCompleteGoModuleContract(t *testing.T) {
	base := CLIConfig{
		Enabled:     true,
		Command:     "alpha",
		Adapter:     CLIAdapterConfig{Kind: "go_module", ModuleDir: "cli"},
		SourceBuild: &CLISourceBuildConfig{Kind: "go_module"},
		Invoke:      CLIInvokeConfig{Kind: "installed_command", Command: "alpha"},
		Freshness:   &CLIFreshnessCheck{Inputs: []string{"cli/**", ".vrooli/service.json"}},
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("Validate() complete contract: %v", err)
	}

	missingSourceBuild := base
	missingSourceBuild.SourceBuild = nil
	if err := missingSourceBuild.Validate(); err == nil || !strings.Contains(err.Error(), "source_build") {
		t.Fatalf("Validate() missing source_build error = %v", err)
	}

	mismatchedInvoke := base
	mismatchedInvoke.Invoke.Command = "beta"
	if err := mismatchedInvoke.Validate(); err == nil || !strings.Contains(err.Error(), "must match") {
		t.Fatalf("Validate() mismatched invoke error = %v", err)
	}
}

func TestReadServiceRejectsInvalidJSON(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteMalformedJSON(t, servicePath, `{"service":`, 0o644)

	if _, err := ReadService(servicePath); err == nil {
		t.Fatalf("expected malformed service json to fail")
	}
}

func TestLoadServiceManifestToleratesUnknownFields(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	if err := os.WriteFile(servicePath, []byte(`{
		"version": "1.0.0",
		"service": {"name": "future-compatible"},
		"dependencies": {
			"resources": {
				"postgres": {
					"enabled": true,
					"required": true,
					"description": "Store application data",
					"future_dependency_field": {"mode": "new"}
				}
			}
		},
		"future_manifest_field": {"version": 2}
	}`), 0o644); err != nil {
		t.Fatalf("write service manifest: %v", err)
	}

	manifest, err := LoadServiceManifest(servicePath)
	if err != nil {
		t.Fatalf("LoadServiceManifest: %v", err)
	}
	postgres, ok := manifest.Dependencies.Resources["postgres"]
	if !ok {
		t.Fatal("expected postgres dependency to be loaded")
	}
	if !postgres.Enabled || !postgres.Required || postgres.Description != "Store application data" {
		t.Fatalf("postgres dependency = %+v", postgres)
	}
}

func TestLoadServiceManifestReadsExactNodeRuntimeSelection(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	if err := os.WriteFile(servicePath, []byte(`{
		"version":"1.0.0",
		"service":{"name":"node-runtime-fixture"},
		"runtime":{"kind":"long_running","auto_restart_default":false,"node":{"version":"22.23.5"}}
	}`), 0o644); err != nil {
		t.Fatalf("write service manifest: %v", err)
	}
	manifest, err := LoadServiceManifest(servicePath)
	if err != nil {
		t.Fatalf("LoadServiceManifest: %v", err)
	}
	if got := manifest.Runtime.Node.Version; got != "22.23.5" {
		t.Fatalf("runtime.node.version = %q, want exact pinned release", got)
	}
	if manifest.Runtime.Kind != "long_running" {
		t.Fatalf("runtime.kind = %q, want existing runtime field preserved", manifest.Runtime.Kind)
	}
	if manifest.Runtime.AutoRestartDefault == nil || *manifest.Runtime.AutoRestartDefault {
		t.Fatalf("runtime.auto_restart_default = %v, want explicit false preserved", manifest.Runtime.AutoRestartDefault)
	}
}

func TestManifestHelpers(t *testing.T) {
	fixedPort := 5432
	manifest := ServiceManifest{
		Ports: map[string]Port{
			"db": {
				Description: "Database",
				Port:        &fixedPort,
			},
			"api": {
				EnvVar:      "API_PORT",
				Description: "API server",
				Range:       "15000-19999",
			},
		},
		Lifecycle: Lifecycle{
			Setup: Phase{
				Description: "Prepare the scenario",
				Steps: []PhaseStep{
					{Name: "install"},
				},
			},
		},
	}

	ports := manifest.SortedPorts()
	if len(ports) != 2 {
		t.Fatalf("port count = %d, want 2", len(ports))
	}
	if ports[0].Name != "api" || ports[1].Name != "db" {
		t.Fatalf("port order = %#v", ports)
	}
	if manifest.PortEnvVar("db") != "DB_PORT" {
		t.Fatalf("PortEnvVar fallback = %q", manifest.PortEnvVar("db"))
	}
	if got := strings.Join(manifest.PortEnvVars(), ","); got != "API_PORT,DB_PORT" {
		t.Fatalf("PortEnvVars = %q", got)
	}
	if got := manifest.PortEnvVar("missing"); got != "" {
		t.Fatalf("PortEnvVar missing = %q, want empty string", got)
	}

	phases := manifest.PhaseSummaries()
	if len(phases) != 9 {
		t.Fatalf("phase count = %d, want 9", len(phases))
	}
	if !phases[0].Defined || phases[0].Name != "setup" || phases[0].Steps != 1 {
		t.Fatalf("setup summary = %#v", phases[0])
	}
	if phases[1].Defined {
		t.Fatalf("develop phase should be undefined, got %#v", phases[1])
	}
}

func TestLifecycleMarshalOmitsZeroPhases(t *testing.T) {
	manifest := ServiceManifest{
		Service: ServiceMetadata{Name: "declared"},
		Lifecycle: Lifecycle{
			Version: "2.0.0",
			Health:  &HealthConfig{},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatalf("decode marshaled manifest: %v", err)
	}
	lifecycle, ok := document["lifecycle"].(map[string]any)
	if !ok {
		t.Fatalf("lifecycle = %#v, want object", document["lifecycle"])
	}
	for _, retiredOrEmpty := range []string{"defaults", "setup", "develop", "build", "deploy", "clean", "test", "backup", "restore", "production", "stop"} {
		if _, exists := lifecycle[retiredOrEmpty]; exists {
			t.Fatalf("zero or retired lifecycle field %q was serialized: %s", retiredOrEmpty, raw)
		}
	}
}

func TestDeclaredComponentContractRoundTrips(t *testing.T) {
	raw := []byte(`{
  "service": {"name": "browser-automation-studio"},
  "components": {
    "api": {
      "role": "api",
      "build": {"kind": "go_module", "dir": "api"},
      "run": {"argv": ["{{bin.api}}"], "port": "api", "data_dirs": ["data/workflows"], "readiness": {"type": "http", "path": "/health", "timeout_ms": 30000}}
    },
    "playwright-driver": {
      "role": "sidecar",
      "build": {"kind": "node_bundle", "dir": "playwright-driver", "output": "playwright-driver/dist/server.js"},
      "run": {"argv": ["node", "dist/server.js"], "cwd": "playwright-driver", "port": "playwright_driver", "supervised_by": "api", "depends_on": [{"component": "api", "wait": "ready"}]}
    }
  },
  "dependencies": {"scenarios": {"landing-page-business-suite": {"required": true, "startup_policy": "try_start", "degraded_behavior": "Local work remains available.", "bundle_policy": "discover"}}},
  "lifecycle": {"setup": {"steps": [{"name": "provision", "exec": ["resource-minio", "create-bucket", "test"], "cwd": "api", "env": {"MODE": "test"}, "on_error": "retry", "retry": {"max_attempts": 3, "delay": 50, "backoff": "linear"}, "timeout": 1000}]}}
}`)

	var manifest ServiceManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got := manifest.Components["playwright-driver"].Run.SupervisedBy; got != "api" {
		t.Fatalf("supervised_by = %q, want api", got)
	}
	dependency := manifest.Dependencies.Scenarios["landing-page-business-suite"]
	if dependency.BundlePolicy != "discover" {
		t.Fatalf("dependency contract = %#v", dependency)
	}
	step := manifest.Lifecycle.Setup.Steps[0]
	if step.OnError != "retry" || step.Retry == nil || step.Retry.MaxAttempts != 3 || step.Timeout != 1000 {
		t.Fatalf("exec step = %#v", step)
	}

	encoded, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, field := range []string{`"components"`, `"bundle_policy"`, `"exec"`, `"on_error"`} {
		if !bytes.Contains(encoded, []byte(field)) {
			t.Fatalf("round-trip output missing %s: %s", field, encoded)
		}
	}

	componentType := reflect.TypeOf(Component{})
	if _, exists := componentType.FieldByName("Secrets"); exists {
		t.Fatal("Component must not introduce a second credential authority")
	}
}

func writeScenarioService(t *testing.T, root, name, description string) {
	t.Helper()
	writeScenarioServiceAtPath(t, filepath.Join(root, "scenarios", name), description)
}

func writeScenarioServiceUnderBase(t *testing.T, baseDir, name, description string) {
	t.Helper()
	writeScenarioServiceAtPath(t, filepath.Join(baseDir, name), description)
}

func writeScenarioServiceAtPath(t *testing.T, scenarioPath, description string) {
	t.Helper()
	name := filepath.Base(scenarioPath)
	testkitgo.WriteJSON(t, filepath.Join(scenarioPath, ".vrooli", "service.json"), ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{
			Name:        name,
			DisplayName: strings.ToUpper(name[:1]) + name[1:],
			Description: description,
		},
		Ports: map[string]Port{
			"api": {EnvVar: "API_PORT", Range: "15000-19999"},
		},
		Lifecycle: Lifecycle{
			Version: "2.0.0",
			Develop: Phase{
				Description: "Run the scenario",
				Steps: []PhaseStep{{
					Name:       "start-api",
					Exec:       []string{"sleep", "10"},
					Background: true,
				}},
			},
		},
	})
}

func newScenarioRepoFixture(t *testing.T, opts ...testkitgo.RepoFixtureOption) string {
	t.Helper()
	fixture := testkitgo.NewRepoFixture(t, opts...)
	fixture.WriteRepoContract(t)
	return fixture.Root
}

func extractPort(t *testing.T, rawURL string) int {
	t.Helper()
	parts := strings.Split(rawURL, ":")
	if len(parts) == 0 {
		t.Fatalf("invalid URL %q", rawURL)
	}
	port := parts[len(parts)-1]
	port = strings.TrimSuffix(port, "/")
	value, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("parse port from %q: %v", rawURL, err)
	}
	return value
}

type fakeScenarioContractPaths struct {
	baseDir     string
	scenarioDir string
	servicePath string
	scenarioKey string
	scopePrefix string
}

func (f fakeScenarioContractPaths) ScenarioBaseDir(root string) string {
	return f.baseDir
}

func (f fakeScenarioContractPaths) ScenarioRootPath(root, name string) string {
	return f.scenarioDir
}

func (f fakeScenarioContractPaths) ScenarioServicePath(root, name, scenarioPath string) string {
	return f.servicePath
}

func (f fakeScenarioContractPaths) ScenarioDirName(root string) string {
	return f.scenarioKey
}

func (f fakeScenarioContractPaths) ScenarioScopePrefix(root string) string {
	return f.scopePrefix
}

func (f fakeScenarioContractPaths) IsFullRepoScope(root, scope string) bool {
	scope = strings.TrimSpace(strings.TrimSuffix(filepath.ToSlash(scope), "/"))
	return scope == "" || scope == "." || scope == "/"
}
