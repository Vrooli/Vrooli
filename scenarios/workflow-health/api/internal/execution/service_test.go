package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"workflow-health/internal/validation"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/workflows"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"google.golang.org/protobuf/proto"
)

func TestRunScenarioStaticOnlyDoesNotCallBrowser(t *testing.T) {
	root := makeExecutionFixture(t, false)
	client := &fakeBrowserClient{}
	service := NewService(client)

	report, err := service.RunScenario(context.Background(), "sample", root, Options{})
	require.NoError(t, err)

	require.Equal(t, 1, report.Summary.Selected)
	require.Equal(t, 1, report.Summary.Skipped)
	require.Zero(t, client.executeCalls)
	require.Empty(t, report.Runs)
}

func TestBrowserUnavailableIsNotAnEvaluatedRun(t *testing.T) {
	err := connect.NewError(connect.CodeUnavailable, fmt.Errorf("Device Control unavailable"))
	if !browserUnavailable(err) {
		t.Fatal("Connect UNAVAILABLE must be classified as not evaluated")
	}
	if browserUnavailable(connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid workflow"))) {
		t.Fatal("invalid workflow must not be classified as unavailable")
	}
}

func TestRunScenarioPreservesUnavailableBrowserAsNotEvaluated(t *testing.T) {
	root := makeExecutionFixture(t, false)
	client := &fakeBrowserClient{validateErr: connect.NewError(connect.CodeUnavailable, errors.New("Device Control offline"))}
	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IncludeExecution: true})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.NotEvaluated)
	require.Equal(t, 0, report.Summary.Failed)
	require.Len(t, report.Runs, 1)
	require.True(t, report.Runs[0].NotEvaluated)
}

func TestRunScenarioExecutesObserverCaseAndWritesArtifacts(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, false)
	client := &fakeBrowserClient{
		result: &ExecuteResult{ExecutionID: "exec-1", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED},
		timeline: &bastimeline.ExecutionTimeline{
			ExecutionId: "exec-1",
			Entries:     []*bastimeline.TimelineEntry{completedEntry("exec-1", "open-dashboard", basactions.ActionType_ACTION_TYPE_NAVIGATE)},
			Status:      basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED,
			Logs:        []*bastimeline.TimelineLog{{Level: basbase.LogLevel_LOG_LEVEL_INFO, Message: "done"}},
		},
	}
	service := NewService(client)
	service.Now = fixedClock(time.Date(2026, 7, 2, 12, 0, 0, 0, time.UTC))

	report, err := service.RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
		RunID:            "run-1",
	})
	require.NoError(t, err)

	require.Equal(t, 1, report.Summary.Executed)
	require.Equal(t, 1, report.Summary.Passed)
	require.Equal(t, 1, client.validateCalls)
	require.Equal(t, 1, client.executeCalls)
	require.Equal(t, filepath.Join(root, "bas"), client.lastRequest.Parameters.ProjectRoot)
	require.Len(t, report.Runs, 1)
	run := report.Runs[0]
	require.True(t, run.Success)
	require.Equal(t, "exec-1", run.ExecutionID)
	require.NotEmpty(t, run.Artifact.Latest)
	require.FileExists(t, run.Artifact.Latest)
	require.FileExists(t, run.Artifact.Timeline)
}

func TestRunScenarioEnablesBrowserObservationFromCaseLabels(t *testing.T) {
	root := makeExecutionFixture(t, false)
	casePath := filepath.Join(root, "bas", "cases", "dashboard.json")
	writeFixtureJSON(t, casePath, map[string]any{
		"metadata": map[string]any{
			"name":           "Observe dashboard",
			"description":    "Records browser console and network signals for an ordinary journey.",
			"execution_mode": "observer",
			"labels": map[string]any{
				"reset":           "none",
				"capture_console": "true",
				"capture_network": "true",
			},
		},
		"nodes": fixtureNodes(),
	})
	client := &fakeBrowserClient{
		result: &ExecuteResult{ExecutionID: "observed-case", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED},
		timeline: &bastimeline.ExecutionTimeline{ExecutionId: "observed-case", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, Entries: []*bastimeline.TimelineEntry{{
			NodeId:  proto.String("open-dashboard"),
			Action:  &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE},
			Context: &basbase.EventContext{Origin: &basbase.EventContext_ExecutionId{ExecutionId: "observed-case"}, Success: proto.Bool(true)},
			Telemetry: &basdomain.ActionTelemetry{
				ConsoleLogArtifact: &basdomain.TelemetryArtifact{
					ArtifactId: "quiet-console", ContentType: "application/json", SizeBytes: proto.Int64(2),
				},
				NetworkEventArtifact: &basdomain.TelemetryArtifact{
					ArtifactId: "quiet-network", ContentType: "application/json", SizeBytes: proto.Int64(2),
				},
			},
		}}},
	}
	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IncludeExecution: true})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Passed)
	require.True(t, client.lastRequest.Options.CollectConsole)
	require.True(t, client.lastRequest.Options.CollectNetwork)
	require.False(t, client.lastRequest.Options.CollectDOM)
}

