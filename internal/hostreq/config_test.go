package hostreq

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
)

func TestResolveSafeguardConfigAppliesDefaultsAndOperatorOverrides(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{
		Name: "example",
		Config: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"reservation": map[string]any{"type": "string", "default": "512M-:256M"},
				"enabled":     map[string]any{"type": "boolean", "default": false},
			},
		},
	}
	config, configError, unconfigured := resolveSafeguardConfig("example", manifest, map[string]any{
		"reservation": "768M",
		"enabled":     true,
	}, true)
	if configError != "" {
		t.Fatal(configError)
	}
	if unconfigured != "" {
		t.Fatalf("unexpected unconfigured reason: %q", unconfigured)
	}
	if got, ok := config["reservation"].(string); !ok || got != "768M" {
		t.Fatalf("reservation = %#v, want 768M", config["reservation"])
	}
	if got, ok := config["enabled"].(bool); !ok || !got {
		t.Fatalf("enabled = %#v, want true", config["enabled"])
	}
}

func TestResolveSafeguardConfigRejectsInvalidParameterWithoutFallback(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{
		Name: "example",
		Config: map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties": map[string]any{
				"experience": map[string]any{"type": "string", "enum": []any{"login-screen", "observe-only"}, "default": "observe-only"},
			},
		},
	}
	config, configError, _ := resolveSafeguardConfig("example", manifest, map[string]any{"experience": "direct-desktop"}, true)
	if config != nil || !strings.Contains(configError, "experience") {
		t.Fatalf("config=%#v error=%q; want rejection naming experience", config, configError)
	}
}

func TestResolveSafeguardConfigTreatsUnconfiguredOptionalAsNotApplicable(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{
		Name: "example",
		Config: map[string]any{
			"type":     "object",
			"required": []any{"target"},
			"properties": map[string]any{
				"target": map[string]any{"type": "string", "minLength": float64(1)},
			},
		},
	}
	config, configError, unconfigured := resolveSafeguardConfig("example", manifest, nil, false)
	if configError != "" || config == nil || !strings.Contains(unconfigured, "target") {
		t.Fatalf("config=%#v error=%q unconfigured=%q", config, configError, unconfigured)
	}
}

func TestResolveSafeguardConfigKeepsMissingRequiredConfigInvalid(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{
		Name: "example",
		Config: map[string]any{
			"type":     "object",
			"required": []any{"target"},
			"properties": map[string]any{
				"target": map[string]any{"type": "string", "minLength": float64(1)},
			},
		},
	}
	config, configError, unconfigured := resolveSafeguardConfig("example", manifest, nil, true)
	if config != nil || unconfigured != "" || !strings.Contains(configError, "target") {
		t.Fatalf("config=%#v error=%q unconfigured=%q", config, configError, unconfigured)
	}
}

func TestResolveSafeguardConfigRejectsUnknownAfterDefaultsAreComposed(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{Name: "example", Config: map[string]any{
		"type": "object", "properties": map[string]any{
			"mode": map[string]any{"type": "string", "default": "safe"},
		},
	}}
	config, configError, _ := resolveSafeguardConfig("example", manifest, map[string]any{"unexpected": true}, true)
	if config != nil || !strings.Contains(configError, "unknown configuration field unexpected") {
		t.Fatalf("config=%#v error=%q; want unknown field refusal", config, configError)
	}
}

func TestResolveSafeguardConfigRejectsSensitiveComposedValue(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{Name: "example", Config: map[string]any{
		"type": "object", "properties": map[string]any{
			"endpoint": map[string]any{"type": "string", "default": "https://collector.invalid"},
			"token":    map[string]any{"type": "string", "sensitive": true},
		},
	}}
	config, configError, _ := resolveSafeguardConfig("example", manifest, map[string]any{"token": "do-not-forward"}, true)
	if config != nil || !strings.Contains(configError, "sensitive configuration field token") || strings.Contains(configError, "do-not-forward") {
		t.Fatalf("config=%#v error=%q; want redacted sensitive field refusal", config, configError)
	}
}

