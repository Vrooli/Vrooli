package main

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/navigationmemory"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"go.yaml.in/yaml/v3"
)

func TestSuiteStopsOnSharedLeaseConflict(t *testing.T) {
	if !isHeldLeaseConflict(row{FailureCode: "reset_failed", EvidenceRef: `Device Control returned HTTP 409: device already has a held lease owned by "dc7-suite"`}) {
		t.Fatal("expected a held lease conflict to stop the cohort")
	}
	if isHeldLeaseConflict(row{FailureCode: "reset_failed", EvidenceRef: "target unavailable"}) {
		t.Fatal("ordinary reset failures must remain task results")
	}
}

func TestServingIdentityPreflightRequiresReadyExactLifecycleHealth(t *testing.T) {
	expected := servingIdentity{BuildIdentity: "sha256:selected", StartOperationID: "startop-selected"}
	for _, tc := range []struct {
		name       string
		statusCode int
		response   servingIdentity
		wantErr    string
	}{
		{name: "matching", statusCode: http.StatusOK, response: servingIdentity{BuildIdentity: expected.BuildIdentity, StartOperationID: expected.StartOperationID, Readiness: true}},
		{name: "old build", statusCode: http.StatusOK, response: servingIdentity{BuildIdentity: "sha256-old", StartOperationID: expected.StartOperationID, Readiness: true}, wantErr: "serves build"},
		{name: "old start operation", statusCode: http.StatusOK, response: servingIdentity{BuildIdentity: expected.BuildIdentity, StartOperationID: "startop-old", Readiness: true}, wantErr: "expected lifecycle-selected"},
		{name: "not ready", statusCode: http.StatusOK, response: servingIdentity{BuildIdentity: expected.BuildIdentity, StartOperationID: expected.StartOperationID}, wantErr: "not ready"},
		{name: "missing identity", statusCode: http.StatusOK, response: servingIdentity{Readiness: true}, wantErr: "omits build_identity"},
		{name: "unhealthy", statusCode: http.StatusServiceUnavailable, response: servingIdentity{BuildIdentity: expected.BuildIdentity, StartOperationID: expected.StartOperationID, Readiness: true}, wantErr: "HTTP 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)
				require.NoError(t, json.NewEncoder(w).Encode(tc.response))
			}))
			defer server.Close()
			got, err := verifyServingIdentity(context.Background(), server.Client(), server.URL, expected)
			if tc.wantErr == "" {
				require.NoError(t, err)
				require.Equal(t, expected.BuildIdentity, got.BuildIdentity)
				require.Equal(t, expected.StartOperationID, got.StartOperationID)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}

func TestSuiteCSVAndComparisonKeepExactServingIdentity(t *testing.T) {
	current := servingIdentity{BuildIdentity: "sha256:selected", StartOperationID: "startop-selected"}
	entry := row{SuiteVersion: "0.6.0", TaskID: "emu-01", Target: "api36-emulator", Route: "direct", ServingBuildIdentity: current.BuildIdentity, ServingStartOperationID: current.StartOperationID}
	record := entry.csvRecord(1)
	require.Len(t, record, len(header))
	require.Equal(t, current.BuildIdentity, record[len(record)-2])
	require.Equal(t, current.StartOperationID, record[len(record)-1])
	require.NoError(t, validateComparisonServingIdentity([]row{entry}, current))
	require.ErrorContains(t, validateComparisonServingIdentity([]row{{}}, current), "no retained serving identity")
	require.ErrorContains(t, validateComparisonServingIdentity([]row{{ServingBuildIdentity: "sha256-old", ServingStartOperationID: current.StartOperationID}}, current), "differs from the lifecycle-selected candidate")

	path := filepath.Join(t.TempDir(), "identity.csv")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	writer := csv.NewWriter(file)
	require.NoError(t, writer.Write(header))
	require.NoError(t, writer.Write(record))
	writer.Flush()
	require.NoError(t, writer.Error())
	require.NoError(t, file.Close())
	rows, err := readComparisonRows(path)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, current.BuildIdentity, rows[0].ServingBuildIdentity)
	require.Equal(t, current.StartOperationID, rows[0].ServingStartOperationID)

	var summary strings.Builder
	require.NoError(t, writeScorecardSummary(&summary, "0.6.0", "api36-emulator", 1, 1, []string{"direct"}, []row{entry}))
	require.Contains(t, summary.String(), "Serving identity: build `sha256:selected`; start operation `startop-selected`.")
}

func TestScorecardFlagsControllerCohortThatNeverActivatedInference(t *testing.T) {
	fixtureRow := row{
		TaskID: "emu-direct-route", Route: "decide_accurate_controller", Success: true,
		InferenceAttemptsKnown: true, SemanticOptionDecisionCountsKnown: true,
		RouteAttributionKnown: true, DirectTypedRouteAttempts: 1,
	}
	var summary strings.Builder
	require.NoError(t, writeScorecardSummary(&summary, "fixture-v1", "api36-emulator", 1, 1, []string{"decide_accurate_controller"}, []row{fixtureRow}))
	require.Contains(t, summary.String(), "zero inference attempts and zero semantic-option decisions")
	require.Contains(t, summary.String(), "do not measure controller behavior")

	fixtureRow.Route = "direct_agent_baseline"
	summary.Reset()
	require.NoError(t, writeScorecardSummary(&summary, "fixture-v1", "api36-emulator", 1, 1, []string{"direct_agent_baseline"}, []row{fixtureRow}))
	require.Contains(t, summary.String(), "do not measure the model-planner baseline")

	fixtureRow.Route = "decide_accurate_controller"
	fixtureRow.InferenceAttemptsKnown = false
	summary.Reset()
	require.NoError(t, writeScorecardSummary(&summary, "fixture-v1", "api36-emulator", 1, 1, []string{"decide_accurate_controller"}, []row{fixtureRow}))
	require.NotContains(t, summary.String(), "do not measure controller behavior")

	fixtureRow.InferenceAttemptsKnown = true
	fixtureRow.SemanticOptionDecisionCountsKnown = false
	summary.Reset()
	require.NoError(t, writeScorecardSummary(&summary, "fixture-v1", "api36-emulator", 1, 1, []string{"decide_accurate_controller"}, []row{fixtureRow}))
	require.NotContains(t, summary.String(), "do not measure controller behavior")
}

func TestSelectedTargetResolutionDoesNotRequireUnselectedHomeInventory(t *testing.T) {
	manifest := suite{
		Version: "0.7.0",
		Routes:  []string{"direct", "direct_agent_baseline", "decide_accurate_controller"},
		Tasks: []task{
			{ID: "api36-home", Target: "api36-emulator", Start: "settings", Goal: "return_home", Assertion: "foreground_package", ExpectedFrom: "target_home_package"},
			{ID: "moto-home", Target: "moto-g7", Start: "settings", Goal: "return_home", Assertion: "foreground_package", ExpectedFrom: "target_home_package"},
		},
	}
	require.NoError(t, validateSuite(manifest), "the complete manifest can be structurally validated without inventory for every target")
	selected, err := resolveSelectedTasks(manifest, "api36-emulator", "api36-home", targetMapFlag{"api36-emulator": "com.google.android.apps.nexuslauncher"}, "")
	require.NoError(t, err)
	require.Len(t, selected, 1)
	require.Equal(t, "com.google.android.apps.nexuslauncher", selected[0].Expected)
	require.Empty(t, selected[0].ExpectedFrom)
}

func TestTargetHomeExpectationResolvesFromFreshInventoryPackage(t *testing.T) {
	manifest := suite{Version: "0.5.0", Routes: []string{"direct", "direct_agent_baseline", "decide_accurate_controller"}, Tasks: []task{
		{ID: "phone-03", Target: "moto-g7", Start: "settings", Goal: "return_home", Assertion: "foreground_package", ExpectedFrom: "target_home_package"},
		{ID: "phone-07", Target: "moto-g7", Start: "settings", Goal: "return_home", Assertion: "foreground_package", ExpectedFrom: "target_home_package"},
		{ID: "phone-10", Target: "moto-g7", Start: "launcher", Goal: "return_home", Assertion: "foreground_package", ExpectedFrom: "target_home_package"},
	}}
	if err := resolveManifestExpectations(&manifest, "com.motorola.launcher3"); err != nil {
		t.Fatal(err)
	}
	if err := validateSuite(manifest); err != nil {
		t.Fatal(err)
	}
	for _, task := range manifest.Tasks {
		if task.Expected != "com.motorola.launcher3" || task.ExpectedFrom != "" {
			t.Fatalf("task %s did not retain the concrete inventory expectation: %+v", task.ID, task)
		}
	}
	missingInventory := suite{Tasks: []task{{ID: "phone-home", Goal: "return_home", Assertion: "foreground_package", ExpectedFrom: "target_home_package"}}}
	if err := resolveManifestExpectations(&missingInventory, ""); err == nil {
		t.Fatal("dynamic target Home expectations must fail closed without fresh inventory")
	}
}

func TestDynamicHomeExpectationRejectsInvalidPackage(t *testing.T) {
	manifest := suite{Tasks: []task{{ID: "phone-03", ExpectedFrom: "target_home_package"}}}
	if err := resolveManifestExpectations(&manifest, "com.motorola/launcher"); err == nil {
		t.Fatal("invalid launcher package should be rejected")
	}
}

