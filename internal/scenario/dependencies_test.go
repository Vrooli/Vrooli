//nolint:goconst // test data deliberately reuses stable scenario fixtures.
package scenario

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestReadServiceLoadsCanonicalDependencyMaps(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		Dependencies: Dependencies{
			Resources: map[string]Dependency{
				"postgres": {
					Enabled:  true,
					Required: true,
					Purpose:  "Store application data",
					Config:   json.RawMessage(`{"database":"alpha_db"}`),
				},
				"redis": {
					Enabled:     true,
					Description: "Cache responses",
				},
			},
			Scenarios: map[string]Dependency{
				"test-genie": {
					Enabled:     true,
					Description: "Run extended tests",
				},
			},
		},
	})

	manifest, err := ReadService(servicePath)
	if err != nil {
		t.Fatalf("ReadService: %v", err)
	}

	postgres, ok := manifest.Dependencies.Resources["postgres"]
	if !ok {
		t.Fatalf("expected postgres dependency to be loaded")
	}
	if !postgres.Required || !postgres.Enabled {
		t.Fatalf("postgres flags = %+v", postgres)
	}
	if postgres.Type != "resource" {
		t.Fatalf("postgres type = %q", postgres.Type)
	}
	var postgresConfig map[string]any
	if err := json.Unmarshal(postgres.Config, &postgresConfig); err != nil {
		t.Fatalf("decode postgres config: %v", err)
	}
	if postgresConfig["database"] != "alpha_db" {
		t.Fatalf("postgres config database = %#v", postgresConfig["database"])
	}

	redis, ok := manifest.Dependencies.Resources["redis"]
	if !ok {
		t.Fatalf("expected redis dependency to be loaded")
	}
	if redis.Required {
		t.Fatalf("redis should stay optional: %+v", redis)
	}
	if !redis.Enabled {
		t.Fatalf("redis should default to enabled when declared: %+v", redis)
	}
	if policy := redis.NormalizedStartupPolicy(); policy != DependencyStartupPolicyTryStart {
		t.Fatalf("redis policy = %q, want try_start", policy)
	}

	testGenie, ok := manifest.Dependencies.Scenarios["test-genie"]
	if !ok {
		t.Fatalf("expected test-genie scenario dependency to be loaded")
	}
	if testGenie.Required {
		t.Fatalf("test-genie should stay optional: %+v", testGenie)
	}
	if !testGenie.Enabled {
		t.Fatalf("test-genie should default to enabled when declared: %+v", testGenie)
	}
	if testGenie.Type != "scenario" {
		t.Fatalf("test-genie type = %q", testGenie.Type)
	}
}

