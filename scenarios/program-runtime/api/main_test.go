package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"program-runtime/handlers/bindings"
	registrybindings "program-runtime/internal/bindings"
	"program-runtime/internal/programs"
)

func TestDeclaredPrivateBindingNamesMatchKernelNamespace(t *testing.T) {
	names := programs.DeclaredBindingNames([]programs.BindingSpec{{Scenario: "client-rehearsal", Group: "bounty-cases", Command: "resolve"}})
	require.Equal(t, []string{"client_rehearsal.bounty_cases.resolve"}, names)
}

func TestInferenceCallerCohortDeclaresDemandStartedAIService(t *testing.T) {
	workingDirectory, err := os.Getwd()
	require.NoError(t, err)
	repoRoot := filepath.Clean(filepath.Join(workingDirectory, "../../.."))
	registry, err := registrybindings.Load(repoRoot)
	require.NoError(t, err)
	const dependency = "ai-gateway/inference/run-batch"
	binding, ok := registry.Binding(dependency)
	require.True(t, ok, "the inference target must resolve through the governed registry")

	for _, caller := range []string{"typed-inference", "batch-inference"} {
		t.Run(caller, func(t *testing.T) {
			path := filepath.Join(repoRoot, "scenarios/program-runtime/.vrooli/program-runtime", caller+".json")
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			var contract struct {
				Bindings []struct {
					ID string `json:"id"`
				} `json:"bindings"`
			}
			require.NoError(t, json.Unmarshal(raw, &contract))
			require.Contains(t, contract.Bindings, struct {
				ID string `json:"id"`
			}{ID: dependency}, "caller contract must declare its actual AI Gateway dependency")
			spec := bindings.ProgramBindingSpec(binding, registry.ContractDigest(binding.GetId()))
			require.Equal(t, "ai-gateway", spec.Scenario)
			require.True(t, spec.DemandStart, "the Go control plane owns demand start and lease handling")
		})
	}
}

func TestDeclaredBrowserBindingsUseOnlyTheBrowserAlias(t *testing.T) {
	names := programs.DeclaredBindingNames([]programs.BindingSpec{
		{ID: "device-control/browser/open", Scenario: "device-control", Namespace: "browser", Group: "session", Command: "open"},
		{ID: "device-control/browser/observe", Scenario: "device-control", Namespace: "browser", Command: "observe"},
		{ID: "device-control/browser/act", Scenario: "device-control", Namespace: "browser", Command: "act"},
		{ID: "device-control/browser/sequence", Scenario: "device-control", Namespace: "browser", Command: "run_task"},
		{ID: "device-control/browser/promote-trace", Scenario: "device-control", Namespace: "browser", Command: "promote_trace"},
		{ID: "device-control/browser/draft-trace", Scenario: "device-control", Namespace: "browser", Command: "draft_trace"},
		{ID: "device-control/browser/replay-flow", Scenario: "device-control", Namespace: "browser", Command: "replay_flow"},
	})
	require.Equal(t, []string{"browser.session.open", "browser.observe", "browser.act", "browser.run_task", "browser.promote_trace", "browser.draft_trace", "browser.replay_flow"}, names)
	other := programs.DeclaredBindingNames([]programs.BindingSpec{{ID: "device-control/browser/workflows/get", Scenario: "device-control", Group: "browser", Command: "workflows/get"}})
	require.Equal(t, []string{"device_control.browser.workflows.get"}, other)
}

func TestDeviceControlManifestPublishesOnlyGovernedSessionAliases(t *testing.T) {
	workingDirectory, err := os.Getwd()
	require.NoError(t, err)
	repoRoot := filepath.Clean(filepath.Join(workingDirectory, "../../.."))
	registry, err := registrybindings.LoadFiles(
		filepath.Join(repoRoot, "packages/proto/gen/descriptor/image.binpb"),
		[]string{filepath.Join(repoRoot, "scenarios/device-control/cli/manifest.json")},
	)
	require.NoError(t, err)

	want := map[string]string{
		"device-control/browser/open":          "browser.session.open",
		"device-control/browser/observe":       "browser.observe",
		"device-control/browser/act":           "browser.act",
		"device-control/browser/attach":        "browser.session.attach",
		"device-control/browser/trace":         "browser.session.read_trace",
		"device-control/browser/promote-trace": "browser.promote_trace",
		"device-control/browser/draft-trace":   "browser.draft_trace",
		"device-control/browser/close":         "browser.session.close",
		"device-control/browser/sequence":      "browser.run_task",
		"device-control/browser/replay-flow":   "browser.replay_flow",
	}
	for id, expectedName := range want {
		binding, ok := registry.Binding(id)
		require.Truef(t, ok, "browser manifest binding %s must resolve to its descriptor", id)
		require.Truef(t, bindings.IsBrowserSessionBindingID(id), "only declared browser session IDs receive the invocation-local grant relay: %s", id)
		spec := bindings.ProgramBindingSpec(binding, registry.ContractDigest(binding.GetId()))
		require.Equal(t, expectedName, programs.DeclaredBindingNames([]programs.BindingSpec{spec})[0], "binding %s", id)
		switch binding.GetMethod() {
		case "OpenSession", "AttachSession", "PromoteTrace", "DraftTrace":
			require.Equal(t, "$response", binding.GetRowsField(), "a session or draft must be returned even when its list fields are empty")
		case "RunTask", "ReplayWorkflow":
			require.Equal(t, "results", binding.GetRowsField())
		case "ReadTrace":
			require.Equal(t, "events", binding.GetRowsField())
		}
		require.NotEmpty(t, spec.ContractDigest, "binding %s must have a descriptor-backed contract digest", id)
	}
	for _, binding := range registry.List("device-control", "") {
		if bindings.IsBrowserSessionBindingID(binding.GetId()) {
			continue
		}
		spec := bindings.ProgramBindingSpec(binding, registry.ContractDigest(binding.GetId()))
		require.NotEqual(t, "browser", spec.Namespace, "non-session browser binding %s must not receive browser authority", binding.GetId())
	}
}