func TestV05ManifestResolvesMotoHomeWithoutChangingFrozenVersions(t *testing.T) {
	data, err := os.ReadFile("testdata/DC7-SUITE-v0.5.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var manifest suite
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != "0.5.0" || len(manifest.Tasks) != 30 || len(manifest.Routes) != 3 {
		t.Fatalf("unexpected independent suite revision shape: version=%s tasks=%d routes=%v", manifest.Version, len(manifest.Tasks), manifest.Routes)
	}
	if err := resolveManifestExpectations(&manifest, "com.motorola.launcher3"); err != nil {
		t.Fatal(err)
	}
	if err := validateSuite(manifest); err != nil {
		t.Fatal(err)
	}
	for _, task := range manifest.Tasks {
		if task.Target == "moto-g7" && strings.EqualFold(task.Goal, "return_home") && task.Expected != "com.motorola.launcher3" {
			t.Fatalf("Moto task %s did not bind to supplied target Home package: %q", task.ID, task.Expected)
		}
	}
}

func TestV06ManifestAddsSafeApplicationStartNavigationCoverage(t *testing.T) {
	data, err := os.ReadFile("testdata/DC7-SUITE-v0.6.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var manifest suite
	if err := yaml.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Version != "0.6.0" || len(manifest.Tasks) != 30 || len(manifest.Routes) != 3 {
		t.Fatalf("unexpected suite shape: version=%s tasks=%d routes=%v", manifest.Version, len(manifest.Tasks), manifest.Routes)
	}
	if err := resolveManifestExpectations(&manifest, "com.motorola.launcher3"); err != nil {
		t.Fatal(err)
	}
	if err := validateSuite(manifest); err != nil {
		t.Fatalf("validate v0.6 manifest: %v", err)
	}
	counts := map[string]int{}
	var navigation *task
	for i := range manifest.Tasks {
		current := &manifest.Tasks[i]
		counts[current.Target]++
		if current.ID == "emu-10-settings-to-gmail" {
			navigation = current
		}
	}
	for _, target := range []string{"hisense-google-tv", "moto-g7", "api36-emulator"} {
		if counts[target] != 10 {
			t.Fatalf("target %s has %d tasks, want 10", target, counts[target])
		}
	}
	if navigation == nil || navigation.Start != "settings" || navigation.StartExpectedPackage != "com.android.settings" || navigation.Goal != "Navigate from Settings to Gmail with the home screen icon" || navigation.Assertion != "foreground_package" || navigation.Expected != "com.google.android.gm" {
		t.Fatalf("cross-app task lost its exact start or terminal contract: %#v", navigation)
	}
}

func TestV07ManifestAddsModelRequiredSemanticTaskWithoutGrowingFrozenCohort(t *testing.T) {
	legacyBytes, err := os.ReadFile("testdata/DC7-SUITE-v0.6.yaml")
	require.NoError(t, err)
	var legacy suite
	require.NoError(t, yaml.Unmarshal(legacyBytes, &legacy))

	data, err := os.ReadFile("testdata/DC7-SUITE-v0.7.yaml")
	require.NoError(t, err)
	var candidate suite
	require.NoError(t, yaml.Unmarshal(data, &candidate))
	require.Equal(t, "0.7.0", candidate.Version)
	require.Equal(t, "0.6.0", legacy.Version, "the prior candidate remains frozen")
	require.Len(t, candidate.Tasks, 30, "retain the 30-task primary cohort")
	require.NoError(t, resolveManifestExpectations(&candidate, "com.motorola.launcher3"))
	require.NoError(t, validateSuite(candidate))
	require.Contains(t, candidate.Principles, "controller accuracy claims require observed inference or semantic-option decision activation; route labels alone are insufficient")

	counts := map[string]int{}
	var semanticTask *task
	for i := range candidate.Tasks {
		current := &candidate.Tasks[i]
		counts[current.Target]++
		if current.ID == "emu-03" {
			semanticTask = current
		}
	}
	for _, target := range []string{"hisense-google-tv", "moto-g7", "api36-emulator"} {
		require.Equal(t, 10, counts[target], "target %s retains ten primary tasks", target)
	}
	require.NotNil(t, semanticTask)
	require.Equal(t, "launcher", semanticTask.Start)
	require.Equal(t, "com.google.android.apps.nexuslauncher", semanticTask.StartExpectedPackage)
	require.Equal(t, "Find Gmail", semanticTask.Goal)
	require.Equal(t, "foreground_package", semanticTask.Assertion)
	require.Equal(t, "com.google.android.gm", semanticTask.Expected)

	mode, ok := routeMode("decide_accurate_controller")
	require.True(t, ok)
	require.Equal(t, control.AgentPlanningDecision, mode)
}

func TestV06CohortBindsEachTargetToItsOwnDeviceAndResetPackages(t *testing.T) {
	data, err := os.ReadFile("testdata/DC7-SUITE-v0.6.yaml")
	require.NoError(t, err)
	var manifest suite
	require.NoError(t, yaml.Unmarshal(data, &manifest))
	devices := targetMapFlag{
		"hisense-google-tv": "tv-device-fixture",
		"moto-g7":           "moto-device-fixture",
		"api36-emulator":    "emulator-device-fixture",
	}
	homes := targetMapFlag{
		"hisense-google-tv": "com.google.android.apps.tv.launcherx",
		"moto-g7":           "com.motorola.launcher3",
		"api36-emulator":    "com.google.android.apps.nexuslauncher",
	}
	settings := targetMapFlag{
		"hisense-google-tv": "com.android.tv.settings",
		"moto-g7":           "com.android.settings",
		"api36-emulator":    "com.android.settings",
	}
	youtube := targetMapFlag{"hisense-google-tv": "com.google.android.youtube.tv"}
	require.NoError(t, resolveManifestExpectationsByTarget(&manifest, homes, ""))
	require.NoError(t, validateSuite(manifest))
	selected := filterTasks(manifest.Tasks, "", "")
	bindings, err := buildTargetBindings(manifest, selected, devices, homes, settings, youtube, "", "", "", "")
	require.NoError(t, err)
	require.Len(t, bindings, 3)
	require.Equal(t, targetBinding{DeviceID: "moto-device-fixture", HomePackage: "com.motorola.launcher3", SettingsPackage: "com.android.settings"}, bindings["moto-g7"])
	require.Equal(t, targetBinding{DeviceID: "emulator-device-fixture", HomePackage: "com.google.android.apps.nexuslauncher", SettingsPackage: "com.android.settings"}, bindings["api36-emulator"])
	require.Equal(t, "com.android.tv.settings", bindings["hisense-google-tv"].SettingsPackage)
	require.Equal(t, "com.google.android.youtube.tv", bindings["hisense-google-tv"].YouTubePackage)

	base := runner{baseURL: "http://fixture", actor: "dc7-suite"}
	for target, binding := range bindings {
		configured := runnerForTarget(base, binding)
		require.Equal(t, binding.DeviceID, configured.deviceID, "target %s", target)
		require.Equal(t, binding.HomePackage, configured.homePackage, "target %s", target)
		require.Equal(t, binding.SettingsPackage, configured.settingsPackage, "target %s", target)
		require.Equal(t, binding.YouTubePackage, configured.youtubePackage, "target %s", target)
	}
}

func TestSuiteRefusesOneDeviceForMultipleTargets(t *testing.T) {
	manifest := suite{Targets: []suiteTarget{{ID: "tv"}, {ID: "phone"}}, Tasks: []task{{ID: "tv-01", Target: "tv"}, {ID: "phone-01", Target: "phone"}}}
	_, err := buildTargetBindings(manifest, manifest.Tasks, nil, nil, nil, nil, "one-device", "com.example.launcher", "", "")
	require.ErrorContains(t, err, "one --device cannot represent multiple suite targets")
}

func TestTargetBindingsRejectReusedDeviceIDAcrossTargets(t *testing.T) {
	manifest := suite{
		Targets: []suiteTarget{{ID: "tv"}, {ID: "phone"}},
		Tasks:   []task{{ID: "tv-01", Target: "tv"}, {ID: "phone-01", Target: "phone"}},
	}
	devices := targetMapFlag{"tv": "same-device", "phone": "same-device"}
	homes := targetMapFlag{"tv": "com.example.tvhome", "phone": "com.example.phonehome"}
	_, err := buildTargetBindings(manifest, manifest.Tasks, devices, homes, nil, nil, "", "", "", "")
	require.ErrorContains(t, err, `targets "`)
	require.ErrorContains(t, err, `and "`)
	require.ErrorContains(t, err, `cannot share Device Control device ID "same-device"`)
}

func TestTargetBindingsRejectUnknownTargetMapKeys(t *testing.T) {
	manifest := suite{
		Targets: []suiteTarget{{ID: "api36-emulator"}},
		Tasks:   []task{{ID: "emu-01", Target: "api36-emulator"}},
	}
	_, err := buildTargetBindings(
		manifest, manifest.Tasks,
		targetMapFlag{"api36-emulator": "emulator-5554", "api36-emualtor": "emulator-5556"},
		targetMapFlag{"api36-emulator": "com.example.launcher"}, nil, nil,
		"", "", "", "",
	)
	require.ErrorContains(t, err, `--target-device references unknown suite target "api36-emualtor"`)
}

func TestTargetMapFlagParsesExactTargetAndRejectsAmbiguousBindings(t *testing.T) {
	var binding targetMapFlag
	require.NoError(t, binding.Set("api36-emulator=emulator-5554"))
	require.Equal(t, "emulator-5554", binding["api36-emulator"])
	require.ErrorContains(t, binding.Set("api36-emulator=emulator-5556"), "duplicate target binding")
	require.ErrorContains(t, binding.Set("moto-g7"), "TARGET=VALUE")
}

func TestCollectInferenceRetainsSemanticOptionIDsAndSelection(t *testing.T) {
	row := row{InferenceAttempts: 1, DirectRouteSteps: 2, RouteAttributionKnown: true, DirectTypedRouteAttempts: 1, DirectHomeNavigationAttempts: 2, DirectSemanticLabelMatches: 3, NavigationMemoryReplayAttempts: 4}
	row.collectInference([]flows.AgentInferenceEvidence{{
		Role: flows.SemanticOptionRole, Outcome: "selected", Provider: "local", Model: "accurate-test", ProviderCallsMade: 1,
		GatewayCallAttempted: true, ResidencyLeaseMS: 3, GatewayDecideMS: 5,
		ResidencyLeaseEvent: "acquired", ResidencyModel: "accurate-test", ResidencyDigest: "sha256:test", ResidencyDeclaredVRAMBytes: 4096, ResidencyDecisionClass: "cold_model_admission",
		ResidencyMemoryObserved: true, ResidencyEnsureMS: 6, ResidencyObservedVRAMBytes: 3072,
		DeadlineClass: "warm_model", DeadlineMS: 900,
		OptionIDs: []string{"control_000", "press_back", "no_suitable_control"}, CandidateOptionID: "control_000", SelectedOptionID: "control_000",
	}})
	row.FallbackDeadlineMS, row.FallbackOutcome = 2500, "deadline_exceeded"
	if row.ModelCalls != "1" || row.ModelRoute != "decide.accurate:local/accurate-test" || row.DecisionOutcome != "selected" {
		t.Fatalf("inference call provenance lost: %#v", row)
	}
	if row.SemanticOptionIDs != "control_000,press_back,no_suitable_control" || row.CandidateOptionIDs != "control_000" || row.SelectedOptionIDs != "control_000" {
		t.Fatalf("semantic option evidence lost: %#v", row)
	}
	record := row.csvRecord(1)
	if len(record) != len(header) {
		t.Fatalf("CSV record fields=%d header fields=%d", len(record), len(header))
	}
	for name, want := range map[string]string{
		"semantic_option_ids": row.SemanticOptionIDs, "candidate_option_ids": row.CandidateOptionIDs, "selected_option_ids": row.SelectedOptionIDs,
		"direct_route_steps":                "2",
		"direct_typed_route_attempts":       "1",
		"direct_home_navigation_attempts":   "2",
		"direct_semantic_label_matches":     "3",
		"navigation_memory_replay_attempts": "4",
		"semantic_observation_calls":        "0",
		"semantic_event_channel_calls":      "0",
		"semantic_dump_fallback_calls":      "0",
		"semantic_decision_deadlines":       "warm_model:900ms", "fallback_deadline_ms": "2500", "fallback_outcome": "deadline_exceeded",
		"semantic_residency_lease_ms": "3", "semantic_gateway_decide_ms": "5", "semantic_gateway_call_attempts": "1",
		"semantic_residency_lease_events": "acquired", "semantic_residency_models": "accurate-test", "semantic_residency_digests": "sha256:test",
		"semantic_residency_declared_vram_bytes": "4096", "semantic_residency_decision_classes": "cold_model_admission",
		"semantic_residency_memory_observed": "true", "semantic_residency_resident_before_acquire": "false", "semantic_residency_ensure_ms": "6", "semantic_residency_observed_vram_bytes": "3072",
		"start_state_match_fingerprint":    row.StartStateMatchFingerprint,
		"start_assertion_kind":             row.StartAssertionKind,
		"start_assertion_expected":         row.StartAssertionExpected,
		"start_assertion_observed":         row.StartAssertionObserved,
		"start_selected_control_expected":  row.StartSelectedControlExpected,
		"start_selected_control_observed":  row.StartSelectedControlObserved,
		"start_target_unselected_expected": row.StartTargetUnselectedExpected,
		"start_target_unselected_observed": row.StartTargetUnselectedObserved,
	} {
		index := -1
		for i, column := range header {
			if column == name {
				index = i
				break
			}
		}
		if index < 0 || record[index] != want {
			t.Fatalf("CSV %s=%q, want %q", name, func() string {
				if index < 0 {
					return "<missing column>"
				}
				return record[index]
			}(), want)
		}
	}
}

func TestCoverageCSVAndSummaryKeepPlannerRouteAttribution(t *testing.T) {
	path := filepath.Join(t.TempDir(), "attribution.csv")
	file, err := os.Create(path)
	require.NoError(t, err)
	w := csv.NewWriter(file)
	require.NoError(t, w.Write(header))
	evidence := row{
		TaskID: "emu-01", Target: "api36-emulator", Route: "decide_accurate_controller", Success: true,
		RouteAttributionKnown: true, DirectTypedRouteAttempts: 1, DirectHomeNavigationAttempts: 2,
		DirectSemanticLabelMatches: 3, NavigationMemoryReplayAttempts: 4,
		SemanticOptionDecisionCountsKnown: true, SemanticOptionDecisionCalls: 5,
		SemanticOptionGatewayAttempts: 2, SemanticOptionSelections: 1, SemanticOptionNonSelections: 4,
		InferenceAttemptsKnown: true, InferenceAttempts: 2,
	}
	require.NoError(t, w.Write(evidence.csvRecord(1)))
	w.Flush()
	require.NoError(t, w.Error())
	require.NoError(t, file.Close())

	rows, err := readCoverageEvidenceCSV(path)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.True(t, rows[0].RouteAttributionKnown)
	require.Equal(t, []int{1, 2, 3, 4}, []int{rows[0].DirectTypedRouteAttempts, rows[0].DirectHomeNavigationAttempts, rows[0].DirectSemanticLabelMatches, rows[0].NavigationMemoryReplayAttempts})

	var summary strings.Builder
	require.NoError(t, writeScorecardSummary(&summary, "0.6.0", "api36-emulator", 1, 1, []string{"decide_accurate_controller"}, rows))
	require.Contains(t, summary.String(), "Attribution typed / home / label / memory")
	require.Contains(t, summary.String(), "1 / 2 / 3 / 4")
	require.Contains(t, summary.String(), "5 / 2 / 1 / 4", "actual controller method invocations remain separate from Gateway attempts and accepted choices")
}

func TestCaptureReportsJSONCarriesTypedMetricsWithoutEvidenceIdentity(t *testing.T) {
	verified, frameCount, duration, fps, preRoll, rms, peak := int64(8123), 60, int64(2000), 30.0, int64(24), -20.0, 4096
	avOffset := 227.5
	timeline := &evidence.VideoTimeline{FrameCount: 60, MeasuredIntervals: 59, MedianIntervalMS: 33.333, MaximumIntervalMS: 100, EncodedGapIntervals: 1, Accounting: "measured", AudioVideoOffsetMS: &avOffset, AudioVideoOffsetAccounting: "measured"}
	report := evidence.CaptureReport{
		TargetClass: "simulator", Source: "android-adb", Transport: "usb", Width: 1920, Height: 1080, RequestToVerifiedMS: &verified,
		VerificationStage: "evidence_persisted", FrameCount: &frameCount, DurationMS: &duration, EffectiveFPS: &fps,
		AudioPreRollMS: &preRoll, AudioMetricsStatus: "measured", AudioRMSDBFS: &rms, AudioPeakSample: &peak,
		DropAccounting: "unknown", DropReason: "primary source counters unavailable", EncodedTimeline: timeline,
	}
	encoded := captureReportsJSON([]evidence.Reference{{ID: "private-reference-id", SHA256: "private-content-hash", Kind: "video", Capture: &report}})
	for _, expected := range []string{`"width":1920`, `"height":1080`, `"request_to_verified_ms":8123`, `"frame_count":60`, `"effective_fps":30`, `"audio_pre_roll_ms":24`, `"drop_accounting":"unknown"`, `"drop_reason":"primary source counters unavailable"`, `"encoded_gap_intervals":1`, `"audio_video_offset_ms":227.5`, `"audio_video_offset_accounting":"measured"`, `"accounting":"measured"`} {
		if !strings.Contains(encoded, expected) {
			t.Fatalf("capture provenance missing %q in %s", expected, encoded)
		}
	}
	for _, forbidden := range []string{"private-reference-id", "private-content-hash"} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("capture metrics leaked evidence identity %q: %s", forbidden, encoded)
		}
	}
	if empty := captureReportsJSON(nil); empty != "[]" {
		t.Fatalf("absent capture reports must be explicit empty list, got %q", empty)
	}
	var persisted []captureReportRecord
	if err := json.Unmarshal([]byte(encoded), &persisted); err != nil || len(persisted) != 1 || persisted[0].Width != 1920 || persisted[0].Height != 1080 || persisted[0].EncodedTimeline == nil || persisted[0].EncodedTimeline.EncodedGapIntervals != 1 || persisted[0].EncodedTimeline.AudioVideoOffsetMS == nil || *persisted[0].EncodedTimeline.AudioVideoOffsetMS != avOffset {
		t.Fatalf("serialized recording report did not survive stored report round trip: rows=%#v err=%v", persisted, err)
	}
	if persisted[0].DropAccounting != "unknown" || persisted[0].SourceFrames != nil || persisted[0].DroppedFrames != nil {
		t.Fatalf("encoded PTS was incorrectly promoted to source-drop counts: %#v", persisted[0])
	}
}