func TestRunScenarioRefusesObserverWithStaticSafetyErrorAndRunsSafeSibling(t *testing.T) {
	root := makeExecutionFixture(t, false)
	writeFixtureJSON(t, filepath.Join(root, "bas", "cases", "observer-unsafe.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Unsafe observer",
			"description":    "Contains a mutating browser action.",
			"execution_mode": "observer",
			"labels":         map[string]any{"reset": "none"},
		},
		"nodes": []map[string]any{{
			"id": "click-write", "action": map[string]any{"type": "ACTION_TYPE_CLICK"},
		}},
	})
	client := &fakeBrowserClient{result: &ExecuteResult{ExecutionID: "safe-sibling", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}}

	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
		Selector:         AssetSelector{CasesProvided: true, CasePaths: []string{"bas/cases/dashboard.json", "bas/cases/observer-unsafe.json"}},
	})
	require.NoError(t, err)
	require.Equal(t, 2, report.Summary.Selected)
	require.Equal(t, 1, report.Summary.Refused)
	require.Equal(t, 1, report.Summary.Passed)
	require.Equal(t, 1, client.validateCalls, "only the safe sibling may reach browser validation")
	require.Equal(t, 1, client.executeCalls, "only the safe sibling may execute")
	var unsafeRun *WorkflowRun
	for i := range report.Runs {
		if report.Runs[i].Asset.Path == "bas/cases/observer-unsafe.json" {
			unsafeRun = &report.Runs[i]
			break
		}
	}
	require.NotNil(t, unsafeRun, "selected observer asset must have its own run result")
	require.True(t, unsafeRun.Refused)
	require.Contains(t, unsafeRun.Error, "static safety error")
	requireFindingCode(t, report.Findings, validation.CodeObserverContentUnsafe)
}

func TestRunScenarioDoesNotInstallIsolationForObserverCase(t *testing.T) {
	root := makeExecutionFixture(t, false)
	client := &fakeBrowserClient{result: &ExecuteResult{ExecutionID: "exec-observer", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}}
	isolation := &fakeIsolation{}

	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
		Isolation:        isolation,
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Passed)
	require.Equal(t, 1, client.validateCalls)
	require.Equal(t, 1, client.executeCalls)
	require.False(t, isolation.acquired, "observer workflows must execute against the current target")
	require.False(t, isolation.closed)
	require.Empty(t, client.lastRequest.Parameters.RoutingLeaseID)
}

func TestRunScenarioRefusesRoutedObserverWhenIsolationInstallFailsBeforeBrowser(t *testing.T) {
	root := makeExecutionFixture(t, false)
	writeRoutedObserverCase(t, root)
	client := &fakeBrowserClient{}
	isolation := &fakeIsolation{acquireErr: os.ErrPermission}

	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
		Isolation:        isolation,
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, client.validateCalls)
	require.Zero(t, client.executeCalls)
	require.True(t, isolation.acquired)
	require.Contains(t, report.Isolation.InstallError, "permission")
	require.Contains(t, report.Runs[0].Error, "proven routed test isolation")
}

func TestRunScenarioExecutesRoutedObserverWithLeaseIdentity(t *testing.T) {
	root := makeExecutionFixture(t, false)
	writeRoutedObserverCase(t, root)
	client := &fakeBrowserClient{result: &ExecuteResult{ExecutionID: "routed-observer", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}}
	isolation := &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "fixture-lease"}}

	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IsolationLeaseID: "fixture-lease",
		IncludeExecution: true,
		Isolation:        isolation,
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Passed)
	require.Equal(t, 1, client.validateCalls)
	require.Equal(t, 1, client.executeCalls)
	require.True(t, isolation.acquired)
	require.True(t, isolation.closed)
	require.True(t, report.Isolation.Installed)
	require.Equal(t, "fixture-lease", report.Isolation.LeaseID)
	require.Equal(t, "fixture-lease", client.lastRequest.Parameters.RoutingLeaseID)
}

func TestRunScenarioRefusesRoutedObserverWithoutCompleteLeaseProof(t *testing.T) {
	for name, evidence := range map[string]IsolationEvidence{
		"not installed":    {LeaseID: "fixture-lease"},
		"missing identity": {Installed: true},
		"different lease":  {Installed: true, LeaseID: "another-owner"},
		"padded identity":  {Installed: true, LeaseID: " fixture-lease "},
	} {
		t.Run(name, func(t *testing.T) {
			root := makeExecutionFixture(t, false)
			writeRoutedObserverCase(t, root)
			client := &fakeBrowserClient{}
			isolation := &fakeIsolation{evidence: evidence}

			report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{
				IncludeExecution: true,
				Isolation:        isolation,
			})
			require.NoError(t, err)
			require.Equal(t, 1, report.Summary.Refused)
			require.Zero(t, client.validateCalls)
			require.Zero(t, client.executeCalls)
			require.True(t, isolation.closed, "an unproven acquired lease must still be cleaned up")
			require.False(t, report.Isolation.Installed)
			require.NotEmpty(t, report.Isolation.InstallError)
			require.Contains(t, report.Runs[0].Error, "proven routed test isolation")
		})
	}
}

func TestMutationRequiresExactRequestedLease(t *testing.T) {
	root := makeExecutionFixture(t, true)
	browser := &fakeBrowserClient{}
	wrong := &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "alien-lease"}}
	report, err := NewService(browser).RunScenario(t.Context(), "sample", root, Options{IncludeExecution: true, RunID: "requested", Isolation: wrong})
	require.NoError(t, err)
	require.Zero(t, browser.validateCalls)
	require.Zero(t, browser.executeCalls)
	require.True(t, wrong.closed)
	require.False(t, report.Isolation.Installed)
	require.Contains(t, report.Isolation.InstallError, "different lease")
	require.Equal(t, 1, report.Summary.Refused)
}

func writeRoutedObserverCase(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, "bas", "cases", "dashboard.json")
	var doc map[string]any
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &doc))
	metadata := doc["metadata"].(map[string]any)
	labels := metadata["labels"].(map[string]any)
	labels["routed_isolation"] = "true"
	writeFixtureJSON(t, path, doc)
}

func TestRunScenarioNeverLoadsOrRelaysAmbientTargetCredentials(t *testing.T) {
	root := makeExecutionFixture(t, false)
	path := filepath.Join(t.TempDir(), "local-session")
	t.Setenv("WORKFLOW_HEALTH_TARGET_LOCAL_SESSION_TOKEN_FILE", path)
	for _, exists := range []bool{false, true} {
		if exists {
			require.NoError(t, os.WriteFile(path, []byte("synthetic-test-value"), 0600))
		}
		client := &fakeBrowserClient{}
		report, err := NewService(client).RunScenario(t.Context(), "sample", root, Options{IncludeExecution: true})
		require.NoError(t, err)
		require.Equal(t, 1, report.Summary.Passed)
		require.Nil(t, parametersToProto(client.lastRequest.Parameters).GetBrowserProfile())
	}
}