func TestDependencyPreservesExtraConfigKeysRoundTrip(t *testing.T) {
	input := []byte(`{
        "type": "ollama",
        "enabled": true,
        "required": false,
        "startup_policy": "try_start",
        "description": "Local LLM",
        "config": {
          "models": ["qwen3:4b", {"name": "nomic-embed-text"}],
          "fallback": "openrouter"
        }
    }`)

	var got Dependency
	if err := json.Unmarshal(input, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if got.Type != "ollama" || got.StartupPolicy != "try_start" || got.Description != "Local LLM" {
		t.Fatalf("typed fields corrupted: %+v", got)
	}
	if !got.Enabled || got.Required {
		t.Fatalf("enabled/required wrong: %+v", got)
	}
	if len(got.Config) == 0 {
		t.Fatalf("expected Config to capture extra keys, got empty")
	}
	var cfg map[string]any
	if err := json.Unmarshal(got.Config, &cfg); err != nil {
		t.Fatalf("Config is not a JSON object: %v", err)
	}
	if _, ok := cfg["models"]; !ok {
		t.Errorf("Config missing 'models': %s", got.Config)
	}
	if cfg["fallback"] != "openrouter" {
		t.Errorf("Config missing 'fallback': %s", got.Config)
	}

	// Round-trip: marshal, unmarshal, confirm extra keys survive.
	out, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var again Dependency
	if err := json.Unmarshal(out, &again); err != nil {
		t.Fatalf("unmarshal round-trip: %v", err)
	}
	if again.Type != got.Type || again.StartupPolicy != got.StartupPolicy || again.Description != got.Description {
		t.Fatalf("typed fields drifted on round-trip: %+v vs %+v", again, got)
	}
	if len(again.Config) == 0 {
		t.Fatalf("Config dropped on round-trip")
	}
	var cfgAgain map[string]any
	if err := json.Unmarshal(again.Config, &cfgAgain); err != nil {
		t.Fatalf("Config round-trip not JSON: %v", err)
	}
	if _, ok := cfgAgain["models"]; !ok {
		t.Errorf("'models' lost on round-trip: %s", again.Config)
	}
	if cfgAgain["fallback"] != "openrouter" {
		t.Errorf("'fallback' lost on round-trip: %s", again.Config)
	}
}

func TestDependencyCapturesLegacyTopLevelConfigKeys(t *testing.T) {
	input := []byte(`{
        "type": "ollama",
        "enabled": true,
        "models": ["qwen3:4b"]
    }`)

	var got Dependency
	if err := json.Unmarshal(input, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(got.Config, &cfg); err != nil {
		t.Fatalf("Config is not JSON: %v", err)
	}
	if _, ok := cfg["models"]; !ok {
		t.Fatalf("expected legacy top-level models key in Config, got %s", got.Config)
	}
}

func TestDependencyUnmarshalMigratesLegacyDatabaseIntoConfig(t *testing.T) {
	input := []byte(`{"type":"postgres","enabled":true,"required":true,"database":"alpha_db"}`)
	var got Dependency
	if err := json.Unmarshal(input, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	var cfg map[string]string
	if err := json.Unmarshal(got.Config, &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if cfg["database"] != "alpha_db" {
		t.Fatalf("config database = %q, want alpha_db", cfg["database"])
	}
	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal normalized dependency: %v", err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &keys); err != nil {
		t.Fatalf("decode normalized dependency: %v", err)
	}
	if _, legacy := keys["database"]; legacy {
		t.Fatalf("normalized dependency retains legacy top-level database: %s", encoded)
	}
	if _, canonical := keys["config"]; !canonical {
		t.Fatalf("normalized dependency has no config: %s", encoded)
	}
}

func TestDependencyLegacyDatabaseOverridesConfigDuringMigration(t *testing.T) {
	input := []byte(`{"database":"legacy_db","config":{"database":"config_db","sslmode":"require"}}`)
	var got Dependency
	if err := json.Unmarshal(input, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	var cfg map[string]string
	if err := json.Unmarshal(got.Config, &cfg); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if cfg["database"] != "legacy_db" || cfg["sslmode"] != "require" {
		t.Fatalf("migrated config = %#v, want legacy database override and preserved sslmode", cfg)
	}
}

func TestScenarioDependencyContractRoundTrip(t *testing.T) {
	input := []byte(`{
        "type": "scenario",
        "enabled": true,
        "required": false,
        "versionRange": ">=2.3.0 <3.0.0",
        "runtime_only": true,
        "runtime_only_rationale": "Loaded only when the operator enables remote publishing"
    }`)

	var dependency Dependency
	if err := json.Unmarshal(input, &dependency); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if err := dependency.Validate("scenarios", "publisher"); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if dependency.VersionRange != ">=2.3.0 <3.0.0" || !dependency.RuntimeOnly || dependency.RuntimeOnlyRationale == "" {
		t.Fatalf("canonical scenario fields were not decoded: %+v", dependency)
	}

	encoded, err := json.Marshal(dependency)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var roundTrip Dependency
	if err := json.Unmarshal(encoded, &roundTrip); err != nil {
		t.Fatalf("unmarshal round-trip: %v", err)
	}
	if roundTrip.VersionRange != dependency.VersionRange || roundTrip.RuntimeOnly != dependency.RuntimeOnly || roundTrip.RuntimeOnlyRationale != dependency.RuntimeOnlyRationale {
		t.Fatalf("scenario dependency fields drifted: got %+v want %+v", roundTrip, dependency)
	}
}

func TestRuntimeOnlyDependencyRequiresRationale(t *testing.T) {
	err := (Dependency{Enabled: true, RuntimeOnly: true}).Validate("scenarios", "publisher")
	if err == nil || !strings.Contains(err.Error(), "runtime_only_rationale") {
		t.Fatalf("Validate() error = %v, want runtime_only_rationale requirement", err)
	}
}

func TestDependencyNormalizedStartupPolicyUsesContractDefaults(t *testing.T) {
	if policy := (Dependency{Enabled: true, Required: true}).NormalizedStartupPolicy(); policy != DependencyStartupPolicyMustStart {
		t.Fatalf("required dependency policy = %q, want %q", policy, DependencyStartupPolicyMustStart)
	}
	if policy := (Dependency{Enabled: true, Required: false}).NormalizedStartupPolicy(); policy != DependencyStartupPolicyTryStart {
		t.Fatalf("optional dependency policy = %q, want %q", policy, DependencyStartupPolicyTryStart)
	}
	if policy := (Dependency{Enabled: false, Required: true, StartupPolicy: DependencyStartupPolicyMustStart}).NormalizedStartupPolicy(); policy != DependencyStartupPolicyIgnore {
		t.Fatalf("disabled dependency policy = %q, want %q", policy, DependencyStartupPolicyIgnore)
	}
}

func TestDependencyNormalizedFreshnessPolicyDefaults(t *testing.T) {
	if p := (Dependency{Enabled: true, Required: true}).NormalizedFreshnessPolicy(); p != DependencyFreshnessPolicyReuseRunning {
		t.Fatalf("default freshness policy = %q, want %q", p, DependencyFreshnessPolicyReuseRunning)
	}
	if p := (Dependency{FreshnessPolicy: DependencyFreshnessPolicyReuseRunning}).NormalizedFreshnessPolicy(); p != DependencyFreshnessPolicyReuseRunning {
		t.Fatalf("explicit freshness policy = %q, want %q", p, DependencyFreshnessPolicyReuseRunning)
	}
}

func TestDependencyFreshnessPolicyRoundTrip(t *testing.T) {
	dep := Dependency{Enabled: true, Required: true, StartupPolicy: DependencyStartupPolicyMustStart, FreshnessPolicy: DependencyFreshnessPolicyRebuildOnly}
	data, err := json.Marshal(dep)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(data), `"freshness_policy":"rebuild_only"`) {
		t.Fatalf("marshaled dependency missing freshness_policy: %s", data)
	}
	var got Dependency
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.FreshnessPolicy != DependencyFreshnessPolicyRebuildOnly {
		t.Fatalf("round-trip freshness_policy = %q", got.FreshnessPolicy)
	}
	if len(got.Config) != 0 {
		t.Fatalf("freshness_policy must not leak into config: %s", got.Config)
	}
}

func TestDependencyIncludeUIRoundTrip(t *testing.T) {
	var dependency Dependency
	if err := json.Unmarshal([]byte(`{"bundle_policy":"embed","include_ui":true}`), &dependency); err != nil {
		t.Fatalf("unmarshal dependency: %v", err)
	}
	if !dependency.IncludeUI {
		t.Fatal("include_ui was not decoded into the typed dependency field")
	}
	if len(dependency.Config) != 0 {
		t.Fatalf("include_ui was incorrectly retained as arbitrary config: %s", dependency.Config)
	}
	encoded, err := json.Marshal(dependency)
	if err != nil {
		t.Fatalf("marshal dependency: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("decode encoded dependency: %v", err)
	}
	var includeUI bool
	if err := json.Unmarshal(fields["include_ui"], &includeUI); err != nil || !includeUI {
		t.Fatalf("encoded include_ui = %v (raw %s), err=%v", includeUI, fields["include_ui"], err)
	}
	if _, exists := fields["config"]; exists {
		t.Fatalf("include_ui was re-encoded under config: %s", encoded)
	}
}

func TestReadServiceRejectsFreshnessPolicyOnIgnoreEdge(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		Dependencies: Dependencies{
			Scenarios: map[string]Dependency{
				"beta": {
					StartupPolicy:   DependencyStartupPolicyIgnore,
					FreshnessPolicy: DependencyFreshnessPolicyReuseRunning,
				},
			},
		},
	})
	if _, err := ReadService(servicePath); err == nil || !strings.Contains(err.Error(), "freshness_policy") {
		t.Fatalf("ReadService error = %v, want freshness_policy/ignore rejection", err)
	}
}

func TestReadServiceRejectsInvalidFreshnessPolicy(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		Dependencies: Dependencies{
			Scenarios: map[string]Dependency{
				"beta": {
					Required:        true,
					StartupPolicy:   DependencyStartupPolicyMustStart,
					FreshnessPolicy: "bounce_always",
				},
			},
		},
	})
	if _, err := ReadService(servicePath); err == nil || !strings.Contains(err.Error(), "freshness_policy must be one of") {
		t.Fatalf("ReadService error = %v, want invalid-enum rejection", err)
	}
}