func TestCaptureImpactTableShowsOnlyPrimaryCounterAsSourceDropAccounting(t *testing.T) {
	sourceFrames, droppedFrames := 60, 3
	avOffset := 227.5
	report := &captureReportRecord{
		TargetClass: "fixture", Source: "fixture-recorder", Width: 1920, Height: 1080, DropAccounting: "measured",
		DropCounterSource: "fixture-primary-encoder", DropCounterScope: "primary_video_encoder",
		SourceFrames: &sourceFrames, DroppedFrames: &droppedFrames,
		EncodedTimeline: &evidence.VideoTimeline{FrameCount: 57, MeasuredIntervals: 56, MedianIntervalMS: 33.333, MaximumIntervalMS: 100, EncodedGapIntervals: 2, Accounting: "measured", AudioVideoOffsetMS: &avOffset, AudioVideoOffsetAccounting: "measured"},
	}
	impact := captureImpactsJSON([]captureImpactRecord{{Phase: "after_action", Target: "fixture", TaskID: "record", Route: "direct", CaptureDisposition: "persisted", ArtifactPersisted: true, Report: report}})
	var output strings.Builder
	manifest := suite{Version: "fixture-v1", Routes: []string{"direct"}, Targets: []suiteTarget{{ID: "fixture", Class: "simulator"}}, Tasks: []task{{ID: "record", Target: "fixture", Assertion: "foreground_package", Expected: "com.example.app"}}}
	rows := []row{{SuiteVersion: manifest.Version, TaskID: "record", Target: "fixture", Route: "direct", CaptureImpact: impact}}
	if err := writeCoverageMatrix(&output, manifest, rows, "fixture.csv", "missing"); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"Encoded gap intervals", "A/V offset ms", "A/V offset accounting", "Source frames", "Dropped frames", "fixture-primary-encoder", "primary_video_encoder", "| 2 | measured | 227.500 | measured | 60 | 3 | fixture-primary-encoder | primary_video_encoder | measured |", "| 1920x1080 |"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("impact report omitted distinct counter provenance %q:\n%s", expected, output.String())
		}
	}
}

func TestCaptureReportJSONPreservesPrimaryDropCounterProvenance(t *testing.T) {
	sourceFrames, droppedFrames := 60, 3
	report := evidence.CaptureReport{
		TargetClass: "simulator", Source: "fixture-recorder", DropAccounting: "measured",
		DropCounterSource: "fixture-primary-encoder", DropCounterScope: "primary_video_encoder",
		SourceFrames: &sourceFrames, DroppedFrames: &droppedFrames,
		EncodedTimeline: &evidence.VideoTimeline{FrameCount: 57, MeasuredIntervals: 56, EncodedGapIntervals: 2, Accounting: "measured"},
	}
	encoded := captureReportsJSON([]evidence.Reference{{ID: "private-ref", SHA256: "private-hash", Capture: &report}})
	var reports []captureReportRecord
	if err := json.Unmarshal([]byte(encoded), &reports); err != nil || len(reports) != 1 {
		t.Fatalf("could not round-trip typed drop provenance: reports=%#v err=%v", reports, err)
	}
	got := reports[0]
	if got.DropAccounting != "measured" || got.DropCounterSource != "fixture-primary-encoder" || got.DropCounterScope != "primary_video_encoder" || got.SourceFrames == nil || *got.SourceFrames != sourceFrames || got.DroppedFrames == nil || *got.DroppedFrames != droppedFrames || got.EncodedTimeline == nil || got.EncodedTimeline.EncodedGapIntervals != 2 {
		t.Fatalf("serialized report lost or conflated source and encoded metrics: %#v", got)
	}
	if strings.Contains(encoded, "private-ref") || strings.Contains(encoded, "private-hash") {
		t.Fatalf("capture report serialization leaked artifact identity: %s", encoded)
	}
}

func TestSuiteCaptureImpactCorrelatesLauncherActionAndPreservesUnknowns(t *testing.T) {
	verified := int64(93)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/api/v1/devices/fixture-device/capture" {
			t.Fatalf("unexpected endpoint %s", req.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["kind"] != "screenshot" {
			t.Fatalf("launcher impact must use production screenshot capture owner: %#v", body)
		}
		_ = json.NewEncoder(w).Encode(control.RunResult{Evidence: []evidence.Reference{{
			ID: "private-reference", SHA256: "private-hash", Capture: &evidence.CaptureReport{
				TargetClass: "fixture", Source: "fixture-capture", RequestToVerifiedMS: &verified,
				VerificationStage: "evidence_persisted", DropAccounting: "unknown", DropReason: "fixture does not expose primary counters",
				EncodedTimeline: &evidence.VideoTimeline{FrameCount: 3, MeasuredIntervals: 2, MedianIntervalMS: 40, MaximumIntervalMS: 120, EncodedGapIntervals: 1, Accounting: "measured"},
			},
		}}})
	}))
	defer server.Close()

	r := runner{client: server.Client(), baseURL: server.URL, deviceID: "fixture-device", actor: "test"}
	task := task{ID: "emu-launch", Target: "api36-emulator", Goal: "launch package:com.example.app"}
	completed := time.Now().Add(-20 * time.Millisecond)
	impact, refs := r.captureImpactEvidence(context.Background(), task, "direct_agent_baseline", "after_action", "agent-123", true, "passed", completed)
	if len(impact) != 1 || !impact[0].ActionVerified || !impact[0].ArtifactPersisted || impact[0].CaptureDisposition != "persisted" {
		t.Fatalf("capture impact did not retain action and persisted-artifact result: %#v", impact)
	}
	if impact[0].ActionToCaptureRequestMS == nil || impact[0].CaptureRequestToPersistMS == nil || *impact[0].CaptureRequestToPersistMS != verified {
		t.Fatalf("capture/action timing missing: %#v", impact[0])
	}
	if len(refs) != 1 || impact[0].Report == nil || impact[0].Report.DropAccounting != "unknown" || impact[0].Report.DropReason == "" {
		t.Fatalf("capture metrics or unknown drop status lost: refs=%#v impact=%#v", refs, impact[0])
	}
	encoded := captureImpactsJSON(impact)
	for _, forbidden := range []string{"private-reference", "private-hash"} {
		if strings.Contains(encoded, forbidden) {
			t.Fatalf("impact report leaked evidence identity %q: %s", forbidden, encoded)
		}
	}
	for _, expected := range []string{`"agent_run_id":"agent-123"`, `"action_verified":true`, `"artifact_persisted":true`, `"drop_accounting":"unknown"`, `"encoded_gap_intervals":1`} {
		if !strings.Contains(encoded, expected) {
			t.Fatalf("impact report omitted %q: %s", expected, encoded)
		}
	}
}

