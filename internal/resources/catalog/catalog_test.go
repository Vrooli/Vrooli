package catalog

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/storage"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/operatorstate"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	"github.com/vrooli/vrooli/internal/scenario"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
)

func writeOperatorStateFixture(t *testing.T, root, data string) {
	t.Helper()
	t.Setenv("VROOLI_STORAGE_ROOT", filepath.Join(root, "test-storage"))
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		t.Fatalf("create storage resolver: %v", err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	if err != nil {
		t.Fatalf("resolve operator state: %v", err)
	}
	testkitgo.WriteFile(t, filepath.Join(paths.StateDir, operatorstate.StateFile), data)
}

func TestDiscoverReportContinuesAfterInvalidResourceManifest(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testscenario.WriteProjectResourceConfig(t, fixture.Root, "redis", true)
	testscenario.WriteProjectResourceConfig(t, fixture.Root, "broken", true)
	testresource.WriteExternalCLIResourceFixture(t, fixture.Root, "redis", shelltest.BashShebang()+"exit 0\n")
	testresource.WriteMalformedResourceManifest(t, fixture.Root, "broken", `{"name":"broken","driver":`)

	report, err := New(fixture.Root).DiscoverReport(DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverReport: %v", err)
	}
	if len(report.Items) != 1 || report.Items[0].Name != "redis" {
		t.Fatalf("items = %#v", report.Items)
	}
	if len(report.Failures) != 1 {
		t.Fatalf("failures = %#v", report.Failures)
	}
	if report.Failures[0].Name != "broken" {
		t.Fatalf("failure = %#v", report.Failures[0])
	}
	if report.Failures[0].Path != filepath.Join(fixture.Root, "resources", "broken", "resource.json") {
		t.Fatalf("path = %q", report.Failures[0].Path)
	}
}

func TestDiscoverOneDoesNotDependOnGlobalResourceDiscovery(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testscenario.WriteProjectResourceConfig(t, fixture.Root, "redis", true)
	testscenario.WriteProjectResourceConfig(t, fixture.Root, "broken", true)
	testresource.WriteExternalCLIResourceFixture(t, fixture.Root, "redis", shelltest.BashShebang()+"exit 0\n")
	testresource.WriteMalformedResourceManifest(t, fixture.Root, "broken", `{"name":"broken","driver":`)

	item, err := New(fixture.Root).DiscoverOne("redis", DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverOne(redis): %v", err)
	}
	if item == nil || item.Name != "redis" {
		t.Fatalf("item = %#v", item)
	}
}

func TestOperatorStateOverridesProjectResourceEnabledDefault(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testscenario.WriteProjectResourceConfig(t, fixture.Root, "redis", true)
	testresource.WriteExternalCLIResourceFixture(t, fixture.Root, "redis", shelltest.BashShebang()+"exit 0\n")
	writeOperatorStateFixture(t, fixture.Root, `{
  "$schema": ".vrooli/schemas/operator-state.schema.json",
  "version": "1.0.0",
  "updated_at": "2026-08-12T00:00:00Z",
  "resources": {"redis": {"enabled": false}}
}`)

	item, err := New(fixture.Root).DiscoverOne("redis", DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverOne(redis): %v", err)
	}
	if item == nil {
		t.Fatal("DiscoverOne(redis) returned nil")
	}
	if item.Enabled {
		t.Fatalf("resource remained enabled despite operator-state override: %#v", item)
	}
	if item.Config.Enabled {
		t.Fatalf("config remained enabled despite operator-state override: %#v", item.Config)
	}
}

func TestDiscoverReportsScenarioConsumerForOperatorDisabledResource(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testscenario.WriteProjectResourceConfig(t, fixture.Root, "sherpa-onnx", false)
	writeOperatorStateFixture(t, fixture.Root, `{"version":"1.0.0","resources":{"sherpa-onnx":{"enabled":false}}}`)
	testresource.WriteExternalCLIResourceFixture(t, fixture.Root, "sherpa-onnx", shelltest.BashShebang()+"exit 0\n")
	testscenario.WriteScenarioService(t, fixture.Root, "audio-tools", testscenario.ScenarioServiceManifest(
		"audio-tools",
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"sherpa-onnx": {Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart},
		}}),
	))

	item, err := New(fixture.Root).DiscoverOne("sherpa-onnx", DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverOne: %v", err)
	}
	if item == nil || item.Enabled {
		t.Fatalf("item = %#v, want disabled", item)
	}
	if len(item.DisabledDependencyConsumers) != 1 || item.DisabledDependencyConsumers[0].Scenario != "audio-tools" || item.DisabledDependencyConsumers[0].StartupPolicy != scenario.DependencyStartupPolicyTryStart {
		t.Fatalf("disabled consumers = %#v", item.DisabledDependencyConsumers)
	}
}

func TestScenarioDependencyEnablesResourceWithoutProjectEntry(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testresource.WriteExternalCLIResourceFixture(t, fixture.Root, "whisper", shelltest.BashShebang()+"exit 0\n")
	testscenario.WriteScenarioService(t, fixture.Root, "audio-tools", testscenario.ScenarioServiceManifest(
		"audio-tools",
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"whisper": {StartupPolicy: scenario.DependencyStartupPolicyTryStart},
		}}),
	))

	item, err := New(fixture.Root).DiscoverOne("whisper", DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverOne: %v", err)
	}
	if item == nil || !item.Enabled {
		t.Fatalf("item = %#v, want enabled by scenario declaration", item)
	}
}