func TestReadServiceRejectsRequiredDependencyWithIgnorePolicy(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		Dependencies: Dependencies{
			Resources: map[string]Dependency{
				"postgres": {
					Required:      true,
					StartupPolicy: DependencyStartupPolicyIgnore,
				},
			},
		},
	})

	if _, err := ReadService(servicePath); err == nil || !strings.Contains(err.Error(), "resources.postgres is required") {
		t.Fatalf("ReadService error = %v", err)
	}
}

func TestReadServiceRejectsDisagreementWithoutSupervisionPrecedence(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteJSON(t, servicePath, ServiceManifest{
		Version: "1.0.0",
		Service: ServiceMetadata{Name: "alpha"},
		Dependencies: Dependencies{
			Scenarios: map[string]Dependency{
				"beta": {
					Required:      true,
					StartupPolicy: DependencyStartupPolicyTryStart,
				},
			},
		},
	})

	if _, err := ReadService(servicePath); err == nil || !strings.Contains(err.Error(), "supervision_precedence") {
		t.Fatalf("ReadService error = %v, want explicit precedence marker", err)
	}
}

func TestDependencySupervisionIntentPrecedenceTable(t *testing.T) {
	tests := []struct {
		name string
		dep  Dependency
		want string
	}{
		{"required must-start", Dependency{Enabled: true, Required: true, StartupPolicy: DependencyStartupPolicyMustStart}, DependencyStartupPolicyMustStart},
		{"required try-start acknowledged", Dependency{Enabled: true, Required: true, StartupPolicy: DependencyStartupPolicyTryStart, SupervisionPrecedence: DependencySupervisionPrecedenceRequired}, DependencyStartupPolicyMustStart},
		{"required absent", Dependency{Enabled: true, Required: true}, DependencyStartupPolicyMustStart},
		{"optional must-start acknowledged", Dependency{Enabled: true, StartupPolicy: DependencyStartupPolicyMustStart, SupervisionPrecedence: DependencySupervisionPrecedenceStartupPolicy}, DependencyStartupPolicyMustStart},
		{"optional try-start", Dependency{Enabled: true, StartupPolicy: DependencyStartupPolicyTryStart}, DependencyStartupPolicyTryStart},
		{"optional ignore", Dependency{Enabled: true, StartupPolicy: DependencyStartupPolicyIgnore}, DependencyStartupPolicyIgnore},
		{"optional absent", Dependency{Enabled: true}, DependencyStartupPolicyTryStart},
		{"disabled", Dependency{Enabled: false, Required: true, StartupPolicy: DependencyStartupPolicyMustStart}, DependencyStartupPolicyIgnore},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.dep.SupervisionIntent(); got != tt.want {
				t.Fatalf("SupervisionIntent() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReadServiceDisabledDependencySkipsContradictoryPolicyValidation(t *testing.T) {
	root := t.TempDir()
	servicePath := filepath.Join(root, "service.json")
	testkitgo.WriteFile(t, servicePath, `{
  "version": "1.0.0",
  "service": {"name": "alpha"},
  "dependencies": {
    "resources": {
      "postgres": {
        "enabled": false,
        "required": true,
        "startup_policy": "ignore"
      }
    },
    "scenarios": {
      "beta": {
        "enabled": false,
        "required": true,
        "startup_policy": "try_start"
      }
    }
  }
}`)

	if _, err := ReadService(servicePath); err != nil {
		t.Fatalf("ReadService: %v", err)
	}
}