func TestLauncherChangeCaptureClassificationCoversSupportedGoalShapes(t *testing.T) {
	cases := []struct {
		name string
		task task
		want bool
	}{
		{name: "launcher start profile", task: task{Start: "launcher"}, want: true},
		{name: "return home goal", task: task{Goal: "return_home"}, want: true},
		{name: "launch package goal", task: task{Goal: "launch package:com.example.app"}, want: true},
		{name: "open apps goal", task: task{Goal: "open_apps"}, want: true},
		{name: "input picker goal", task: task{Goal: "open_input_picker"}, want: true},
		{name: "non-launch settings goal", task: task{Start: "settings", Goal: "open_network_settings"}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := launcherChangeTask(tc.task); got != tc.want {
				t.Fatalf("launcherChangeTask(%+v)=%t, want %t", tc.task, got, tc.want)
			}
		})
	}
}

func TestSuiteRequestedRecordingUsesExistingSixtySecondAudioContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["kind"] != "recording" || body["seconds"] != float64(60) || body["require_audio"] != true {
			t.Fatalf("requested recording did not use bounded require-audio capture contract: %#v", body)
		}
		_ = json.NewEncoder(w).Encode(control.RunResult{Evidence: []evidence.Reference{{Capture: &evidence.CaptureReport{
			TargetClass: "fixture", Source: "fixture-recorder", VerificationStage: "evidence_persisted", DropAccounting: "unknown", DropReason: "source counters unavailable",
			EncodedTimeline: &evidence.VideoTimeline{FrameCount: 3, MeasuredIntervals: 2, MedianIntervalMS: 40, MaximumIntervalMS: 40, Accounting: "measured"},
		}}}})
	}))
	defer server.Close()
	r := runner{client: server.Client(), baseURL: server.URL, deviceID: "fixture-device", actor: "test", recordingSeconds: 60, recordingRequireAudio: true}
	impacts, refs := r.captureRequestedRecording(context.Background(), task{ID: "emu-home", Target: "api36-emulator"}, "direct", "agent-123", true, "passed", time.Now().Add(-30*time.Millisecond))
	if len(impacts) != 1 || impacts[0].Phase != "requested_recording_after_action" || !impacts[0].ArtifactPersisted || len(refs) != 1 {
		t.Fatalf("requested recording impact missing: impacts=%#v refs=%#v", impacts, refs)
	}
	serialized := captureImpactsJSON(impacts)
	if !strings.Contains(serialized, `"drop_accounting":"unknown"`) || !strings.Contains(serialized, `"median_interval_ms":40`) {
		t.Fatalf("recording impact lost encoded timeline or unknown source-drop status: %s", serialized)
	}
}

func TestSuiteRunTaskIntegratesProductionCaptureAroundLauncherChange(t *testing.T) {
	verified := int64(41)
	captureCalls := 0
	agentCalls := 0
	snapshot := strategy.SemanticSnapshot{Source: "fixture", Elements: []strategy.SemanticElement{{Text: "Settings", Class: "Button", Bounds: [4]int{0, 0, 100, 40}, Clickable: true, Enabled: true}}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/api/v1/devices":
			_ = json.NewEncoder(w).Encode(map[string]any{"devices": []map[string]string{{"id": "fixture-device"}}})
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/flows/run":
			_ = json.NewEncoder(w).Encode(control.RunResult{RunID: "reset-run", Disposition: "passed"})
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/devices/fixture-device/semantics":
			_ = json.NewEncoder(w).Encode(snapshot)
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/agents/start":
			agentCalls++
			_ = json.NewEncoder(w).Encode(agentResponse{Agent: control.AgentRun{ID: "agent-run", GoalVerified: true, Result: control.RunResult{RunID: "agent-result", Disposition: "passed"}}})
		case req.Method == http.MethodPost && req.URL.Path == "/api/v1/devices/fixture-device/capture":
			captureCalls++
			_ = json.NewEncoder(w).Encode(control.RunResult{Evidence: []evidence.Reference{{ID: "private-capture-id", SHA256: "private-capture-hash", Capture: &evidence.CaptureReport{
				TargetClass: "fixture", Source: "fixture-capture", RequestToVerifiedMS: &verified, VerificationStage: "evidence_persisted",
				DropAccounting: "unknown", DropReason: "fixture does not expose source drop counters",
				EncodedTimeline: &evidence.VideoTimeline{FrameCount: 3, MeasuredIntervals: 2, MedianIntervalMS: 40, MaximumIntervalMS: 120, EncodedGapIntervals: 1, Accounting: "measured"},
			}}}})
		default:
			http.NotFound(w, req)
		}
	}))
	defer server.Close()
	r := runner{client: server.Client(), baseURL: server.URL, deviceID: "fixture-device", actor: "test", homePackage: "com.example.launcher", captureImpact: true}
	result := r.runTask(context.Background(), "fixture-v1", task{ID: "emu-launch", Target: "api36-emulator", Start: "launcher", StartExpectedPackage: "com.example.launcher", Goal: "launch package:com.example.app", Assertion: "foreground_package", Expected: "com.example.app"}, "direct_agent_baseline", "")
	if !result.Success || result.RunID != "agent-run" || agentCalls != 1 || captureCalls != 2 {
		t.Fatalf("suite did not execute action with before/after production captures: row=%#v agentCalls=%d captureCalls=%d", result, agentCalls, captureCalls)
	}
	if !strings.Contains(result.CaptureReports, `"drop_accounting":"unknown"`) || !strings.Contains(result.CaptureReports, `"encoded_gap_intervals":1`) || strings.Contains(result.CaptureReports, "private-capture") {
		t.Fatalf("suite report lost unknown provenance or exposed artifact identity: %s", result.CaptureReports)
	}
	if !strings.Contains(result.CaptureImpact, `"phase":"before_action"`) || !strings.Contains(result.CaptureImpact, `"phase":"after_action"`) || !strings.Contains(result.CaptureImpact, `"agent_run_id":"agent-run"`) || strings.Count(result.CaptureImpact, `"encoded_gap_intervals":1`) != 2 {
		t.Fatalf("suite row did not correlate both captures with verified run: %s", result.CaptureImpact)
	}
	impacts := parseCaptureImpactRecords(result.CaptureImpact)
	if len(impacts) != 2 || !impacts[0].ActionVerified || impacts[0].CaptureToActionStartMS == nil || !impacts[1].ActionVerified || impacts[1].ActionToCaptureRequestMS == nil {
		t.Fatalf("suite capture records lack action verification/offsets: %#v", impacts)
	}
	if csvRecord := result.csvRecord(1); len(csvRecord) != len(header) {
		t.Fatalf("capture impact column is not emitted in the task row: fields=%d header=%d", len(csvRecord), len(header))
	}
}

func TestSuiteCaptureFailureCanRetainPersistedArtifactMetrics(t *testing.T) {
	verified := int64(71)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": control.RunResult{Disposition: "failed", Evidence: []evidence.Reference{{ID: "private-reference", Capture: &evidence.CaptureReport{TargetClass: "fixture", Source: "fixture", RequestToVerifiedMS: &verified, VerificationStage: "evidence_persisted", DropAccounting: "unknown", DropReason: "counter unavailable"}}}},
			"error":  map[string]string{"message": "capture close failed after evidence persistence"},
		})
	}))
	defer server.Close()
	r := runner{client: server.Client(), baseURL: server.URL, deviceID: "fixture-device", actor: "test"}
	impacts, _ := r.captureImpactEvidence(context.Background(), task{ID: "emu-home", Target: "api36-emulator"}, "direct", "after_action", "agent-1", true, "passed", time.Now().Add(-10*time.Millisecond))
	if len(impacts) != 1 || impacts[0].CaptureDisposition != "failed_with_persisted_artifact" || !impacts[0].ArtifactPersisted || impacts[0].CaptureRequestToPersistMS == nil {
		t.Fatalf("capture failure erased partial persisted artifact state: %#v", impacts)
	}
}

func TestCoverageMatrixAddsPerTargetCaptureImpactTable(t *testing.T) {
	report := &captureReportRecord{TargetClass: "fixture", Source: "synthetic", DropAccounting: "unknown", DropReason: "producer has no source drop counter", EncodedTimeline: &evidence.VideoTimeline{FrameCount: 3, MeasuredIntervals: 2, MedianIntervalMS: 40, MaximumIntervalMS: 120, EncodedGapIntervals: 1, Accounting: "measured"}}
	impact := captureImpactsJSON([]captureImpactRecord{{Phase: "after_action", Target: "api36-emulator", TaskID: "emu-launch", Route: "direct", ActionVerified: true, CaptureDisposition: "persisted", ArtifactPersisted: true, Report: report}})
	var output strings.Builder
	manifest := suite{Version: "fixture-v1", Routes: []string{"direct"}, Targets: []suiteTarget{{ID: "api36-emulator", Class: "simulator"}}, Tasks: []task{{ID: "emu-launch", Target: "api36-emulator", Assertion: "foreground_package", Expected: "com.example.app"}}}
	rows := []row{{SuiteVersion: manifest.Version, TaskID: "emu-launch", Target: "api36-emulator", Route: "direct", CaptureImpact: impact, Success: true,
		DirectRouteStepsKnown: true, InferenceAttemptsKnown: true, SemanticOptionDecisionCountsKnown: true, RouteAttributionKnown: true,
		DirectTypedRouteAttempts: 2, DirectHomeNavigationAttempts: 3, DirectSemanticLabelMatches: 4, NavigationMemoryReplayAttempts: 5,
		SemanticOptionDecisionCalls: 2, SemanticOptionGatewayAttempts: 1, SemanticOptionSelections: 1, SemanticOptionNonSelections: 1}}
	if err := writeCoverageMatrix(&output, manifest, rows, "fixture.csv", "missing"); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"## Coverage summary by device and route", "Attribution typed / home / label / memory", "| 2 / 3 / 4 / 5 |", "Semantic-option decisions / Gateway attempts / selected / not selected", "| 2 / 1 / 1 / 1 |", "## Capture/action impact", "api36-emulator", "after_action", "unknown", "Capture requests use Device Control's existing capture owner", "Encoded gap intervals", "Timeline accounting", "A/V offset accounting", "Source drop accounting", "| 1 | measured | unknown |"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("coverage report omitted capture impact value %q:\n%s", expected, output.String())
		}
	}
}

func TestScorecardSummaryIncludesCaptureImpactRows(t *testing.T) {
	requestOffset, persistDuration := int64(12), int64(60123)
	impact := captureImpactsJSON([]captureImpactRecord{{Phase: "requested_recording_after_action", Target: "api36-emulator", TaskID: "emu-launch", Route: "direct", ActionVerified: true, CaptureDisposition: "persisted", ArtifactPersisted: true, ActionToCaptureRequestMS: &requestOffset, CaptureRequestToPersistMS: &persistDuration, Report: &captureReportRecord{TargetClass: "fixture", Source: "synthetic", DropAccounting: "unknown"}}})
	var output strings.Builder
	rows := []row{{SuiteVersion: "fixture-v1", TaskID: "emu-launch", Target: "api36-emulator", Route: "direct", Success: true, CaptureImpact: impact}}
	if err := writeScorecardSummary(&output, "fixture-v1", "api36-emulator", 1, 1, []string{"direct"}, rows); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"## Capture/action impact", "requested_recording_after_action", "12", "60123", "unknown"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("scorecard summary omitted capture impact value %q:\n%s", expected, output.String())
		}
	}
}