func TestRunScenarioInstallsIsolationForEveryCaseAndClosesLease(t *testing.T) {
	root := makeExecutionFixture(t, true)
	client := &fakeBrowserClient{result: &ExecuteResult{ExecutionID: "exec-1", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}}
	isolation := &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "lease-1", TestPoolRequests: 1, TestRootWrites: 1}}
	service := NewService(client)

	report, err := service.RunScenario(context.Background(), "sample", root, Options{IsolationLeaseID: "lease-1", IncludeExecution: true, RunID: "run-1", Isolation: isolation})
	require.NoError(t, err)
	require.True(t, isolation.acquired)
	require.True(t, isolation.closed)
	require.Equal(t, "lease-1", client.lastRequest.Parameters.RoutingLeaseID)
	require.Equal(t, 1, report.Summary.Passed)
	require.True(t, report.Isolation.Installed)
	require.Equal(t, int64(1), report.Isolation.TestRootWrites)
}

func TestRunScenarioBindsBrowserRoutesToTheLeasedInstance(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, true)
	file := filepath.Join(root, "bas", "cases", "dashboard.json")
	raw, err := os.ReadFile(file)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(raw, &doc))
	doc["nodes"] = []any{
		map[string]any{"id": "canonical", "action": map[string]any{"type": "ACTION_TYPE_NAVIGATE", "navigate": map[string]any{"scenario": "sample", "scenario_path": "/plan"}}},
		map[string]any{"id": "self", "action": map[string]any{"type": "ACTION_TYPE_NAVIGATE", "navigate": map[string]any{"scenario": "@scenario/self", "scenario_path": "/plan"}}},
		map[string]any{"id": "other", "action": map[string]any{"type": "ACTION_TYPE_NAVIGATE", "navigate": map[string]any{"scenario": "other", "scenario_path": "/status"}}},
		map[string]any{"id": "url", "action": map[string]any{"type": "ACTION_TYPE_NAVIGATE", "navigate": map[string]any{"scenario": "sample", "url": "https://example.test"}}},
	}
	writeFixtureJSON(t, file, doc)
	before, err := os.ReadFile(file)
	require.NoError(t, err)
	client := &fakeBrowserClient{result: &ExecuteResult{ExecutionID: "instance-execution", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}}
	isolation := &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "instance-lease"}}
	report, err := NewService(client).RunScenario(context.Background(), "sample@shadow", root, Options{IsolationLeaseID: "instance-lease", IncludeExecution: true, Isolation: isolation})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Passed)
	require.Equal(t, "sample@shadow", isolation.scenario)
	nodes := client.lastRequest.Definition.GetNodes()
	for i, want := range []string{"sample@shadow", "sample@shadow", "other", "sample"} {
		require.Equal(t, want, nodes[i].GetAction().GetNavigate().GetScenario())
	}
	require.Equal(t, client.validated, client.lastRequest.Definition, "validation and execution must use the same bound definition")
	after, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, before, after, "original registered cases must remain unchanged")
	require.True(t, isolation.closed)
}

func TestRunScenarioRefusesAnInstanceFromAnotherCatalogBeforeEffects(t *testing.T) {
	root := makeExecutionFixture(t, true)
	client := &fakeBrowserClient{}
	isolation := &fakeIsolation{}
	_, err := NewService(client).RunScenario(context.Background(), "other@shadow", root, Options{IncludeExecution: true, Isolation: isolation})
	require.ErrorContains(t, err, "does not match catalog")
	require.False(t, isolation.acquired)
	require.Zero(t, client.validateCalls)
	require.Zero(t, client.executeCalls)
}

func TestRunScenarioRetainsPathOnlyStaticValidation(t *testing.T) {
	root := makeExecutionFixture(t, false)
	report, err := NewService(nil).RunScenario(context.Background(), "", root, Options{})
	require.NoError(t, err)
	require.Equal(t, "sample", report.Scenario)
	require.Equal(t, 1, report.Summary.Selected)
}

func TestRunScenarioRefusesMutatingCaseWhenIsolationInstallFails(t *testing.T) {
	root := makeExecutionFixture(t, true)
	client := &fakeBrowserClient{}
	service := NewService(client)

	report, err := service.RunScenario(context.Background(), "sample", root, Options{IncludeExecution: true, Isolation: &fakeIsolation{acquireErr: os.ErrPermission}})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, client.executeCalls)
	require.Contains(t, report.Isolation.InstallError, "permission")
	require.NotEmpty(t, requireFindingCode(t, report.Findings, validation.CodeExecutionRefused))
}

func TestRunScenarioAbsolutizesRelativeTargetProjectRoot(t *testing.T) {
	root := makeExecutionFixture(t, false)
	cwd, err := os.Getwd()
	require.NoError(t, err)
	relTarget, err := filepath.Rel(cwd, root)
	require.NoError(t, err)
	require.False(t, filepath.IsAbs(relTarget), "relTarget should be relative for this test to be meaningful")

	client := &fakeBrowserClient{
		result: &ExecuteResult{ExecutionID: "exec-1", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED},
	}
	service := NewService(client)

	_, err = service.RunScenario(context.Background(), "sample", relTarget, Options{
		IncludeExecution: true,
	})
	require.NoError(t, err)

	require.Equal(t, 1, client.executeCalls)
	got := client.lastRequest.Parameters.ProjectRoot
	require.True(t, filepath.IsAbs(got), "ProjectRoot must be absolute, got %q", got)
	require.Equal(t, filepath.Join(root, "bas"), got)
}