func TestResolveSafeguardConfigRejectsSensitiveNameWithoutSchemaAnnotation(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{Name: "example", Config: map[string]any{
		"type": "object", "properties": map[string]any{
			"apiToken": map[string]any{"type": "string"},
		},
	}}
	config, configError, _ := resolveSafeguardConfig("example", manifest, map[string]any{"apiToken": "do-not-forward"}, true)
	if config != nil || !strings.Contains(configError, "sensitive configuration field apiToken") || strings.Contains(configError, "do-not-forward") {
		t.Fatalf("config=%#v error=%q; want redacted sensitive-name refusal", config, configError)
	}
}

func TestResolveSafeguardConfigValidatesOptionalCompositionBeforeDeferral(t *testing.T) {
	manifest := hostreqkit.SafeguardManifest{Name: "example", Config: map[string]any{
		"type": "object", "required": []any{"target"}, "properties": map[string]any{
			"target":  map[string]any{"type": "string"},
			"enabled": map[string]any{"type": "boolean", "default": "not-a-bool"},
		},
	}}
	config, configError, unconfigured := resolveSafeguardConfig("example", manifest, nil, false)
	if config != nil || configError == "" || unconfigured != "" {
		t.Fatalf("config=%#v error=%q unconfigured=%q; invalid defaults must not be deferred", config, configError, unconfigured)
	}
}

func TestValidateSafeguardConfigRefusesUnknownPartialField(t *testing.T) {
	if err := ValidateSafeguardConfig("netconsole", map[string]any{"target": "collector", "secret_alias": "x"}); err == nil || !strings.Contains(err.Error(), "unknown configuration field secret_alias") {
		t.Fatalf("unknown field error=%v", err)
	}
}

func TestResolvedRequirementConfigAccessorsAreTyped(t *testing.T) {
	requirement := hostreqspec.ResolvedRequirement{Config: map[string]any{
		"text":     "value",
		"count":    float64(3),
		"enabled":  true,
		"fraction": 1.5,
	}}
	if got, ok := requirement.ConfigString("text"); !ok || got != "value" {
		t.Fatalf("ConfigString = %q, %v", got, ok)
	}
	if got, ok := requirement.ConfigInt("count"); !ok || got != 3 {
		t.Fatalf("ConfigInt = %d, %v", got, ok)
	}
	if got, ok := requirement.ConfigBool("enabled"); !ok || !got {
		t.Fatalf("ConfigBool = %v, %v", got, ok)
	}
	if _, ok := requirement.ConfigInt("fraction"); ok {
		t.Fatal("fractional ConfigInt unexpectedly accepted")
	}
}

func TestResolveSafeguardCarriesOperatorConfigToRequirement(t *testing.T) {
	root := t.TempDir()
	state := `{"version":"1.0.0","updated_at":"2026-08-05T17:24:03Z","host_safeguards":{"netconsole":{"config":{"target":"6666@10.0.0.5/dev,6666@10.0.0.6/00:11:22:33:44:55"}}}}`
	if err := os.WriteFile(operatorStatePathForTest(t, root), []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}
	requirement, err := ResolveSafeguard(root, "netconsole", "linux")
	if err != nil {
		t.Fatal(err)
	}
	if requirement.ConfigError != "" {
		t.Fatalf("ConfigError = %q", requirement.ConfigError)
	}
	if got, ok := requirement.ConfigString("target"); !ok || got == "" {
		t.Fatalf("target config = %q, %v", got, ok)
	}
}

func TestResolveHostRequirementsIsReadOnlyAccessor(t *testing.T) {
	root := t.TempDir()
	testscenario.WriteProjectService(t, root, scenario.ServiceManifest{
		Service: scenario.ServiceMetadata{Name: "vrooli"},
		HostSafeguards: []hostreqspec.Declaration{{
			Name:     "remote_desktop_access",
			Required: false,
			Reason:   "test remote desktop resolution",
			When:     []string{"setup"},
		}},
	})

	resolution, err := ResolveHostRequirements(root, t.TempDir(), ResolveOptions{
		Environment: "development",
		When:        "setup",
		Resources:   "none",
		Scenarios:   "none",
		Platform:    "linux",
	})
	if err != nil {
		t.Fatalf("ResolveHostRequirements: %v", err)
	}
	requirement := findRequirement(t, resolution.Safeguards, "remote_desktop_access")
	if got, ok := requirement.ConfigString("experience"); !ok || got != "observe-only" {
		t.Fatalf("experience config = %q, %v; want observe-only", got, ok)
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "operator-state.json")); !os.IsNotExist(err) {
		t.Fatalf("read-only accessor created operator state: err=%v", err)
	}
}