func TestCSVRecordsPrivateSemanticCalibrationStatusAndExplicitZero(t *testing.T) {
	result := row{SemanticCalibrationCaptureStatus: "no_provider_call", SemanticCalibrationRecordsWrittenKnown: true}
	record := result.csvRecord(1)
	if len(record) != len(header) {
		t.Fatalf("CSV record fields=%d header fields=%d", len(record), len(header))
	}
	want := map[string]string{
		"semantic_calibration_capture_status":  "no_provider_call",
		"semantic_calibration_records_written": "0",
	}
	for name, expected := range want {
		index := -1
		for i, column := range header {
			if column == name {
				index = i
				break
			}
		}
		if index < 0 || record[index] != expected {
			t.Fatalf("CSV %s=%q, want %q", name, func() string {
				if index < 0 {
					return "<missing column>"
				}
				return record[index]
			}(), expected)
		}
	}
	legacyResult := row{}
	legacy := legacyResult.csvRecord(1)
	for _, name := range []string{"semantic_calibration_capture_status", "semantic_calibration_records_written"} {
		for i, column := range header {
			if column == name && legacy[i] != "" {
				t.Fatalf("legacy row should keep %s unknown, got %q", name, legacy[i])
			}
		}
	}
	for _, name := range []string{"semantic_option_decisions", "semantic_option_gateway_attempts", "semantic_option_selected", "semantic_option_not_selected"} {
		for i, column := range header {
			if column == name && legacy[i] != "" {
				t.Fatalf("legacy row should keep %s unknown, got %q", name, legacy[i])
			}
		}
	}
}

func TestCollectInferenceSeparatesLeaseAndGatewayTiming(t *testing.T) {
	confidence := 0.8125
	row := row{InferenceAttempts: 2}
	row.collectInference([]flows.AgentInferenceEvidence{
		{Role: flows.SemanticOptionRole, Outcome: "selected", Provider: "ollaya", Model: "winnow:e4b", GatewayCallAttempted: true, LatencyMS: 29, ResidencyLeaseMS: 7, GatewayDecideMS: 22, CandidateConfidence: &confidence, AcceptanceThreshold: 0.75},
		{Role: flows.SemanticOptionRole, Outcome: "residency_refused", LatencyMS: 11, ResidencyLeaseMS: 11},
	})
	if row.SemanticDecisionMS != 0 {
		t.Fatal("collectInference must not rewrite the existing end-to-end stage metric")
	}
	if !row.SemanticResidencyLeaseKnown || row.SemanticResidencyLeaseMS != 18 {
		t.Fatalf("lease accounting lost: known=%t ms=%d", row.SemanticResidencyLeaseKnown, row.SemanticResidencyLeaseMS)
	}
	if !row.SemanticGatewayDecideKnown || row.SemanticGatewayDecideMS != 22 {
		t.Fatalf("Gateway timing should include only the attempted call: known=%t ms=%d", row.SemanticGatewayDecideKnown, row.SemanticGatewayDecideMS)
	}
	if !row.SemanticGatewayCallAttemptsKnown || row.SemanticGatewayCallAttempts != 1 {
		t.Fatalf("Gateway attempt count=%d known=%t, want 1 known", row.SemanticGatewayCallAttempts, row.SemanticGatewayCallAttemptsKnown)
	}
	if !row.SemanticOptionDecisionCountsKnown || row.SemanticOptionDecisionCalls != 2 || row.SemanticOptionGatewayAttempts != 1 || row.SemanticOptionSelections != 1 || row.SemanticOptionNonSelections != 1 {
		t.Fatalf("semantic-option coverage counts=%d/%d/%d/%d known=%t, want 2/1/1/1 known", row.SemanticOptionDecisionCalls, row.SemanticOptionGatewayAttempts, row.SemanticOptionSelections, row.SemanticOptionNonSelections, row.SemanticOptionDecisionCountsKnown)
	}
	if row.SemanticCandidateConfidences != "0.8125;" || row.SemanticAcceptanceThresholds != "0.75;" {
		t.Fatalf("confidence/threshold provenance lost: %q / %q", row.SemanticCandidateConfidences, row.SemanticAcceptanceThresholds)
	}
	record := row.csvRecord(1)
	if len(record) != len(header) {
		t.Fatalf("CSV record fields=%d header fields=%d", len(record), len(header))
	}
	for name, want := range map[string]string{
		"semantic_residency_lease_ms": "18", "semantic_gateway_decide_ms": "22", "semantic_gateway_call_attempts": "1",
		"semantic_option_decisions": "2", "semantic_option_gateway_attempts": "1", "semantic_option_selected": "1", "semantic_option_not_selected": "1",
		"semantic_candidate_confidences": "0.8125;", "semantic_acceptance_thresholds": "0.75;",
	} {
		index := -1
		for i, column := range header {
			if column == name {
				index = i
				break
			}
		}
		if index < 0 || record[index] != want {
			t.Fatalf("CSV %s=%q, want %q", name, func() string {
				if index < 0 {
					return "<missing column>"
				}
				return record[index]
			}(), want)
		}
	}
	path := filepath.Join(t.TempDir(), "semantic-option-metrics.csv")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	csvWriter := csv.NewWriter(file)
	if err := csvWriter.Write(header); err != nil {
		t.Fatal(err)
	}
	if err := csvWriter.Write(record); err != nil {
		t.Fatal(err)
	}
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	parsed, err := readCoverageEvidenceCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 1 || !parsed[0].SemanticOptionDecisionCountsKnown || parsed[0].SemanticOptionDecisionCalls != 2 || parsed[0].SemanticOptionGatewayAttempts != 1 || parsed[0].SemanticOptionSelections != 1 || parsed[0].SemanticOptionNonSelections != 1 {
		t.Fatalf("semantic-option metrics failed CSV round trip: %#v", parsed)
	}
}

func TestSemanticOptionDecisionMetricsRetainNoEvidenceFallback(t *testing.T) {
	result := row{}
	result.collectInference(nil)
	result.setSemanticOptionDecisionCalls(1)
	if !result.SemanticOptionDecisionCountsKnown || result.SemanticOptionDecisionCalls != 1 || result.SemanticOptionGatewayAttempts != 0 || result.SemanticOptionSelections != 0 || result.SemanticOptionNonSelections != 1 {
		t.Fatalf("controller invocation without inference evidence was lost: %#v", result)
	}
	record := result.csvRecord(1)
	for name, want := range map[string]string{"semantic_option_decisions": "1", "semantic_option_gateway_attempts": "0", "semantic_option_selected": "0", "semantic_option_not_selected": "1"} {
		index := slices.Index(header, name)
		if index < 0 || record[index] != want {
			t.Fatalf("CSV %s=%q, want %q", name, func() string {
				if index < 0 {
					return "<missing column>"
				}
				return record[index]
			}(), want)
		}
	}
}

func TestCoverageCSVPreservesMeasuredAndUnknownDecisionTiming(t *testing.T) {
	t.Run("new fields round trip", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "measured.csv")
		measured := row{
			RunID: "run-1", SuiteVersion: "0.4.0", TaskID: "emu-clock", Target: "api36-emulator", Route: "decide_accurate_controller",
			SemanticResidencyLeaseKnown: true, SemanticResidencyLeaseMS: 15637,
			SemanticGatewayDecideKnown: true, SemanticGatewayDecideMS: 55,
			SemanticGatewayCallAttemptsKnown: true, SemanticGatewayCallAttempts: 1,
			SemanticCandidateConfidences: "0.9908", SemanticAcceptanceThresholds: "0.75",
			SemanticResidencyLeaseEvents: "acquired;reused", SemanticResidencyModels: "winnow:e4b;winnow:e4b",
			SemanticResidencyDigests: "sha256:aaa;sha256:aaa", SemanticResidencyDeclaredVRAMBytes: "8589934592;8589934592",
			SemanticResidencyDecisionClasses:       "cold_model_admission;warm_resident_lease",
			SemanticResidencyResidentBeforeAcquire: "false;true", SemanticResidencyMemoryObserved: "true;true",
			SemanticResidencyEnsureMS: "1340;4", SemanticResidencyObservedVRAMBytes: "8589934592;8589934592",
		}
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		writer := csv.NewWriter(file)
		if err := writer.Write(header); err != nil {
			t.Fatal(err)
		}
		if err := writer.Write(measured.csvRecord(1)); err != nil {
			t.Fatal(err)
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		rows, err := readCoverageEvidenceCSV(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || !rows[0].SemanticResidencyLeaseKnown || rows[0].SemanticResidencyLeaseMS != 15637 || !rows[0].SemanticGatewayDecideKnown || rows[0].SemanticGatewayDecideMS != 55 || !rows[0].SemanticGatewayCallAttemptsKnown || rows[0].SemanticGatewayCallAttempts != 1 {
			t.Fatalf("measured timing did not round-trip: %#v", rows)
		}
		if rows[0].SemanticCandidateConfidences != "0.9908" || rows[0].SemanticAcceptanceThresholds != "0.75" {
			t.Fatalf("confidence provenance did not round-trip: %#v", rows[0])
		}
		if rows[0].SemanticResidencyLeaseEvents != measured.SemanticResidencyLeaseEvents || rows[0].SemanticResidencyModels != measured.SemanticResidencyModels || rows[0].SemanticResidencyDigests != measured.SemanticResidencyDigests || rows[0].SemanticResidencyDeclaredVRAMBytes != measured.SemanticResidencyDeclaredVRAMBytes || rows[0].SemanticResidencyDecisionClasses != measured.SemanticResidencyDecisionClasses || rows[0].SemanticResidencyResidentBeforeAcquire != measured.SemanticResidencyResidentBeforeAcquire || rows[0].SemanticResidencyMemoryObserved != measured.SemanticResidencyMemoryObserved || rows[0].SemanticResidencyEnsureMS != measured.SemanticResidencyEnsureMS || rows[0].SemanticResidencyObservedVRAMBytes != measured.SemanticResidencyObservedVRAMBytes {
			t.Fatalf("residency identity and event provenance did not round-trip: %#v", rows[0])
		}
	})
	t.Run("legacy columns remain unknown", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "legacy.csv")
		if err := os.WriteFile(path, []byte("task_id,target,route,success\nold-task,api36-emulator,direct,true\n"), 0600); err != nil {
			t.Fatal(err)
		}
		rows, err := readCoverageEvidenceCSV(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].SemanticResidencyLeaseKnown || rows[0].SemanticGatewayDecideKnown || rows[0].SemanticGatewayCallAttemptsKnown {
			t.Fatalf("legacy missing metrics must remain unknown: %#v", rows)
		}
	})
}