func TestRunScenarioRefusesMutatingCaseBeforeBrowserWithoutProviderOwnedIsolation(t *testing.T) {
	root := makeExecutionFixture(t, true)
	client := &fakeBrowserClient{}
	service := NewService(client)

	report, err := service.RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
		IsolationLeaseID: "unproven-lease",
	})
	require.NoError(t, err)

	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, client.validateCalls)
	require.Zero(t, client.executeCalls)
	require.Len(t, report.Runs, 1)
	require.True(t, report.Runs[0].Refused)
	require.Contains(t, report.Runs[0].Error, "routed test isolation")
	finding := requireFindingCode(t, report.Findings, validation.CodeExecutionRefused)
	require.Equal(t, "bas/cases/dashboard.json", finding.FilePath)
	require.Contains(t, finding.Description, "routed test isolation")
}

func TestRunScenarioRefusesMutatingCaseMissingSafetyMetadataBeforeBrowser(t *testing.T) {
	root := makeExecutionFixture(t, true)
	writeFixtureJSON(t, filepath.Join(root, "bas", "cases", "dashboard.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Open dashboard",
			"description":    "Opens the dashboard.",
			"execution_mode": "mutating",
			"labels":         map[string]any{"reset": "full"},
		},
		"nodes": []map[string]any{},
	})
	client := &fakeBrowserClient{}
	service := NewService(client)

	report, err := service.RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
		Isolation:        &fakeIsolation{},
	})
	require.NoError(t, err)

	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, client.validateCalls)
	require.Zero(t, client.executeCalls)
	require.Contains(t, report.Runs[0].Error, "requires_confirmation")
}

func TestRunScenarioRefusesDestructiveCaseMissingSafetyMetadataBeforeBrowser(t *testing.T) {
	root := makeExecutionFixture(t, false)
	writeFixtureJSON(t, filepath.Join(root, "bas", "cases", "dashboard.json"), map[string]any{
		"metadata": map[string]any{
			"name":           "Delete dashboard",
			"description":    "Deletes dashboard data.",
			"execution_mode": "destructive",
			"labels":         map[string]any{"reset": "none"},
		},
		"nodes": []map[string]any{},
	})
	client := &fakeBrowserClient{}
	service := NewService(client)

	report, err := service.RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
		Isolation:        &fakeIsolation{},
	})
	require.NoError(t, err)

	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, client.validateCalls)
	require.Zero(t, client.executeCalls)
	require.Contains(t, report.Runs[0].Error, "requires_confirmation")
}

func TestRunScenarioFailedExecutionAddsFinding(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, false)
	client := &fakeBrowserClient{
		result: &ExecuteResult{
			ExecutionID: "exec-failed",
			Status:      basbase.ExecutionStatus_EXECUTION_STATUS_FAILED,
			Error:       "button not found",
		},
	}
	service := NewService(client)

	report, err := service.RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution: true,
	})
	require.NoError(t, err)

	require.Equal(t, 1, report.Summary.Failed)
	require.Len(t, report.Runs, 1)
	require.NotEmpty(t, report.Runs[0].Artifact.Latest)
	require.FileExists(t, report.Runs[0].Artifact.Latest)
	artifact, err := os.ReadFile(report.Runs[0].Artifact.Latest)
	require.NoError(t, err)
	require.Contains(t, string(artifact), "button not found")
	finding := requireFindingCode(t, report.Findings, validation.CodeExecutionFailed)
	require.Equal(t, "bas/cases/dashboard.json", finding.FilePath)
	require.Contains(t, finding.Description, "button not found")
}

func TestRunScenarioRefusesElectronTargetWithoutProvenIsolation(t *testing.T) {
	root := makeExecutionFixture(t, false)
	client := &fakeBrowserClient{}
	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{
		IncludeExecution:  true,
		ElectronTarget:    &ElectronTarget{TargetID: "target-1", CDPEndpoint: "http://127.0.0.1:9222", RendererID: "renderer-1"},
		ValidationContext: &ValidationContext{ContextID: "ctx-1", IsolationLeaseID: "lease-1"},
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, client.executeCalls)
	require.Contains(t, report.Runs[0].Error, "proven routed test isolation")
}

func TestRunScenarioBindsElectronValidationToSelectedAsset(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, false)
	client := &fakeBrowserClient{}
	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IsolationLeaseID: "lease-1",
		IncludeExecution: true,
		Isolation:        &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "lease-1"}},
		ElectronTarget: &ElectronTarget{
			TargetID: "target-1", CDPEndpoint: "http://127.0.0.1:9222", RendererID: "renderer-1",
			ScenarioName: "sample", ArtifactDigest: "sha256:app", ContextID: "ctx-1", CDPTransport: "loopback-authenticated",
		},
		ValidationContext: &ValidationContext{ContextID: "ctx-1", ScenarioName: "sample", ArtifactDigest: "sha256:app", TargetID: "target-1", ProfileID: "normal", IsolationLeaseID: "lease-1"},
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Passed)
	require.NotNil(t, client.lastRequest.Options.ElectronTarget)
	require.Equal(t, report.Runs[0].Asset.ID, client.lastRequest.Options.ValidationContext.WorkflowID)
	require.Equal(t, "lease-1", client.lastRequest.Options.ValidationContext.IsolationLeaseID)
	raw, err := os.ReadFile(report.Runs[0].Artifact.Latest)
	require.NoError(t, err)
	var summary workflows.WorkflowSummary
	require.NoError(t, json.Unmarshal(raw, &summary))
	require.Equal(t, client.lastRequest.Options.ValidationContext, summary.Desktop)
	require.Zero(t, summary.Summary.PassedAssertions, "navigation alone is not an assertion")
	require.NotContains(t, string(raw), "127.0.0.1")
	require.NotContains(t, string(raw), "renderer-1")
}