func TestDiscoverReportUsesSharedScenarioResourceInventory(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testkitgo.WriteFile(t, filepath.Join(fixture.Root, ".vrooli", "service.json"), `{
  "dependencies": {"resources": {
    "project-off": {"enabled": false, "description": "project choice"},
    "operator-off": {"enabled": true, "description": "operator choice"},
    "operator-on": {"enabled": false, "description": "operator enables"},
    "ignored-off": {"enabled": false}
  }}
}`)
	for _, name := range []string{"project-off", "operator-off", "operator-on", "ignored-off", "scenario-default"} {
		testresource.WriteExternalCLIResourceFixture(t, fixture.Root, name, shelltest.BashShebang()+"exit 0\n")
	}

	dependencies := scenario.Dependencies{Resources: map[string]scenario.Dependency{
		"project-off":      {Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyTryStart},
		"operator-off":     {Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart},
		"operator-on":      {Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart},
		"ignored-off":      {Enabled: true, StartupPolicy: scenario.DependencyStartupPolicyIgnore},
		"scenario-default": {Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart, Description: "scenario supplied default"},
	}}
	testscenario.WriteScenarioService(t, fixture.Root, "audio-tools", testscenario.ScenarioServiceManifest(
		"audio-tools",
		testscenario.WithDependencies(dependencies),
	))
	appPath := filepath.Join(fixture.Root, "apps", "media-app")
	testscenario.WriteScenarioServiceAtPath(t, appPath, testscenario.ScenarioServiceManifest(
		"media-app",
		testscenario.WithDependencies(scenario.Dependencies{Resources: map[string]scenario.Dependency{
			"project-off":      {Enabled: true, Required: true, StartupPolicy: scenario.DependencyStartupPolicyMustStart},
			"scenario-default": {Enabled: true, Required: false, StartupPolicy: scenario.DependencyStartupPolicyTryStart, Description: "app supplied default"},
		}}),
	))
	testscenario.WriteMalformedScenarioService(t, fixture.Root, "broken", `{"dependencies": {`)

	disabled := false
	enabled := true
	state := operatorstate.Document{Resources: map[string]operatorstate.EnabledChoice{
		"operator-off": {Enabled: &disabled},
		"operator-on":  {Enabled: &enabled},
	}}
	report, err := NewWithState(fixture.Root, state).DiscoverReport(DiscoverOptions{})
	if err != nil {
		t.Fatalf("DiscoverReport: %v", err)
	}
	items := make(map[string]Resource, len(report.Items))
	for _, item := range report.Items {
		items[item.Name] = item
	}
	if len(items) != 5 {
		t.Fatalf("resource count = %d, want 5", len(items))
	}
	if item := items["project-off"]; item.Enabled || len(item.DisabledDependencyConsumers) != 2 {
		t.Fatalf("project-disabled resource = %+v, want two scenario/app consumers", item)
	}
	consumers := items["project-off"].DisabledDependencyConsumers
	if consumers[0] != (DependencyConsumer{Scenario: "audio-tools", StartupPolicy: scenario.DependencyStartupPolicyTryStart}) ||
		consumers[1] != (DependencyConsumer{Scenario: "media-app", StartupPolicy: scenario.DependencyStartupPolicyMustStart}) {
		t.Fatalf("project-disabled consumers = %#v", consumers)
	}
	if item := items["operator-off"]; item.Enabled || len(item.DisabledDependencyConsumers) != 1 || item.DisabledDependencyConsumers[0].Scenario != "audio-tools" {
		t.Fatalf("operator-disabled resource = %+v", item)
	}
	if item := items["operator-on"]; !item.Enabled || len(item.DisabledDependencyConsumers) != 0 {
		t.Fatalf("operator-enabled resource = %+v", item)
	}
	if item := items["ignored-off"]; item.Enabled || len(item.DisabledDependencyConsumers) != 0 {
		t.Fatalf("ignored consumer = %+v", item)
	}
	if item := items["scenario-default"]; !item.Enabled || item.Required || item.Config.Description != "app supplied default" {
		t.Fatalf("scenario/app default precedence = %+v, want final app declaration", item)
	}
	if len(report.Failures) != 1 || report.Failures[0].Kind != "scenario" ||
		report.Failures[0].Name != "broken" || report.Failures[0].Stage != "load_resource_dependencies" {
		t.Fatalf("scenario parse failures = %#v", report.Failures)
	}
	if item, err := NewWithState(fixture.Root, state).DiscoverOne("project-off", DiscoverOptions{}); err != nil || item == nil {
		t.Fatalf("targeted discovery should remain usable despite unrelated malformed scenario: item=%#v err=%v", item, err)
	}
	if _, err := NewWithState(fixture.Root, state).Discover(DiscoverOptions{}); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("fail-fast discovery error = %v, want malformed scenario attribution", err)
	}
}

func TestReadConfigEntriesToleratesUnknownServiceManifestFields(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	testkitgo.WriteFile(t, filepath.Join(fixture.Root, ".vrooli", "service.json"), `{
  "dependencies": {"resources": {"redis": {
    "enabled": true,
    "required": true,
    "description": "Cache responses",
    "future_dependency_field": {"mode": "new"}
  }}},
  "future_manifest_field": {"version": 2}
}`)

	entries, err := New(fixture.Root).ReadConfigEntries()
	if err != nil {
		t.Fatalf("ReadConfigEntries: %v", err)
	}
	if got := entries["redis"]; !got.Enabled || !got.Required || got.Description != "Cache responses" {
		t.Fatalf("redis config = %+v", got)
	}
	disabled := false
	withState, err := New(fixture.Root).ReadConfigEntriesWithState(operatorstate.Document{
		Resources: map[string]operatorstate.EnabledChoice{"redis": {Enabled: &disabled}},
	})
	if err != nil {
		t.Fatalf("ReadConfigEntriesWithState: %v", err)
	}
	if got := withState["redis"]; got.Enabled || !got.Required || got.Description != "Cache responses" {
		t.Fatalf("redis config with operator choice = %+v", got)
	}
}