func TestSuiteExportsAgentStateObservationProvenance(t *testing.T) {
	measured := row{
		RunID: "run-state", SuiteVersion: "0.4.0", TaskID: "emu-launcher", Target: "api36-emulator", Route: "direct",
		StateObservationMS: 14, StateObservationReads: 1, StateObservationSource: "usb",
		StateObservationPath: "agent_fields", StateObservationStatus: "live",
		StateObservationFields: []string{strategy.AgentStateFieldForegroundPackage},
	}
	path := filepath.Join(t.TempDir(), "state-observation.csv")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := csv.NewWriter(file)
	if err := writer.Write(header); err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(measured.csvRecord(1)); err != nil {
		t.Fatal(err)
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	rows, err := readCoverageEvidenceCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].StateObservationMS != measured.StateObservationMS || rows[0].StateObservationReads != 1 || rows[0].StateObservationSource != "usb" || rows[0].StateObservationPath != "agent_fields" || rows[0].StateObservationStatus != "live" || !reflect.DeepEqual(rows[0].StateObservationFields, measured.StateObservationFields) {
		t.Fatalf("state-observation provenance did not round-trip: %#v", rows)
	}
	legacyRows, err := readCoverageEvidenceCSV(writeLegacyStateCSV(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(legacyRows) != 1 || legacyRows[0].StateObservationMS != 0 || legacyRows[0].StateObservationReads != 0 || legacyRows[0].StateObservationSource != "" || legacyRows[0].StateObservationStatus != "" {
		t.Fatalf("legacy missing state-observation columns should remain unknown: %#v", legacyRows)
	}
}

func writeLegacyStateCSV(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "legacy-state.csv")
	if err := os.WriteFile(path, []byte("task_id,target,route,success\nold-task,api36-emulator,direct,true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestScorecardSummarySeparatesSemanticLeaseAndGatewayDecision(t *testing.T) {
	var output strings.Builder
	rows := []row{{
		Route: "decide_accurate_controller", Success: true, WallMS: 200, SemanticDecisionMS: 80,
		SemanticResidencyLeaseKnown: true, SemanticResidencyLeaseMS: 30,
		SemanticGatewayDecideKnown: true, SemanticGatewayDecideMS: 50,
		SemanticGatewayCallAttemptsKnown: true, SemanticGatewayCallAttempts: 1,
		SemanticOptionDecisionCountsKnown: true, SemanticOptionDecisionCalls: 2, SemanticOptionGatewayAttempts: 1, SemanticOptionSelections: 1, SemanticOptionNonSelections: 1,
		SemanticResidencyLeaseEvents: "acquired;reused", SemanticResidencyModels: "winnow:e4b;winnow:e4b",
		SemanticResidencyDigests: "sha256:aaa;sha256:aaa", SemanticResidencyDeclaredVRAMBytes: "8589934592;8589934592",
		SemanticResidencyDecisionClasses:       "cold_model_admission;warm_resident_lease",
		SemanticResidencyResidentBeforeAcquire: "false;true", SemanticResidencyMemoryObserved: "true;true",
		SemanticResidencyEnsureMS: "1340;4", SemanticResidencyObservedVRAMBytes: "8589934592;8589934592",
	}}
	if err := writeScorecardSummary(&output, "0.4.0", "api36-emulator", 1201, 1, []string{"decide_accurate_controller"}, rows); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	if !strings.Contains(text, "| decide_accurate_controller | 1 | 1 | 0 | 200 | — | — | — | 80 | 30 | 50 |") {
		t.Fatalf("lease and Gateway timings were not separated in summary: %s", text)
	}
	if !strings.Contains(text, "Semantic decisions / Gateway attempts / selected / not selected") || !strings.Contains(text, "| 2 / 1 / 1 / 1 | unknown |") {
		t.Fatalf("summary did not separate semantic-controller use from generic inference: %s", text)
	}
	for _, want := range []string{"Local model residency accounting", "acquired, reused", "winnow:e4b@sha256:aaa", "8589934592", "cold_model_admission, warm_resident_lease", "false, true", "1340, 4", "observed VRAM comes from the owner’s post-acquire resident inventory"} {
		if !strings.Contains(text, want) {
			t.Fatalf("residency accounting summary missing %q: %s", want, text)
		}
	}
}

func TestComparableObservationPairRequiresSourceIndependentStartAndExactAssertions(t *testing.T) {
	check := func(name string, left, right row, want bool) {
		t.Helper()
		if got := comparableObservationPair(left, right); got != want {
			t.Fatalf("%s: comparableObservationPair()=%t, want %t", name, got, want)
		}
	}
	standard := row{
		TaskID: "emu-01", Target: "api36-emulator", Route: "direct_agent_baseline", Success: true,
		SemanticSource: "uiautomator_dump", StartStateMatchFingerprint: "stable-screen-hash",
		StartAssertionKind: "foreground_package", StartAssertionExpected: "com.google.android.apps.nexuslauncher", StartAssertionObserved: "com.google.android.apps.nexuslauncher",
		StartSelectedControlExpected: "Clock", StartSelectedControlObserved: "Clock", StartTargetUnselectedExpected: "Timer", StartTargetUnselectedObserved: "unselected",
		AssertionKind: "foreground_package", AssertionExpected: "com.android.settings", AssertionObserved: "com.android.settings",
	}
	compressed := standard
	compressed.SemanticSource = "uiautomator_dump_compressed"
	check("source-independent start", standard, compressed, true)

	changedStart := compressed
	changedStart.StartStateMatchFingerprint = "different-screen-hash"
	check("different start state", standard, changedStart, false)
	missingStartAssertion := compressed
	missingStartAssertion.StartAssertionObserved = ""
	check("missing exact start assertion", standard, missingStartAssertion, false)
	selectedTargetAtStart := compressed
	selectedTargetAtStart.StartTargetUnselectedObserved = "selected"
	check("target was selected at start", standard, selectedTargetAtStart, false)
	wrongTerminal := compressed
	wrongTerminal.AssertionObserved = "com.android.settings/.OtherActivity"
	check("wrong terminal assertion", standard, wrongTerminal, false)
	sameSource := compressed
	sameSource.SemanticSource = "uiautomator_dump"
	check("same semantic source", standard, sameSource, false)
}

func TestCoverageMatrixKeepsAllFrozenTaskRouteRowsVisible(t *testing.T) {
	manifest := suite{Version: "0.2.0", Routes: []string{"direct", "direct_agent_baseline", "decide_accurate_controller"}, Targets: []suiteTarget{{ID: "api36-emulator"}}}
	for i := 1; i <= 30; i++ {
		manifest.Tasks = append(manifest.Tasks, task{ID: fmt.Sprintf("task-%02d", i), Target: "api36-emulator", Assertion: "foreground_package", Expected: "com.example.app"})
	}
	evidence := []row{{TaskID: "task-01", Target: "api36-emulator", Route: "direct", Success: true, AssertionKind: "foreground_package", AssertionExpected: "com.example.app", AssertionObserved: "com.example.app", FailureCode: "", DirectRouteStepsKnown: true, DirectRouteSteps: 1, InferenceAttemptsKnown: true}}
	var out strings.Builder
	err := writeCoverageMatrix(&out, manifest, evidence, "retained.csv", "not run: no retained route row")
	if err != nil {
		t.Fatal(err)
	}
	sections := strings.Split(out.String(), "## Task/device/route evidence")
	if len(sections) != 2 {
		t.Fatal("missing task/device/route matrix section")
	}
	detail := strings.Split(sections[1], "## Equal-task route-pair eligibility")[0]
	lines := strings.Split(strings.TrimSpace(detail), "\n")
	if got, want := len(lines)-2, 90; got != want {
		t.Fatalf("task/device/route rows=%d, want all %d manifest tasks × routes", got, want)
	}
	for i := 1; i <= 30; i++ {
		id := fmt.Sprintf("| task-%02d |", i)
		if got := strings.Count(detail, id); got != 3 {
			t.Fatalf("task-%02d appears %d times in complete matrix, want 3 routes", i, got)
		}
	}
	if !strings.Contains(detail, "| task-02 | api36-emulator | direct | unrun/unsupported | no | not run: no retained route row |") {
		t.Fatal("missing tasks must remain visible as unrun with their reason")
	}
	if !strings.Contains(detail, "| task-01 | api36-emulator | direct | passed | yes | typed terminal exactly matched manifest") {
		t.Fatal("a successful row must be backed by the exact frozen typed terminal")
	}
}

func TestCoverageMatrixAuthorizationSkipIsUnrunAndOutsideAttemptedDenominator(t *testing.T) {
	manifest := suite{Version: "0.2.0", Routes: []string{"direct", "direct_agent_baseline", "decide_accurate_controller"}, Targets: []suiteTarget{{ID: "moto-g7"}}, Tasks: []task{{ID: "phone-01", Target: "moto-g7", Assertion: "foreground_package", Expected: "com.android.settings"}}}
	evidence := []row{{TaskID: "phone-01", Target: "moto-g7", Route: "direct", FailureCode: "operator_authorization_required", EvidenceRef: "operator approval missing"}}
	var out strings.Builder
	if err := writeCoverageMatrix(&out, manifest, evidence, "retained.csv", "authenticator route blocked"); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, "| moto-g7 | direct | 1 | 0 | 0 | 1 | 0/0 |") {
		t.Fatal("authorization skip must be visible as unrun and excluded from attempted denominator")
	}
	if !strings.Contains(text, "unrun/unsupported | no | operator approval missing") {
		t.Fatal("authorization reason must remain attached to the row")
	}
	if !strings.Contains(text, "unrun/unsupported | no | authenticator route blocked") {
		t.Fatal("missing rows must retain the supplied unrun reason")
	}
}

func TestCoverageMatrixAcceptsHeaderOnlyCandidateEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "no-rows.csv")
	if err := os.WriteFile(path, []byte("task_id,target,route,success\n"), 0600); err != nil {
		t.Fatal(err)
	}
	evidence, err := readCoverageEvidenceCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	manifest := suite{Version: "0.4.0", Routes: []string{"direct"}, Tasks: []task{{ID: "emu-08-gmail", Target: "api36-emulator", Assertion: "foreground_package", Expected: "com.google.android.gm"}}}
	var out strings.Builder
	if err := writeCoverageMatrix(&out, manifest, evidence, path, "unrun: candidate manifest has not been executed"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "| emu-08-gmail | api36-emulator | direct | unrun/unsupported | no | unrun: candidate manifest has not been executed |") {
		t.Fatal("header-only evidence must leave candidate route visibly unrun")
	}
}