func TestRunScenarioStopsWhenIsolationHeartbeatFails(t *testing.T) {
	root := makeExecutionFixture(t, true)
	client := &fakeBrowserClient{waitForContext: true, started: make(chan struct{})}
	isolation := &fakeIsolation{
		evidence:   IsolationEvidence{Installed: true, LeaseID: "lease-1"},
		healthDone: make(chan struct{}),
		healthErr:  fmt.Errorf("heartbeat unavailable"),
	}
	close(isolation.healthDone)

	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IsolationLeaseID: "lease-1",
		IncludeExecution: true,
		Isolation:        isolation,
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Refused)
	require.True(t, report.Runs[0].Refused)
	require.Contains(t, report.Runs[0].Error, "heartbeat unavailable")
	require.Contains(t, report.Isolation.HeartbeatError, "heartbeat unavailable")
	require.Contains(t, report.Findings, validation.Finding{
		Code:        validation.CodeExecutionRefused,
		Severity:    validation.SeverityError,
		Title:       "Routed test isolation unavailable",
		Description: "routed test isolation heartbeat failed: heartbeat unavailable",
		Remediation: "Wire database.RoutedDB, test-mode middleware, and devrouting file roots on the target scenario.",
	})
}

func TestRunScenarioCancelsBrowserWhenIsolationHeartbeatFailsDuringExecution(t *testing.T) {
	root := makeExecutionFixture(t, true)
	isolation := &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "lease-1"}, healthDone: make(chan struct{})}
	client := &fakeBrowserClient{
		waitForContext: true,
		cancelled:      make(chan struct{}),
		onExecute: func() {
			isolation.failHealth(fmt.Errorf("heartbeat lost during execution"))
		},
	}

	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IsolationLeaseID: "lease-1",
		IncludeExecution: true,
		Isolation:        isolation,
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Failed)
	require.Contains(t, report.Runs[0].Error, "heartbeat lost during execution")
	select {
	case <-client.cancelled:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("browser execution was not canceled after the isolation heartbeat failed")
	}
}

func fixtureNodes() []map[string]any {
	return []map[string]any{{"id": "open-dashboard", "action": map[string]any{"type": "ACTION_TYPE_NAVIGATE", "navigate": map[string]any{"scenario": "@scenario/self"}}}}
}

func makeExecutionFixture(t *testing.T, mutating bool) string {
	t.Helper()
	if os.Getenv("VROOLI_STORAGE_ROOT") == "" {
		t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	}
	root := filepath.Join(t.TempDir(), "sample")
	metadata := map[string]any{
		"name":           "Open dashboard",
		"description":    "Opens the dashboard.",
		"execution_mode": "observer",
		"labels":         map[string]any{"reset": "none"},
	}
	if mutating {
		metadata["execution_mode"] = "mutating"
		metadata["labels"] = map[string]any{
			"reset":                 "none",
			"requires_confirmation": "true",
			"routed_isolation":      "true",
		}
	}
	writeFixtureJSON(t, filepath.Join(root, "bas", "cases", "dashboard.json"), map[string]any{
		"metadata": metadata,
		"nodes":    fixtureNodes(),
	})
	writeFixtureJSON(t, filepath.Join(root, "requirements", "index.json"), map[string]any{
		"imports": []string{"module.json"},
	})
	writeFixtureJSON(t, filepath.Join(root, "requirements", "module.json"), map[string]any{
		"requirements": []map[string]any{
			{
				"id":         "REQ-DASHBOARD",
				"validation": []map[string]any{{"ref": "bas/cases/dashboard.json"}},
			},
		},
	})
	return root
}

func writeFixtureJSON(t *testing.T, path string, value any) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	data, err := json.MarshalIndent(value, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

type fakeBrowserClient struct {
	validated      *basworkflows.WorkflowDefinitionV2
	validateErr    error
	executeErr     error
	validateCalls  int
	executeCalls   int
	timelineCalls  int
	validate       *ValidationResult
	result         *ExecuteResult
	timeline       *bastimeline.ExecutionTimeline
	lastRequest    ExecuteRequest
	waitForContext bool
	started        chan struct{}
	cancelled      chan struct{}
	onExecute      func()
}

type fakeIsolation struct {
	scenario   string
	evidence   IsolationEvidence
	acquireErr error
	acquired   bool
	closed     bool
	healthDone chan struct{}
	healthErr  error
	healthMu   sync.Mutex
	healthOnce sync.Once
}

func (f *fakeIsolation) Acquire(_ context.Context, scenario, _ string) (IsolationLease, error) {
	f.scenario = scenario
	f.acquired = true
	if f.acquireErr != nil {
		return nil, f.acquireErr
	}
	return f, nil
}

func (f *fakeIsolation) Evidence() IsolationEvidence { return f.evidence }

func (f *fakeIsolation) Close(context.Context) IsolationEvidence {
	f.closed = true
	return f.evidence
}

func (f *fakeIsolation) Done() <-chan struct{} { return f.healthDone }

func (f *fakeIsolation) Err() error {
	f.healthMu.Lock()
	defer f.healthMu.Unlock()
	return f.healthErr
}

func (f *fakeIsolation) failHealth(err error) {
	f.healthMu.Lock()
	f.healthErr = err
	f.healthMu.Unlock()
	f.healthOnce.Do(func() { close(f.healthDone) })
}

func (f *fakeBrowserClient) ValidateResolved(_ context.Context, definition *basworkflows.WorkflowDefinitionV2) (*ValidationResult, error) {
	f.validated = definition
	f.validateCalls++
	if f.validateErr != nil {
		return nil, f.validateErr
	}
	if f.validate != nil {
		return f.validate, nil
	}
	return &ValidationResult{Valid: true}, nil
}

func (f *fakeBrowserClient) ExecuteAdhoc(ctx context.Context, req ExecuteRequest) (*ExecuteResult, error) {
	f.executeCalls++
	f.lastRequest = req
	if f.onExecute != nil {
		f.onExecute()
	}
	if f.executeErr != nil {
		return nil, f.executeErr
	}
	if f.waitForContext {
		if f.started != nil {
			close(f.started)
		}
		select {
		case <-ctx.Done():
			if f.cancelled != nil {
				close(f.cancelled)
			}
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
			return &ExecuteResult{ExecutionID: "exec", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}, nil
		}
	}
	if f.result != nil {
		return f.result, nil
	}
	return &ExecuteResult{ExecutionID: "exec", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}, nil
}

func completedEntry(id, node string, kind basactions.ActionType) *bastimeline.TimelineEntry {
	return &bastimeline.TimelineEntry{
		NodeId: proto.String(node), Action: &basactions.ActionDefinition{Type: kind},
		Context: &basbase.EventContext{Origin: &basbase.EventContext_ExecutionId{ExecutionId: id}, Success: proto.Bool(true)},
	}
}

func (f *fakeBrowserClient) Timeline(_ context.Context, id string) (*bastimeline.ExecutionTimeline, error) {
	f.timelineCalls++
	if f.timeline != nil {
		return f.timeline, nil
	}
	result := &bastimeline.ExecutionTimeline{ExecutionId: id, Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED}
	for _, node := range f.lastRequest.Definition.GetNodes() {
		result.Entries = append(result.Entries, completedEntry(id, node.GetId(), node.GetAction().GetType()))
	}
	return result, nil
}

func fixedClock(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

func requireFindingCode(t *testing.T, findings []validation.Finding, code string) validation.Finding {
	t.Helper()
	for _, finding := range findings {
		if finding.Code == code {
			return finding
		}
	}
	require.Failf(t, "finding not found", "code %s in %+v", code, findings)
	return validation.Finding{}
}

func TestBrowserSelectionRefusesWholeRequestBeforeEffects(t *testing.T) {
	for _, paths := range [][]string{nil, {}, {""}, {"../bas/cases/dashboard.json"}, {"/bas/cases/dashboard.json"}, {"bas/cases/unknown.json"}, {"bas/cases/dashboard.json", "bas/cases/unknown.json"}} {
		t.Run(fmt.Sprintf("%q", paths), func(t *testing.T) {
			storage := t.TempDir()
			t.Setenv("VROOLI_STORAGE_ROOT", storage)
			root := makeExecutionFixture(t, true)
			client := &fakeBrowserClient{}
			isolation := &fakeIsolation{}
			_, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IncludeExecution: true, Isolation: isolation, Selector: AssetSelector{CasesProvided: true, CasePaths: paths}})
			require.Error(t, err)
			require.Zero(t, client.validateCalls)
			require.Zero(t, client.executeCalls)
			require.False(t, isolation.acquired)
			require.False(t, isolation.closed)
			entries, err := os.ReadDir(storage)
			require.NoError(t, err)
			require.Empty(t, entries, "refusal must not publish artifacts")
		})
	}
}

func TestBrowserSelectionExecutesExactCalendarCasesWithOneOwnedLease(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, true)
	raw, err := os.ReadFile(filepath.Join(root, "bas", "cases", "dashboard.json"))
	require.NoError(t, err)
	names := []string{"duplicate-submit-once", "stale-revision-conflict", "uncertain-save-recovery"}
	paths := make([]string, 0, 3)
	for _, name := range names {
		p := "bas/cases/calendar/" + name + ".json"
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, p), raw, 0o644))
		paths = append(paths, p)
	}
	client := &fakeBrowserClient{}
	isolation := &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "provider-lease", TestPoolRequests: 3}}
	selected := append([]string{" ./" + paths[2] + " "}, paths...)
	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IsolationLeaseID: "provider-lease", IncludeExecution: true, Isolation: isolation, Selector: AssetSelector{CasesProvided: true, CasePaths: selected}})
	require.NoError(t, err)
	require.Equal(t, 3, report.Summary.Selected)
	require.Equal(t, 3, client.executeCalls)
	require.True(t, isolation.acquired)
	require.True(t, isolation.closed)
	got := make([]string, 0, 3)
	for _, run := range report.Runs {
		got = append(got, run.Asset.Path)
	}
	require.Equal(t, paths, got)
	require.Equal(t, int64(3), report.Isolation.TestPoolRequests)
}

func TestBrowserSelectionStillRefusesMutatingCasesWithoutLease(t *testing.T) {
	root := makeExecutionFixture(t, true)
	client := &fakeBrowserClient{}
	report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IncludeExecution: true, Selector: AssetSelector{CasesProvided: true, CasePaths: []string{"bas/cases/dashboard.json"}}})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, client.executeCalls)
}

func TestBrowserSelectionPresentEmptySliceDoesNotDefault(t *testing.T) {
	root := makeExecutionFixture(t, false)
	_, err := NewService(&fakeBrowserClient{}).RunScenario(context.Background(), "sample", root, Options{Selector: AssetSelector{CasePaths: []string{}}})
	require.Error(t, err)
}

func TestExecutionRejectsEditedWorkflowAfterValidation(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "bas", "flows", "check.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte(`{"metadata":{"execution_mode":"observer"},"nodes":[{"id":"wait","action":{"type":"ACTION_TYPE_WAIT","wait":{}}}]}`), 0600))
	report, err := (&validation.Engine{}).ValidateScenario(t.Context(), "", root)
	require.NoError(t, err)
	require.Len(t, report.Catalog.Assets, 1)
	asset := report.Catalog.Assets[0]
	_, err = readWorkflowDefinition(root, asset)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(`{"metadata":{"execution_mode":"mutating"},"nodes":[]}`), 0600))
	_, err = readWorkflowDefinition(root, asset)
	require.ErrorContains(t, err, "changed after validation")
	asset.ExecutionMode = ""
	require.Contains(t, refusalReason(asset, false, nil), "known execution mode")
}