func TestFrozenFull30CandidatePreservesV02AndMapsOnlyTwoEmulatorTasks(t *testing.T) {
	load := func(name string) (suite, []byte) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		var manifest suite
		if err := yaml.Unmarshal(data, &manifest); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		return manifest, data
	}
	legacy, legacyBytes := load("DC7-SUITE-v0.2.yaml")
	candidate, _ := load("DC7-SUITE-v0.4.yaml")
	hash := sha256.Sum256(legacyBytes)
	if got := hex.EncodeToString(hash[:]); got != "9e2420cd570c2882d7bde47059457a04fda574ff9a7d2ca7b4d81542f7382da9" {
		t.Fatalf("frozen v0.2 bytes changed: sha256=%s", got)
	}
	if legacy.Version != "0.2.0" || candidate.Version != "0.4.0" {
		t.Fatalf("unexpected suite versions legacy=%s candidate=%s", legacy.Version, candidate.Version)
	}
	if err := validateSuite(legacy); err == nil || !strings.Contains(err.Error(), `target "moto-g7" has conflicting return_home packages`) {
		t.Fatalf("legacy suite must fail closed on the unresolved Moto Home package conflict, got %v", err)
	}
	if err := validateSuite(candidate); err == nil || !strings.Contains(err.Error(), `target "moto-g7" has conflicting return_home packages`) {
		t.Fatalf("candidate suite must fail closed on the unresolved Moto Home package conflict, got %v", err)
	}
	if len(legacy.Tasks) != 30 || len(candidate.Tasks) != 30 {
		t.Fatalf("task counts legacy=%d candidate=%d, want 30 each", len(legacy.Tasks), len(candidate.Tasks))
	}
	counts := map[string]int{}
	for _, task := range candidate.Tasks {
		counts[task.Target]++
	}
	for _, target := range []string{"hisense-google-tv", "moto-g7", "api36-emulator"} {
		if counts[target] != 10 {
			t.Errorf("candidate target %s has %d tasks, want 10", target, counts[target])
		}
	}
	oldByID, newByID := map[string]task{}, map[string]task{}
	for _, task := range legacy.Tasks {
		oldByID[task.ID] = task
	}
	for _, task := range candidate.Tasks {
		newByID[task.ID] = task
	}
	for id, task := range oldByID {
		if id == "emu-08" || id == "emu-09" {
			continue
		}
		if got, ok := newByID[id]; !ok || !reflect.DeepEqual(got, task) {
			t.Errorf("unchanged task %s differs from legacy v0.2: got=%+v want=%+v", id, got, task)
		}
	}
	if len(candidate.Substitutions) != 2 {
		t.Fatalf("substitution mappings=%d, want exactly 2", len(candidate.Substitutions))
	}
	for _, expected := range []suiteSubstitute{
		{OldTaskID: "emu-08", NewTaskID: "emu-08-gmail", OldGoal: "launch package:com.google.android.calculator", OldAssertion: "foreground_package=com.google.android.calculator", NewGoal: "launch package:com.google.android.gm", NewAssertion: "foreground_package=com.google.android.gm", ValidatedIn: "0.3.0", ValidatedTaskID: "emu-08"},
		{OldTaskID: "emu-09", NewTaskID: "emu-09-wifi", OldGoal: "open_accessibility_settings", OldAssertion: "foreground_package=com.android.settings", NewGoal: "open_wifi_settings", NewAssertion: "foreground_package=com.android.settings", ValidatedIn: "0.3.0", ValidatedTaskID: "emu-06"},
	} {
		matched := false
		for _, actual := range candidate.Substitutions {
			if actual.OldTaskID == expected.OldTaskID {
				matched = true
				if actual.OldTaskID != expected.OldTaskID || actual.NewTaskID != expected.NewTaskID || actual.OldGoal != expected.OldGoal || actual.OldAssertion != expected.OldAssertion || actual.NewGoal != expected.NewGoal || actual.NewAssertion != expected.NewAssertion || actual.ValidatedIn != expected.ValidatedIn || actual.ValidatedTaskID != expected.ValidatedTaskID || strings.TrimSpace(actual.Reason) == "" {
					t.Errorf("incorrect substitution mapping for %s: %+v", expected.OldTaskID, actual)
				}
			}
		}
		if !matched {
			t.Errorf("missing substitution mapping from %s", expected.OldTaskID)
		}
		replacement, ok := newByID[expected.NewTaskID]
		if !ok {
			t.Errorf("replacement task %s absent", expected.NewTaskID)
			continue
		}
		if replacement.StartExpectedPackage != "com.google.android.apps.nexuslauncher" {
			t.Errorf("replacement %s lacks exact launcher reset package proof: %q", replacement.ID, replacement.StartExpectedPackage)
		}
		if replacement.Assertion != "foreground_package" || replacement.Expected == "" {
			t.Errorf("replacement %s lacks typed exact terminal assertion: %+v", replacement.ID, replacement)
		}
		if want := strings.TrimPrefix(expected.NewAssertion, "foreground_package="); replacement.Expected != want {
			t.Errorf("replacement %s terminal package=%q, want %q from substitution map", replacement.ID, replacement.Expected, want)
		}
	}
}

func TestFrozenStartPackageAssertionMustMatchResetReadback(t *testing.T) {
	sample := task{Start: "launcher", StartExpectedPackage: "com.google.android.apps.nexuslauncher"}
	if !matchesFrozenStartPackage(sample, "com.google.android.apps.nexuslauncher") {
		t.Fatal("exact declared reset package should pass")
	}
	if matchesFrozenStartPackage(sample, "com.android.settings") {
		t.Fatal("reset package mismatch must fail closed")
	}
	if !matchesFrozenStartPackage(task{Start: "launcher"}, "com.google.android.apps.nexuslauncher") {
		t.Fatal("legacy tasks without a pinned package must preserve their existing target-derived assertion")
	}
}

func TestComparableAgentRoutePairRequiresEqualTaskResetSourceAndTerminal(t *testing.T) {
	standard := row{
		TaskID: "emu-01", Target: "api36-emulator", Route: "direct_agent_baseline", Success: true,
		StartStateMatchFingerprint: "reset-key", StartAssertionKind: "foreground_package", StartAssertionExpected: "com.launcher", StartAssertionObserved: "com.launcher",
		SemanticSource: "uiautomator_dump", AssertionKind: "foreground_package", AssertionExpected: "com.android.settings", AssertionObserved: "com.android.settings",
	}
	controller := standard
	controller.Route = "decide_accurate_controller"
	if ok, reason := comparableAgentRoutePair(standard, controller); !ok {
		t.Fatalf("exact equal-task pair rejected: %s", reason)
	}
	frozen := task{ID: standard.TaskID, Target: standard.Target, Assertion: "foreground_package", Expected: "com.android.settings"}
	if ok, reason := comparableAgentTaskPair(standard, controller, frozen); !ok {
		t.Fatalf("pair matching the frozen manifest was rejected: %s", reason)
	}
	frozen.Expected = "com.android.camera2"
	if ok, reason := comparableAgentTaskPair(standard, controller, frozen); ok || !strings.Contains(reason, "frozen manifest assertion") {
		t.Fatalf("pair with a different manifest terminal accepted: %q", reason)
	}
	for name, mutate := range map[string]func(*row, *row){
		"task":            func(left, right *row) { right.TaskID = "emu-02" },
		"reset key":       func(left, right *row) { right.StartStateMatchFingerprint = "other-reset" },
		"reset assertion": func(left, right *row) { right.StartAssertionObserved = "com.other.launcher" },
		"semantic source": func(left, right *row) { right.SemanticSource = "uiautomator_dump_compressed" },
		"terminal":        func(left, right *row) { right.AssertionObserved = "com.other.package" },
		"failed terminal": func(left, right *row) { right.Success = false },
	} {
		t.Run(name, func(t *testing.T) {
			left, right := standard, controller
			mutate(&left, &right)
			if ok, reason := comparableAgentRoutePair(left, right); ok || !strings.HasPrefix(reason, "excluded:") {
				t.Fatalf("mismatched %s pair accepted or lacks exclusion: %q", name, reason)
			}
		})
	}
}

func TestCoverageEvidenceParserLeavesAbsentMetricsUnknown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.csv")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := csv.NewWriter(file)
	if err := w.Write([]string{"task_id", "target", "route", "success", "inference_attempts", "failure_code"}); err != nil {
		t.Fatal(err)
	}
	if err := w.Write([]string{"emu-01", "api36-emulator", "direct", "true", "0", ""}); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	rows, err := readCoverageEvidenceCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].DirectRouteStepsKnown || rows[0].RouteAttributionKnown || !rows[0].InferenceAttemptsKnown || rows[0].InferenceAttempts != 0 || rows[0].SemanticOptionDecisionCountsKnown {
		t.Fatalf("legacy absent metrics must not be synthesized as zero: %#v", rows)
	}
}

func TestClockCandidateSeedRunsControllerBeforeBaseline(t *testing.T) {
	routes := taskRouteSequence([]string{"direct", "direct_agent_baseline", "decide_accurate_controller"}, rand.New(rand.NewSource(2)))
	if len(routes) != 3 || routes[0] != "direct" || routes[1] != "decide_accurate_controller" || routes[2] != "direct_agent_baseline" {
		t.Fatalf("seed 2 task route sequence=%v", routes)
	}
}

func TestScorecardSummaryExcludesAuthorizationSkipsAndPreservesUnknownCost(t *testing.T) {
	var output strings.Builder
	rows := []row{
		{Route: "direct", Success: true, WallMS: 100, ObservationMS: 10, CostUSD: "0"},
		{Route: "direct", FailureCode: "operator_authorization_required"},
		{Route: "direct_agent_baseline", InferenceAttempts: 1, WallMS: 500, DecisionMS: 500, SemanticDecisionMS: 200, FallbackPlannerMS: 300, CostProvenance: "inference attempted; cost unknown"},
	}
	if err := writeScorecardSummary(&output, "0.1.0", "api36-emulator", 1201, 2, []string{"direct", "direct_agent_baseline"}, rows); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	if !strings.Contains(text, "| direct | 1 | 1 | 1 | 100 | 10 |") {
		t.Fatalf("authorization skip was not separated from attempted denominator: %s", text)
	}
	if !strings.Contains(text, "| direct_agent_baseline | 0 | 1 | 0 | 500 | — | 500 | — | 200 | — | — | 300 |") || !strings.Contains(text, "| 1 | not recorded | not recorded | unknown |") {
		t.Fatalf("unknown inference cost was not preserved: %s", text)
	}
}

func TestPairedControllerComparisonRequiresSameStartAndTypedTerminal(t *testing.T) {
	base := row{TaskID: "task-01", Target: "emu-01", Route: "direct_agent_baseline", StartStateMatchFingerprint: "start-a", StartAssertionKind: "package", StartAssertionExpected: "com.test.app", StartAssertionObserved: "com.test.app", AssertionKind: "package", AssertionExpected: "com.test.app", AssertionObserved: "com.test.app", Success: true, WallMS: 1000}
	controller := base
	controller.Route = "decide_accurate_controller"
	controller.WallMS = 850
	secondBase := base
	secondBase.TaskID = "task-02"
	secondController := controller
	secondController.TaskID = "task-02"
	secondController.StartStateMatchFingerprint = "different-start"
	thirdBase := base
	thirdBase.TaskID = "task-03"
	thirdController := controller
	thirdController.TaskID = "task-03"
	thirdController.Success = false
	thirdController.AssertionObserved = "com.wrong.app"
	var output strings.Builder
	if err := writePairedControllerComparison(&output, []row{base, controller, secondBase, secondController, thirdBase, thirdController}); err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"| 2 | 1 | 1 | 0 | 0 | 1 | 0 | -150 |", "Success requires the independently observed terminal"} {
		if !strings.Contains(output.String(), expected) {
			t.Fatalf("paired comparison omitted %q:\n%s", expected, output.String())
		}
	}
}

func TestPairedControllerComparisonExcludesAmbiguousRouteRows(t *testing.T) {
	base := row{TaskID: "task-01", Target: "emu-01", Route: "direct_agent_baseline", StartStateMatchFingerprint: "start-a", StartAssertionKind: "package", StartAssertionExpected: "com.test.app", StartAssertionObserved: "com.test.app", AssertionKind: "package", AssertionExpected: "com.test.app", AssertionObserved: "com.test.app", Success: true, WallMS: 1000}
	controller := base
	controller.Route = "decide_accurate_controller"
	var output strings.Builder
	if err := writePairedControllerComparison(&output, []row{base, base, controller}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "| 0 | 0 | 0 | 0 | 0 | 0 | 1 | — |") {
		t.Fatalf("duplicate route rows must be excluded as ambiguous:\n%s", output.String())
	}
}