func TestRunScenarioRequiresEvidenceForEveryAuthoredAction(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, false)
	nodes := append(fixtureNodes(),
		map[string]any{"id": "wait", "action": map[string]any{"type": "ACTION_TYPE_WAIT", "wait": map[string]any{"duration_ms": 50}}},
		map[string]any{"id": "verify", "action": map[string]any{"type": "ACTION_TYPE_ASSERT", "assert": map[string]any{"selector": "#title", "mode": "ASSERTION_MODE_VISIBLE"}}},
	)
	writeFixtureJSON(t, filepath.Join(root, "bas", "cases", "dashboard.json"), map[string]any{
		"metadata": map[string]any{"name": "Open dashboard", "execution_mode": "observer", "labels": map[string]any{"reset": "none"}},
		"nodes":    nodes,
	})
	for _, test := range []struct {
		name  string
		alter func(*bastimeline.ExecutionTimeline)
	}{
		{"complete", nil},
		{"premature completion", func(t *bastimeline.ExecutionTimeline) { t.Entries = t.Entries[:1] }},
		{"skipped wait", func(t *bastimeline.ExecutionTimeline) { t.Entries = append(t.Entries[:1], t.Entries[2]) }},
		{"no assertion evidence", func(t *bastimeline.ExecutionTimeline) { t.Entries[2].Context.Assertion = nil }},
		{"failed assertion", func(t *bastimeline.ExecutionTimeline) { t.Entries[2].Context.Assertion.Success = false }},
		{"foreign timeline", func(t *bastimeline.ExecutionTimeline) { t.ExecutionId = "another" }},
		{"foreign step", func(t *bastimeline.ExecutionTimeline) {
			t.Entries[1].Context.Origin = &basbase.EventContext_ExecutionId{ExecutionId: "another"}
		}},
		{"wrong action", func(t *bastimeline.ExecutionTimeline) {
			t.Entries[1].Action.Type = basactions.ActionType_ACTION_TYPE_CLICK
		}},
		{"wrong status", func(t *bastimeline.ExecutionTimeline) { t.Status = basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING }},
		{"unexpected suffix", func(t *bastimeline.ExecutionTimeline) { t.Entries = append(t.Entries, t.Entries[0]) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			timeline := &bastimeline.ExecutionTimeline{ExecutionId: "exec", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, Entries: []*bastimeline.TimelineEntry{
				completedEntry("exec", "open-dashboard", basactions.ActionType_ACTION_TYPE_NAVIGATE),
				completedEntry("exec", "wait", basactions.ActionType_ACTION_TYPE_WAIT),
				completedEntry("exec", "verify", basactions.ActionType_ACTION_TYPE_ASSERT),
			}}
			timeline.Entries[2].Context.Assertion = &basbase.AssertionResult{Success: true}
			if test.alter != nil {
				test.alter(timeline)
			}
			client := &fakeBrowserClient{timeline: timeline}
			report, err := NewService(client).RunScenario(context.Background(), "sample", root, Options{IncludeExecution: true, RunID: "proof"})
			require.NoError(t, err)
			require.Len(t, report.Runs, 1)
			run := report.Runs[0]
			require.Equal(t, test.alter == nil, run.Success, run.Error)
			raw, err := os.ReadFile(run.Artifact.Latest)
			require.NoError(t, err)
			var summary workflows.WorkflowSummary
			require.NoError(t, json.Unmarshal(raw, &summary))
			if test.alter == nil {
				require.Equal(t, uint32(1), summary.Summary.PassedAssertions)
			}
			if test.alter != nil {
				require.False(t, run.Artifact.References[0].Redacted, "raw diagnostics cannot be marked redacted")
				require.Equal(t, 1, report.Summary.Failed)
				require.Contains(t, run.Error, "completion evidence is incomplete")
				require.FileExists(t, run.Artifact.Latest)
				require.FileExists(t, run.Artifact.Timeline)
			}
		})
	}
}

func TestMissingResetSeedRefusesBeforeLeaseOrBrowser(t *testing.T) {
	root := makeExecutionFixture(t, true)
	writeFixtureJSON(t, filepath.Join(root, "bas", "cases", "dashboard.json"), map[string]any{
		"metadata": map[string]any{"name": "Unseeded action", "execution_mode": "mutating", "labels": map[string]any{"reset": "full", "requires_confirmation": "true", "routed_isolation": "true"}},
		"nodes":    fixtureNodes(),
	})
	lease := &fakeIsolation{evidence: IsolationEvidence{Installed: true, LeaseID: "should-not-be-installed"}}
	client := &fakeBrowserClient{}
	report, err := NewService(client).RunScenario(t.Context(), "sample", root, Options{IncludeExecution: true, Isolation: lease})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Refused)
	require.Contains(t, report.Runs[0].Error, "seed or fixture")
	require.False(t, lease.acquired)
	require.Zero(t, client.validateCalls)
	require.Zero(t, client.executeCalls)
}

func TestReviewedObserverRefusesCaseChangedDuringSiblingExecution(t *testing.T) {
	root := makeExecutionFixture(t, false)
	paths := []string{"bas/cases/dashboard.json", "bas/cases/next.json"}
	second := filepath.Join(root, paths[1])
	src, err := os.ReadFile(filepath.Join(root, paths[0]))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(second, src, 0600))
	catalog, err := workflows.ScanScenario(root)
	require.NoError(t, err)
	digest, err := workflows.ObserverSelectionDigest(catalog, paths)
	require.NoError(t, err)
	client := &fakeBrowserClient{onExecute: func() {
		require.NoError(t, os.WriteFile(second, append(src, ' '), 0600))
	}}
	report, err := NewService(client).RunScenario(t.Context(), "sample", root, Options{
		IncludeExecution: true,
		Selector:         AssetSelector{CasesProvided: true, CasePaths: paths, ObserverDigest: digest},
	})
	require.NoError(t, err)
	require.Equal(t, 2, report.Summary.Selected)
	require.Equal(t, 1, report.Summary.Passed)
	require.Equal(t, 1, report.Summary.Refused)
	require.Zero(t, report.Summary.Skipped)
	require.Equal(t, 1, client.executeCalls)
	require.Len(t, report.Runs, 2)
	require.Contains(t, report.Runs[1].Error, workflows.ErrSourceChanged.Error())
	require.Empty(t, report.Runs[1].ExecutionID)
}

func TestReviewedObserverDispatchRechecksSourcesAndCannotUseTargetCredentials(t *testing.T) {
	root := makeExecutionFixture(t, false)
	catalog, err := workflows.ScanScenario(root)
	require.NoError(t, err)
	paths := []string{"bas/cases/dashboard.json"}
	digest, err := workflows.ObserverSelectionDigest(catalog, paths)
	require.NoError(t, err)
	client := &fakeBrowserClient{}
	lease := &fakeIsolation{}
	opts := Options{IncludeExecution: true, Selector: AssetSelector{CasesProvided: true, CasePaths: paths, ObserverDigest: digest}, Isolation: lease}
	report, err := NewService(client).RunScenario(t.Context(), "sample", root, opts)
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Passed)
	require.Nil(t, parametersToProto(client.lastRequest.Parameters).GetBrowserProfile())
	require.False(t, lease.acquired)
	opts.Env = map[string]any{"CUSTOM": "forbidden"}
	_, err = NewService(client).RunScenario(t.Context(), "sample", root, opts)
	require.ErrorContains(t, err, "no additional inputs")
	opts.Env = nil
	p := filepath.Join(root, paths[0])
	src, err := os.ReadFile(p)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(p, append(src, ' '), 0600))
	_, err = NewService(client).RunScenario(t.Context(), "sample", root, opts)
	require.ErrorContains(t, err, "changed since review")
	require.NoError(t, os.WriteFile(p, []byte(`{"metadata":{"execution_mode":"mutating","labels":{"routed_isolation":"true","requires_confirmation":"true"}},"nodes":[{"id":"submit","action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#save"}}}]}`), 0600))
	_, err = NewService(client).RunScenario(t.Context(), "sample", root, opts)
	require.ErrorContains(t, err, "not a standalone observer")
	require.False(t, lease.acquired)
	require.Equal(t, 1, client.executeCalls)
}

func TestMissingArtifactStorageCannotProveSuccess(t *testing.T) {
	plainFile := filepath.Join(t.TempDir(), "unavailable")
	require.NoError(t, os.WriteFile(plainFile, nil, 0600))
	t.Setenv("VROOLI_STORAGE_ROOT", plainFile)
	report, err := NewService(&fakeBrowserClient{}).RunScenario(t.Context(), "sample", makeExecutionFixture(t, false), Options{IncludeExecution: true})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.Failed)
	require.Zero(t, report.Summary.Passed)
	require.Equal(t, "failed", report.Runs[0].Status)
	require.Contains(t, report.Runs[0].Error, "artifact storage")
	require.NotContains(t, report.Runs[0].Error, plainFile)
}

func TestExplicitFlowDoesNotAlsoSelectEveryCase(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, true)
	flow := "bas/flows/view.json"
	writeFixtureJSON(t, filepath.Join(root, flow), map[string]any{
		"metadata": map[string]any{"name": "Reviewed flow", "execution_mode": "observer"},
		"nodes":    fixtureNodes(),
	})
	lease := &fakeIsolation{}
	report, err := NewService(&fakeBrowserClient{}).RunScenario(t.Context(), "sample", root, Options{IncludeExecution: true, Isolation: lease, Selector: AssetSelector{FlowPaths: []string{flow}}})
	require.NoError(t, err)
	require.Len(t, report.Runs, 1)
	require.Equal(t, flow, report.Runs[0].Asset.Path)
	require.False(t, lease.acquired)
}

type seededValidation struct {
	fakeIsolation
	output map[string]any
}

func (f *seededValidation) AcquireSeed(_ context.Context, _, _, id string) (SeedLease, error) {
	f.evidence = IsolationEvidence{Installed: true, LeaseID: id}
	return f, nil
}
func (f *seededValidation) InitialParams() map[string]any { return f.output }

func TestSeedOwnedValuesRequiredBeforeBrowserDispatch(t *testing.T) {
	t.Setenv("VROOLI_STORAGE_ROOT", t.TempDir())
	root := makeExecutionFixture(t, true)
	writeFixtureJSON(t, filepath.Join(root, "bas", "cases", "dashboard.json"), map[string]any{
		"metadata": map[string]any{"name": "Seeded dashboard", "execution_mode": "mutating", "labels": map[string]any{"reset": "full", "requires_confirmation": "true", "routed_isolation": "true", "seed": "bas/seeds/seed.go", "seed_keys": "message"}},
		"nodes":    fixtureNodes(),
	})
	require.NoError(t, os.MkdirAll(filepath.Join(root, "bas", "seeds"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "bas", "seeds", "seed.go"), []byte("package main\n"), 0600))
	for _, tc := range []struct {
		name        string
		seed, input map[string]any
		failure     string
	}{
		{"missing", nil, map[string]any{"message": "forged"}, "did not provide required parameter"},
		{"blank", map[string]any{"message": ""}, nil, "did not provide required parameter"},
		{"conflict", map[string]any{"message": "expected"}, map[string]any{"message": "forged"}, "conflicts with seed-owned parameter"},
		{"present", map[string]any{"message": "expected"}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := &seededValidation{output: tc.seed}
			client := &fakeBrowserClient{}
			service := NewService(client)
			service.Seeds = owner
			report, err := service.RunScenario(t.Context(), "sample", root, Options{IncludeExecution: true, RunID: "seed-run", InitialParams: tc.input, Isolation: &fakeIsolation{}})
			require.True(t, owner.closed)
			if tc.failure != "" {
				require.ErrorContains(t, err, tc.failure)
				require.Zero(t, client.executeCalls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, report.Summary.Passed)
			require.Equal(t, "expected", client.lastRequest.Parameters.InitialParams["message"])
		})
	}
}