func TestSuiteApplicationStartRequiresTypedPackage(t *testing.T) {
	manifest := suite{
		Version: "0.2.0",
		Routes:  []string{"direct", "direct_agent_baseline", "decide_accurate_controller"},
		Tasks:   []task{{ID: "emu-gmail", Target: "api36-emulator", Start: "application", StartPackage: "com.google.android.gm", Goal: "Find Gmail", Assertion: "foreground_package", Expected: "com.google.android.gm"}},
	}
	if err := validateSuite(manifest); err != nil {
		t.Fatalf("valid application start was rejected: %v", err)
	}
	manifest.Tasks[0].StartPackage = "com.google.android.gm; input keyevent 3"
	if err := validateSuite(manifest); err == nil {
		t.Fatal("application start accepted a non-package value")
	}
	manifest.Tasks[0].Start, manifest.Tasks[0].StartPackage = "launcher", "com.google.android.gm"
	if err := validateSuite(manifest); err == nil {
		t.Fatal("launcher start accepted an unused start_package")
	}
}

func TestSuiteRejectsConflictingReturnHomePackagesPerTarget(t *testing.T) {
	manifest := suite{
		Version: "0.2.0",
		Routes:  []string{"direct", "direct_agent_baseline", "decide_accurate_controller"},
		Tasks: []task{
			{ID: "phone-a", Target: "moto-g7", Start: "settings", Goal: "return_home", Assertion: "foreground_package", Expected: "com.motorola.launcher3"},
			{ID: "phone-b", Target: "moto-g7", Start: "launcher", Goal: "return_home", Assertion: "foreground_package", Expected: "com.google.android.apps.nexuslauncher"},
		},
	}
	if err := validateSuite(manifest); err == nil || !strings.Contains(err.Error(), "confirm one target Home package before scoring") {
		t.Fatalf("conflicting target Home packages should block collection, got %v", err)
	}
	manifest.Tasks[1].Expected = "com.motorola.launcher3"
	if err := validateSuite(manifest); err != nil {
		t.Fatalf("one consistent target Home package should validate: %v", err)
	}
	manifest.Tasks[1].Target = "another-phone"
	manifest.Tasks[1].Expected = "com.google.android.apps.nexuslauncher"
	if err := validateSuite(manifest); err != nil {
		t.Fatalf("different targets may have different Home packages: %v", err)
	}
}

func TestClockResetRequiresTypedSelectedTabAndIgnoresVolatileNonActionableText(t *testing.T) {
	manifest := suite{
		Version: "0.2.0",
		Routes:  []string{"direct", "direct_agent_baseline", "decide_accurate_controller"},
		Tasks:   []task{{ID: "sem-clock", Target: "api36-emulator", Start: "application", StartPackage: "com.google.android.deskclock", ResetControl: "Clock", StartSelectedControl: "Clock", StartMatch: "actionable_controls", Goal: "Open the screen where I can set a duration that counts down to an alert.", Assertion: "selected_control", Expected: "Timer"}},
	}
	if err := validateSuite(manifest); err != nil {
		t.Fatalf("valid deterministic Clock reset rejected: %v", err)
	}
	manifest.Tasks[0].StartSelectedControl = ""
	if err := validateSuite(manifest); err == nil {
		t.Fatal("Clock reset without typed selected-tab assertion was accepted")
	}

	selected := true
	unselected := false
	base := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{
		{Text: "Clock", Class: "android.widget.TextView", Clickable: true, Enabled: true, Selected: &selected},
		{Text: "Timer", Class: "android.widget.TextView", Clickable: true, Enabled: true, Selected: &unselected},
		{Text: "12:34", Class: "android.widget.TextView", Enabled: true},
	}}
	changedDisplay := base
	changedDisplay.Elements = append([]strategy.SemanticElement(nil), base.Elements...)
	changedDisplay.Elements[2].Text = "12:35"
	if got := taskStartMatchFingerprint(manifest.Tasks[0], base); got != taskStartMatchFingerprint(manifest.Tasks[0], changedDisplay) {
		t.Fatal("volatile non-actionable display text changed the declared control-state pairing key")
	}
	changedTab := changedDisplay
	changedTab.Elements = append([]strategy.SemanticElement(nil), changedDisplay.Elements...)
	changedTab.Elements[0].Selected = &unselected
	changedTab.Elements[1].Selected = &selected
	if got := taskStartMatchFingerprint(manifest.Tasks[0], base); got == taskStartMatchFingerprint(manifest.Tasks[0], changedTab) {
		t.Fatal("selected-tab change did not change the pairing key")
	}
	if !semanticControlSelected(base, "Clock", true) || !semanticControlSelected(base, "Timer", false) {
		t.Fatal("typed Clock start assertions did not pass")
	}
	if semanticControlSelected(base, "Timer", true) {
		t.Fatal("unselected Timer unexpectedly passed the selected assertion")
	}
}

func TestExpectedStartForegroundPackageUsesExactResetProfile(t *testing.T) {
	r := runner{homePackage: "com.android.launcher", settingsPackage: "com.android.settings", youtubePackage: "com.google.android.youtube"}
	for _, tc := range []struct{ start, startPackage, want string }{
		{"launcher", "", "com.android.launcher"},
		{"settings", "", "com.android.settings"},
		{"youtube", "", "com.google.android.youtube"},
		{"application", "com.example.app", "com.example.app"},
		{"unknown", "", ""},
	} {
		got := r.expectedStartForegroundPackage(task{Start: tc.start, StartPackage: tc.startPackage})
		if got != tc.want {
			t.Fatalf("start %q package %q: expected %q, got %q", tc.start, tc.startPackage, tc.want, got)
		}
	}
}

func TestObservationComparisonReadsCSVAndReportsOnlyExactPairs(t *testing.T) {
	standard := row{
		TaskID: "emu-01", Target: "api36-emulator", Route: "direct", Success: true,
		SemanticSource: "uiautomator_dump", StartStateMatchFingerprint: "same-start",
		SemanticObservationCalls: 2, SemanticDumpFallbackCalls: 2, SemanticUIAutomatorStandardCalls: 2, SemanticUIAutomatorStandardObserveUS: 80_000,
		StartAssertionKind: "foreground_package", StartAssertionExpected: "com.google.android.apps.nexuslauncher", StartAssertionObserved: "com.google.android.apps.nexuslauncher",
		AssertionKind: "foreground_package", AssertionExpected: "com.android.settings", AssertionObserved: "com.android.settings",
		WallMS: 1000, ObservationMS: 300, DecisionMS: 20, ActionMS: 500, VerificationMS: 100,
	}
	compressed := standard
	compressed.SemanticSource = "uiautomator_dump_compressed"
	compressed.SemanticUIAutomatorStandardCalls, compressed.SemanticUIAutomatorCompressedCalls = 0, 2
	compressed.SemanticUIAutomatorStandardObserveUS, compressed.SemanticUIAutomatorCompressedObserveUS = 0, 105_000
	compressed.WallMS, compressed.ObservationMS, compressed.DecisionMS, compressed.ActionMS, compressed.VerificationMS = 900, 250, 15, 450, 90
	standardOther := standard
	standardOther.TaskID = "emu-02"
	missingMatch := compressed
	missingMatch.TaskID = "emu-02"
	missingMatch.StartStateMatchFingerprint = "different-start"

	path := filepath.Join(t.TempDir(), "standard.csv")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := csv.NewWriter(file)
	if err := writer.Write(header); err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(standard.csvRecord(1)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Write(standardOther.csvRecord(1)); err != nil {
		t.Fatal(err)
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	rows, err := readComparisonRows(path)
	if err != nil || len(rows) != 2 || !comparableObservationPair(rows[0], compressed) || rows[0].SemanticUIAutomatorStandardCalls != 2 || rows[0].SemanticUIAutomatorStandardObserveUS != 80_000 {
		t.Fatalf("read comparison rows=%+v err=%v", rows, err)
	}

	var output strings.Builder
	if err := writeObservationPairSummary(&output, path, rows, []row{compressed, missingMatch}); err != nil {
		t.Fatal(err)
	}
	text := output.String()
	for _, expected := range []string{"eligible exact pairs: 1", "excluded semantic/reset/source/terminal mismatches: 1", "semantic start key mismatch", "| emu-01 | direct | true | true | 0/0/0 | 0/0/0 | 2/80000;0/0;0/0;0/0 | 0/0;2/105000;0/0;0/0 | eligible |", "| direct | uiautomator_dump | 2 | 40000 | 0 | — | — |", "| direct | uiautomator_dump_compressed | 0 | — | 2 | 52500 | — |", "| direct | observe | 1 | 300 | 250 | -50 |", "| direct | wall | 1 | 1000 | 900 | -100 |"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("comparison summary did not contain %q: %s", expected, text)
		}
	}
}

func TestComparisonRowsFailClosedOnManifestSourceAndKeyMismatch(t *testing.T) {
	key := make([]byte, 32)
	if _, err := cryptorand.Read(key); err != nil {
		t.Fatal(err)
	}
	keyID := navigationmemory.ComparisonAnchorDiagnosticKeyID(key)
	manifest := suite{Version: "0.4.0", Routes: []string{"direct"}, Tasks: []task{{ID: "emu-01", Target: "api36-emulator", Assertion: "foreground_package", Expected: "com.android.settings"}}}
	startMAC, endMAC := strings.Repeat("c", 64), strings.Repeat("d", 64)
	valid := row{SuiteVersion: manifest.Version, TaskID: "emu-01", Target: "api36-emulator", Route: "direct", AssertionKind: "foreground_package", AssertionExpected: "com.android.settings", AssertionObserved: "com.android.settings", Success: true, SemanticSource: "uiautomator_dump", AnchorHashKeyID: keyID, StartStateMatchFingerprint: navigationmemory.ComparisonAnchorFingerprintFromMACs(key, []string{startMAC}), EndStateMatchFingerprint: navigationmemory.ComparisonAnchorFingerprintFromMACs(key, []string{endMAC}), StartAnchorCounts: navigationmemory.ComparisonAnchorCounts{Total: 1}, EndAnchorCounts: navigationmemory.ComparisonAnchorCounts{Total: 1}, StartAnchorHashes: []string{startMAC}, EndAnchorHashes: []string{endMAC}, SemanticObservationCalls: 2, SemanticDumpFallbackCalls: 2, SemanticUIAutomatorStandardCalls: 2}
	for name, mutate := range map[string]func(*row){
		"wrong version":                               func(r *row) { r.SuiteVersion = "0.3.0" },
		"wrong task target":                           func(r *row) { r.Target = "moto-g7" },
		"unknown route":                               func(r *row) { r.Route = "improvised" },
		"wrong terminal":                              func(r *row) { r.AssertionExpected = "other" },
		"unknown semantic source":                     func(r *row) { r.SemanticSource = "raw-tree-dump" },
		"wrong diagnostic key":                        func(r *row) { r.AnchorHashKeyID = "wrong" },
		"invalid fingerprint":                         func(r *row) { r.EndStateMatchFingerprint = "raw ui text" },
		"fingerprint disagrees with redacted anchors": func(r *row) { r.EndStateMatchFingerprint = strings.Repeat("e", 64) },
		"semantic source counters disagree":           func(r *row) { r.SemanticObservationCalls++ },
		"invalid anchor hmac":                         func(r *row) { r.StartAnchorHashes = []string{"not-a-digest"} },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := valid
			mutate(&candidate)
			if err := validateComparisonRows([]row{candidate}, manifest, key); err == nil {
				t.Fatal("expected invalid comparison row to be rejected")
			}
		})
	}
	if err := validateComparisonRows([]row{valid}, manifest, key); err != nil {
		t.Fatalf("valid row rejected: %v", err)
	}
}

func TestAnchorDiagnosticKeyMustBePrivateAndStrong(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "key")
	if err := os.WriteFile(path, make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAnchorDiagnosticKey(path); err != nil {
		t.Fatalf("private key rejected: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readAnchorDiagnosticKey(path); err == nil {
		t.Fatal("group-readable key accepted")
	}
}
