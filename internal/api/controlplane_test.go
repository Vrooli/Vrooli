package api

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	scenarioapp "github.com/vrooli/vrooli/internal/app/scenario"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/orchestrator"
	"github.com/vrooli/vrooli/internal/process"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"

	"connectrpc.com/connect"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	cliv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1/cliv1connect"
)

func TestScenarioStatusMapsNewerRegistryToActionablePrecondition(t *testing.T) {
	cause := &scenarioruntime.SchemaCompatibilityError{DatabaseVersion: 8, BinaryVersion: 7}
	err := controlPlaneScenarioStatusError(cause)
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("error code = %s, want failed_precondition; error = %v", connect.CodeOf(err), err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("error = %v, want wrapped schema compatibility cause", err)
	}
	for _, fragment := range []string{"schema_version 8", "supported 7", "vrooli develop"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error = %q, want actionable fragment %q", err, fragment)
		}
	}
}

func TestScenarioStatusPreservesManagedBuildIdentityAcrossTypedProjection(t *testing.T) {
	const identity = "sha256:managed-build"
	got := statusSingleMessage(scenarioapp.StatusSingleOutput{
		Scenario: scenarioapp.StatusItemOutput{
			BuildIdentity: identity,
			NextAction:    scenarioapp.NextAction{Kind: scenarioapp.NextActionWait, ReasonCode: scenarioapp.NextActionReasonOperationInProgress, OperationID: "op-starting"},
		},
		Runtime: scenarioapp.InfoRuntimeData{BuildIdentity: identity},
	})
	if got.GetScenario().GetBuildIdentity() != identity {
		t.Fatalf("scenario build_identity = %q, want %q", got.GetScenario().GetBuildIdentity(), identity)
	}
	if got.GetRuntime().GetBuildIdentity() != identity {
		t.Fatalf("runtime build_identity = %q, want %q", got.GetRuntime().GetBuildIdentity(), identity)
	}
	nextAction := got.GetScenario().GetNextAction()
	if nextAction == nil || nextAction.GetKind() != cliv1.ScenarioNextActionKind_SCENARIO_NEXT_ACTION_KIND_WAIT ||
		nextAction.GetReasonCode() != string(scenarioapp.NextActionReasonOperationInProgress) || nextAction.GetOperationId() != "op-starting" {
		t.Fatalf("next_action = %+v, want canonical wait action", nextAction)
	}
}

func TestScenarioLifecycleResponsePreservesStartOperation(t *testing.T) {
	started := time.Date(2026, time.December, 7, 16, 0, 0, 0, time.UTC)
	finished := started.Add(3 * time.Second)
	response := lifecycleResponse([]scenarioapp.LifecycleItemOutput{{
		Name: "demo", Status: "started", Verdict: "healthy",
		Operation: &lifecycle.StartOperationView{
			OperationID: "startop-demo", FenceOperationID: "fence-demo", Scenario: "demo",
			Variant: "live", Operation: "start", Status: "succeeded", Verdict: "healthy",
			CurrentStep: "", DependencyCurrent: "postgres", DependencyIndex: 1, DependencyTotal: 1,
			StartedAt: started, FinishedAt: &finished, ElapsedSeconds: 3,
			Steps: []scenarioruntime.StartOperationStep{{
				Name: "dependencies", Status: "done", StartedAt: started, EndedAt: &finished,
				Evidence: map[string]string{"resource": "postgres", "status": "healthy"},
			}},
			ETAKnown: true, ETASeconds: 5, RecommendedNextCheckSeconds: 0, InitiatorPID: 42,
		},
	}})
	if len(response.GetScenarios()) != 1 {
		t.Fatalf("scenario results = %d, want 1", len(response.GetScenarios()))
	}
	operation := response.GetScenarios()[0].GetOperation()
	if operation == nil {
		t.Fatal("lifecycle operation missing from Connect response")
	}
	if operation.GetOperationId() != "startop-demo" || operation.GetFenceOperationId() != "fence-demo" ||
		operation.GetScenario() != "demo" || operation.GetVariant() != "live" || operation.GetStatus() != "succeeded" {
		t.Fatalf("operation identity = %+v", operation)
	}
	if operation.GetDependencyCurrent() != "postgres" || operation.GetDependencyIndex() != 1 || operation.GetDependencyTotal() != 1 {
		t.Fatalf("dependency progress = %+v", operation)
	}
	if operation.GetStartedAt() != started.Format(time.RFC3339Nano) || operation.GetFinishedAt() != finished.Format(time.RFC3339Nano) ||
		operation.GetElapsedSeconds() != 3 || !operation.GetEtaKnown() || operation.GetEtaSeconds() != 5 || operation.GetInitiatorPid() != 42 {
		t.Fatalf("operation timing = %+v", operation)
	}
	if len(operation.GetSteps()) != 1 || operation.GetSteps()[0].GetEvidence()["resource"] != "postgres" {
		t.Fatalf("operation steps = %+v", operation.GetSteps())
	}
}

func TestScenarioControlPlaneServiceIsMounted(t *testing.T) {
	app := New(ResolveRepoRoot(), t.TempDir())
	server := httptest.NewServer(app.Router())
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)

	list, err := client.ListScenarios(context.Background(), connect.NewRequest(&cliv1.ListScenariosRequest{}))
	if err != nil {
		t.Fatalf("ListScenarios: %v", err)
	}
	if list.Msg.GetObservedAt() == nil || list.Msg.GetObservedAt().AsTime().IsZero() {
		t.Fatalf("ListScenarios observed_at = %v, want producer timestamp", list.Msg.GetObservedAt())
	}
	requests := []struct {
		name string
		call func() error
	}{
		{name: "GetScenarioStatus", call: func() error {
			_, err := client.GetScenarioStatus(context.Background(), connect.NewRequest(&cliv1.GetScenarioStatusRequest{}))
			return err
		}},
		{name: "WaitScenario", call: func() error {
			_, err := client.WaitScenario(context.Background(), connect.NewRequest(&cliv1.WaitScenarioRequest{}))
			return err
		}},
		{name: "GetScenarioDeployReport", call: func() error {
			_, err := client.GetScenarioDeployReport(context.Background(), connect.NewRequest(&cliv1.GetScenarioDeployReportRequest{}))
			return err
		}},
		{name: "GetScenarioFreshness", call: func() error {
			_, err := client.GetScenarioFreshness(context.Background(), connect.NewRequest(&cliv1.GetScenarioFreshnessRequest{}))
			return err
		}},
		{name: "GetScenarioLogs", call: func() error {
			_, err := client.GetScenarioLogs(context.Background(), connect.NewRequest(&cliv1.GetScenarioLogsRequest{}))
			return err
		}},
		{name: "StartScenario", call: func() error {
			_, err := client.StartScenario(context.Background(), connect.NewRequest(&cliv1.StartScenarioRequest{}))
			return err
		}},
		{name: "StopScenario", call: func() error {
			_, err := client.StopScenario(context.Background(), connect.NewRequest(&cliv1.StopScenarioRequest{}))
			return err
		}},
		{name: "RestartScenario", call: func() error {
			_, err := client.RestartScenario(context.Background(), connect.NewRequest(&cliv1.RestartScenarioRequest{}))
			return err
		}},
		{name: "SetupScenario", call: func() error {
			_, err := client.SetupScenario(context.Background(), connect.NewRequest(&cliv1.SetupScenarioRequest{}))
			return err
		}},
	}
	for _, request := range requests {
		t.Run(request.name, func(t *testing.T) {
			err := request.call()
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("error code = %s, want invalid_argument; error = %v", connect.CodeOf(err), err)
			}
		})
	}
}

func TestScenarioControlPlaneLogsEndpointPreservesSnapshotLimitContract(t *testing.T) {
	home := t.TempDir()
	path, err := process.ScenarioLifecycleLogPath(home, "test-scenario")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("x", maxLogSnapshotBytes+2)), 0o600); err != nil {
		t.Fatal(err)
	}

	app := New(ResolveRepoRoot(), home)
	server := httptest.NewServer(app.Router())
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	_, err = client.GetScenarioLogs(context.Background(), connect.NewRequest(&cliv1.GetScenarioLogsRequest{
		Name: "test-scenario", TailLines: 1,
	}))
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("error code = %s, want resource_exhausted; error = %v", connect.CodeOf(err), err)
	}
	if !strings.Contains(err.Error(), "request fewer lines or use scenario logs locally") {
		t.Fatalf("error = %v, missing public recovery guidance", err)
	}
}

func TestScenarioControlPlaneLogsEndpointUsesSharedTailReader(t *testing.T) {
	home := t.TempDir()
	path, err := process.ScenarioLifecycleLogPath(home, "test-scenario")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("first\r\nlast\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := New(ResolveRepoRoot(), home)
	server := httptest.NewServer(app.Router())
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	response, err := client.GetScenarioLogs(context.Background(), connect.NewRequest(&cliv1.GetScenarioLogsRequest{
		Name: "test-scenario", TailLines: 1,
	}))
	if err != nil {
		t.Fatalf("GetScenarioLogs: %v", err)
	}
	if !response.Msg.GetSuccess() || response.Msg.GetScenario() != "test-scenario" || response.Msg.GetTailLines() != 1 {
		t.Fatalf("log response metadata = %+v", response.Msg)
	}
	if response.Msg.GetLogs() != "last" {
		t.Fatalf("logs = %q, want normalized last line", response.Msg.GetLogs())
	}
}

func TestScenarioControlPlaneLogsFallsBackToLatestRetainedRun(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest("alpha"))
	dir, err := process.LifecycleRunLogsDir(home, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"20260101-010000.000000001-111.start.setup.log":     "older run\n",
		"20260102-010000.000000001-111.restart.setup.log":   "latest setup\n",
		"20260102-010000.000000001-111.restart.develop.log": "latest develop\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := New(root, home)
	server := httptest.NewServer(app.Router())
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	response, err := client.GetScenarioLogs(context.Background(), connect.NewRequest(&cliv1.GetScenarioLogsRequest{Name: "alpha", TailLines: 10}))
	if err != nil {
		t.Fatalf("GetScenarioLogs retained fallback: %v", err)
	}
	logs := response.Msg.GetLogs()
	for _, want := range []string{"latest setup", "latest develop"} {
		if !strings.Contains(logs, want) {
			t.Errorf("retained logs %q missing %q", logs, want)
		}
	}
	if strings.Contains(logs, "older run") {
		t.Fatalf("retained logs included an older run: %q", logs)
	}
}

func TestScenarioControlPlaneLogsWithoutAnySourceReturnsNotFound(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	testscenario.WriteScenarioService(t, root, "alpha", testscenario.ScenarioServiceManifest("alpha"))
	app := New(root, home)
	server := httptest.NewServer(app.Router())
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	_, err := client.GetScenarioLogs(context.Background(), connect.NewRequest(&cliv1.GetScenarioLogsRequest{Name: "alpha", TailLines: 10}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("error code = %s, want not_found; error = %v", connect.CodeOf(err), err)
	}
}

// Exercise the wire boundary without starting host processes.
type ceilingScenarioOps struct {
	scenarioapp.ScenarioOperations
	observed      chan context.Context
	awaitDeadline bool
	options       chan lifecycle.StartOptions
}

func (f *ceilingScenarioOps) StartDetailed(_ string, opts lifecycle.StartOptions) (orchestrator.StartResult, error) {
	if f.options != nil {
		f.options <- opts
	}
	if f.observed != nil {
		f.observed <- opts.Context
	}
	if f.awaitDeadline {
		<-opts.Context.Done()
		return orchestrator.StartResult{}, opts.Context.Err()
	}
	return orchestrator.StartResult{}, errors.New("test operation ended")
}

func (f *ceilingScenarioOps) RestartDetailed(name string, opts lifecycle.StartOptions) (orchestrator.StartResult, error) {
	return f.StartDetailed(name, opts)
}

func TestScenarioLifecycleRPCCeiling(t *testing.T) {
	for _, action := range []string{"start", "restart"} {
		for _, seconds := range []int32{-1, 0, 30} {
			t.Run(fmt.Sprintf("%s/%d", action, seconds), func(t *testing.T) {
				ops := &ceilingScenarioOps{observed: make(chan context.Context, 1)}
				_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{lifecycleOperations: ops})
				server := httptest.NewServer(handler)
				defer server.Close()
				client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
				before := time.Now()
				var err error
				if action == "start" {
					_, err = client.StartScenario(context.Background(), connect.NewRequest(&cliv1.StartScenarioRequest{Name: "test", TimeoutSeconds: seconds}))
				} else {
					_, err = client.RestartScenario(context.Background(), connect.NewRequest(&cliv1.RestartScenarioRequest{Name: "test", TimeoutSeconds: seconds}))
				}
				if seconds < 0 {
					if connect.CodeOf(err) != connect.CodeInvalidArgument {
						t.Fatalf("error = %v", err)
					}
					if len(ops.observed) != 0 {
						t.Fatal("invalid timeout started an operation")
					}
					return
				}
				if err == nil {
					t.Fatal("expected operation error")
				}
				select {
				case ctx := <-ops.observed:
					if seconds == 0 {
						if ctx == nil {
							t.Fatal("request context was not propagated")
						}
						if _, ok := ctx.Deadline(); ok {
							t.Fatal("zero ceiling added a deadline")
						}
						return
					}
					deadline, ok := ctx.Deadline()
					if !ok || deadline.Before(before.Add(30*time.Second)) || deadline.After(time.Now().Add(30*time.Second)) {
						t.Fatalf("deadline = %v, present=%v", deadline, ok)
					}
					if ctx.Err() != context.Canceled {
						t.Fatalf("operation context not released: %v", ctx.Err())
					}
				default:
					t.Fatal("operation not called")
				}
			})
		}
	}
}

func TestScenarioLifecycleRPCCeilingExpires(t *testing.T) {
	for _, action := range []string{"start", "restart"} {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			ops := &ceilingScenarioOps{observed: make(chan context.Context, 1), awaitDeadline: true}
			_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{lifecycleOperations: ops})
			server := httptest.NewServer(handler)
			defer server.Close()
			client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var err error
			if action == "start" {
				_, err = client.StartScenario(ctx, connect.NewRequest(&cliv1.StartScenarioRequest{Name: "test", TimeoutSeconds: 1}))
			} else {
				_, err = client.RestartScenario(ctx, connect.NewRequest(&cliv1.RestartScenarioRequest{Name: "test", TimeoutSeconds: 1}))
			}
			if connect.CodeOf(err) != connect.CodeDeadlineExceeded {
				t.Fatalf("error = %v", err)
			}
			if ctx.Err() != nil {
				t.Fatal("client ceiling expired before server operation")
			}
			operationCtx := <-ops.observed
			if operationCtx.Err() != context.DeadlineExceeded {
				t.Fatalf("operation error = %v", operationCtx.Err())
			}
		})
	}
}

func TestScenarioLifecycleRPCCancellationReachesOperation(t *testing.T) {
	for _, action := range []string{"start", "restart"} {
		t.Run(action, func(t *testing.T) {
			ops := &ceilingScenarioOps{observed: make(chan context.Context, 1), awaitDeadline: true}
			_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{lifecycleOperations: ops})
			server := httptest.NewServer(handler)
			defer server.Close()
			client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			finished := make(chan error, 1)
			go func() {
				var err error
				if action == "start" {
					_, err = client.StartScenario(ctx, connect.NewRequest(&cliv1.StartScenarioRequest{Name: "test"}))
				} else {
					_, err = client.RestartScenario(ctx, connect.NewRequest(&cliv1.RestartScenarioRequest{Name: "test"}))
				}
				finished <- err
			}()

			operationCtx := <-ops.observed
			cancel()
			select {
			case err := <-finished:
				if connect.CodeOf(err) != connect.CodeCanceled {
					t.Fatalf("RPC error = %v, want canceled", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("lifecycle RPC did not return after caller cancellation")
			}
			select {
			case <-operationCtx.Done():
			case <-time.After(5 * time.Second):
				t.Fatal("server lifecycle context did not observe caller cancellation")
			}
			if operationCtx.Err() != context.Canceled {
				t.Fatalf("operation context error = %v, want canceled", operationCtx.Err())
			}
		})
	}
}

type cancellationStopRunner struct {
	scenarioapp.PhaseRunner
	observed chan context.Context
}

func (r *cancellationStopRunner) Stop(_ string, opts lifecycle.StopOptions) error {
	r.observed <- opts.Context
	<-opts.Context.Done()
	return opts.Context.Err()
}

func TestScenarioStopRPCCancellationReachesOperation(t *testing.T) {
	runner := &cancellationStopRunner{observed: make(chan context.Context, 1)}
	_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{
		app:         &App{},
		phaseRunner: runner,
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := client.StopScenario(ctx, connect.NewRequest(&cliv1.StopScenarioRequest{Name: "test"}))
		finished <- err
	}()

	operationCtx := <-runner.observed
	cancel()
	select {
	case err := <-finished:
		if connect.CodeOf(err) != connect.CodeCanceled {
			t.Fatalf("RPC error = %v, want canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stop RPC did not return after caller cancellation")
	}
	select {
	case <-operationCtx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("server stop context did not observe caller cancellation")
	}
	if operationCtx.Err() != context.Canceled {
		t.Fatalf("operation context error = %v, want canceled", operationCtx.Err())
	}
}

func TestLogSnapshotBounds(t *testing.T) {
	app := &App{}
	path := filepath.Join(t.TempDir(), "log")
	for _, tc := range []struct {
		name, content, lines, want string
		failure                    error
		wantMessage                string
	}{
		{name: "empty", lines: "1"},
		{name: "crlf", content: "one\r\ntwo\r\n", lines: "1", want: "two"},
		{name: "unterminated", content: "one\ntwo", lines: "1", want: "two"},
		{name: "blank line", content: "one\n\n", lines: "1", want: ""},
		{name: "oversized line", content: strings.Repeat("x", maxLogSnapshotBytes+2), lines: "1", failure: errLogSnapshotTooLarge, wantMessage: "requested log tail exceeds snapshot limits; request fewer lines or use scenario logs locally"},
		{name: "small suffix", content: strings.Repeat("x", maxLogSnapshotBytes+2) + "\nlast\n", lines: "1", want: "last"},
		{name: "incomplete requested prefix", content: strings.Repeat("x", maxLogSnapshotBytes+2) + "\nlast\n", lines: "2", failure: errLogSnapshotTooLarge, wantMessage: "requested log tail exceeds snapshot limits; request fewer lines or use scenario logs locally"},
		{name: "negative", lines: "-1", failure: errLogSnapshotLines},
		{name: "too many", lines: "10001", failure: errLogSnapshotLines},
		{name: "invalid", lines: "many", failure: errLogSnapshotLines},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := app.readTail(path, tc.lines)
			if !errors.Is(err, tc.failure) {
				t.Fatalf("error=%v, want %v", err, tc.failure)
			}
			if tc.wantMessage != "" && (err == nil || err.Error() != tc.wantMessage) {
				t.Fatalf("error message=%v, want %q", err, tc.wantMessage)
			}
			if got != tc.want {
				t.Fatalf("output bytes=%d, want %q", len(got), tc.want)
			}
		})
	}
}

func TestLogSnapshotReadsLargeFileSuffix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Sparse file makes whole-file allocation a regression without costly IO.
	if err := f.Truncate(1 << 30); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("\nlast\n"), (1<<30)-6); err != nil {
		t.Fatal(err)
	}
	got, err := (&App{}).readTail(path, "1")
	if err != nil || got != "last" {
		t.Fatalf("tail=%q, err=%v", got, err)
	}
}

func TestLogRPCRejectsInvalidLimitBeforeLookup(t *testing.T) {
	h := &scenarioControlPlaneHandler{}
	for _, limit := range []int32{-1, 10001} {
		_, err := h.GetScenarioLogs(context.Background(), connect.NewRequest(&cliv1.GetScenarioLogsRequest{Name: "test", TailLines: limit}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("limit=%d err=%v", limit, err)
		}
	}
}

func TestLifecycleRPCForwardsCLIOptions(t *testing.T) {
	for _, action := range []string{"start", "restart"} {
		for _, enabled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", action, enabled), func(t *testing.T) {
				ops := &ceilingScenarioOps{options: make(chan lifecycle.StartOptions, 1)}
				_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{lifecycleOperations: ops})
				server := httptest.NewServer(handler)
				defer server.Close()
				client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
				var err error
				if action == "start" {
					_, err = client.StartScenario(context.Background(), connect.NewRequest(&cliv1.StartScenarioRequest{Name: "fixture", Path: "/tmp/fixture", BestEffort: enabled, CleanStale: enabled, Force: enabled, AcceptCredentialLoss: enabled, DemandManaged: enabled, VariantDependencies: "audio-tools,vrooli-bridge"}))
				} else {
					_, err = client.RestartScenario(context.Background(), connect.NewRequest(&cliv1.RestartScenarioRequest{Name: "fixture", Path: "/tmp/fixture", BestEffort: enabled, CleanStale: enabled, Force: enabled, AcceptCredentialLoss: enabled, DemandManaged: enabled, VariantDependencies: "audio-tools,vrooli-bridge"}))
				}
				if err == nil {
					t.Fatal("expected injected operation error")
				}
				select {
				case opts := <-ops.options:
					if opts.CustomPath != "/tmp/fixture" || opts.BestEffort != enabled || opts.CleanStale != enabled || opts.ForceSetup != enabled || opts.AcceptCredentialLoss != enabled || opts.DemandManaged != enabled {
						t.Fatalf("options not preserved: %+v", opts)
					}
					// The follow list must survive the RPC hop. A remote start
					// that dropped it would resolve the listed dependencies at
					// live and put the operator's real data on screen, which is
					// the one outcome the list exists to prevent.
					if len(opts.VariantDependencies) != 1 || opts.VariantDependencies[0] != "audio-tools,vrooli-bridge" {
						t.Fatalf("variant dependencies not forwarded: %+v", opts.VariantDependencies)
					}
				default:
					t.Fatal("operation not called")
				}
			})
		}
	}
}

type setupPathRunner struct {
	scenarioapp.PhaseRunner
	path string
}

type freshnessRunner struct {
	scenarioapp.PhaseRunner
	name string
}

func (r *freshnessRunner) WaitScenarioContext(_ context.Context, name string, opts lifecycle.WaitOptions) (lifecycle.WaitOutcome, error) {
	r.name = name
	if opts.OperationID != "attempt-1" {
		return lifecycle.WaitOutcome{}, fmt.Errorf("unexpected operation %q", opts.OperationID)
	}
	if opts.Timeout != 17*time.Second {
		return lifecycle.WaitOutcome{}, fmt.Errorf("timeout %s, want 17s", opts.Timeout)
	}
	return lifecycle.WaitOutcome{Scenario: name, Attached: true, Verdict: lifecycle.WaitVerdictTimeout, TimedOut: true, Waited: 17 * time.Second, Operation: &lifecycle.StartOperationView{OperationID: opts.OperationID}}, nil
}

func (r *freshnessRunner) FreshnessReportByName(name, customPath string) (lifecycle.FreshnessReport, error) {
	r.name = name
	if customPath != "" {
		return lifecycle.FreshnessReport{}, fmt.Errorf("unexpected custom path %q", customPath)
	}
	return lifecycle.FreshnessReport{
		Scenario: "fixture",
		Stale:    true,
		Checks: []lifecycle.FreshnessCheckResult{{
			CheckType: "go_module", Target: "api/fixture-api", Stale: true,
			Cause: "content changed", File: "api/handler.go",
		}},
		Dependencies: []lifecycle.FreshnessDependencyPolicy{{Name: "shared", Policy: "rebuild_only"}},
	}, nil
}

func TestScenarioFreshnessRPCUsesLifecycleReport(t *testing.T) {
	runner := &freshnessRunner{}
	_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{phaseRunner: runner})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	response, err := client.GetScenarioFreshness(context.Background(), connect.NewRequest(&cliv1.GetScenarioFreshnessRequest{Name: "fixture"}))
	if err != nil {
		t.Fatalf("GetScenarioFreshness: %v", err)
	}
	if runner.name != "fixture" {
		t.Fatalf("lifecycle freshness requested for %q, want fixture", runner.name)
	}
	if !response.Msg.GetSuccess() || response.Msg.GetScenario() != "fixture" || !response.Msg.GetStale() {
		t.Fatalf("freshness response = %+v", response.Msg)
	}
	if len(response.Msg.GetChecks()) != 1 || response.Msg.GetChecks()[0].GetFile() != "api/handler.go" {
		t.Fatalf("freshness checks = %+v", response.Msg.GetChecks())
	}
	if len(response.Msg.GetDependencies()) != 1 || response.Msg.GetDependencies()[0].GetPolicy() != "rebuild_only" {
		t.Fatalf("freshness dependencies = %+v", response.Msg.GetDependencies())
	}
}

type deployReportFixture struct {
	report lifecycle.DeployReport
	name   string
}

func (f *deployReportFixture) DeployReportByName(_ context.Context, name, customPath string) (lifecycle.DeployReport, error) {
	f.name = name
	if customPath != "" {
		return lifecycle.DeployReport{}, fmt.Errorf("unexpected custom path %q", customPath)
	}
	return f.report, nil
}

func TestScenarioWaitRPCValidatesCeilingAndReturnsTypedTimeout(t *testing.T) {
	runner := &freshnessRunner{}
	_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{phaseRunner: runner})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	for _, seconds := range []int32{0, 91} {
		_, err := client.WaitScenario(context.Background(), connect.NewRequest(&cliv1.WaitScenarioRequest{Name: "fixture", TimeoutSeconds: seconds}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("timeout %d error = %v", seconds, err)
		}
	}
	response, err := client.WaitScenario(context.Background(), connect.NewRequest(&cliv1.WaitScenarioRequest{Name: "fixture", OperationId: "attempt-1", TimeoutSeconds: 17}))
	if err != nil {
		t.Fatalf("WaitScenario: %v", err)
	}
	if runner.name != "fixture" || response.Msg.GetScenario() != "fixture" || response.Msg.GetVerdict() != "timeout" || response.Msg.GetExitCode() != 124 || response.Msg.GetWaitedSeconds() != 17 || response.Msg.GetOperation().GetOperationId() != "attempt-1" {
		t.Fatalf("wait result = %+v, runner target = %q", response.Msg, runner.name)
	}
}

func TestScenarioDeployReportRPCProjectsBoundedPrivacySafeSummary(t *testing.T) {
	fixture := &deployReportFixture{report: lifecycle.DeployReport{
		Scenario: "fixture", Changed: true, SourceRole: "working_tree", CandidateSource: "/secret/root", CaptureID: "private-capture",
		Artifacts: []lifecycle.DeployReportArtifact{{Component: "api", CheckType: "go_module", Baseline: "recorded", Running: "replaced",
			Files:       []lifecycle.DeployReportFile{{Path: "api/main.go", Change: "modified"}, {Path: "../../secret", Change: "added"}},
			KeyChanges:  []lifecycle.DeployReportKeyInput{{Name: "go_version", Recorded: "SECRET_OLD", Current: "SECRET_NEW"}},
			NewSwitches: []lifecycle.DeployReportSwitch{{Name: "FEATURE_GATE", Files: []string{"secret/path"}}},
		}},
	}}
	_, handler := cliv1connect.NewScenarioControlPlaneServiceHandler(&scenarioControlPlaneHandler{deployReporter: fixture})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := cliv1connect.NewScenarioControlPlaneServiceClient(server.Client(), server.URL)
	response, err := client.GetScenarioDeployReport(context.Background(), connect.NewRequest(&cliv1.GetScenarioDeployReportRequest{Name: "fixture"}))
	if err != nil {
		t.Fatalf("GetScenarioDeployReport: %v", err)
	}
	got := response.Msg
	if fixture.name != "fixture" || !got.GetSuccess() || got.GetScenario() != "fixture" || !got.GetChanged() || got.GetSourceRole() != "working_tree" {
		t.Fatalf("report = %+v, called target = %q", got, fixture.name)
	}
	if len(got.GetChangedPaths()) != 1 || got.GetChangedPaths()[0] != "api/main.go" {
		t.Fatalf("changed paths = %v", got.GetChangedPaths())
	}
	if len(got.GetBuildKeyNames()) != 1 || got.GetBuildKeyNames()[0] != "go_version" || len(got.GetEnvironmentSwitchNames()) != 1 || got.GetEnvironmentSwitchNames()[0] != "FEATURE_GATE" {
		t.Fatalf("safe names = keys %v switches %v", got.GetBuildKeyNames(), got.GetEnvironmentSwitchNames())
	}
	for _, raw := range []string{got.String(), fmt.Sprint(got)} {
		for _, secret := range []string{"SECRET_OLD", "SECRET_NEW", "/secret/root", "private-capture", "secret/path"} {
			if strings.Contains(raw, secret) {
				t.Fatalf("private value %q leaked in %s", secret, raw)
			}
		}
	}
}

func TestProjectDeployReportCapsAllCollectionsAndMarksTruncation(t *testing.T) {
	report := lifecycle.DeployReport{Scenario: "fixture", SourceRole: "working_tree"}
	for i := 0; i < maxDeployArtifacts+1; i++ {
		report.Artifacts = append(report.Artifacts, lifecycle.DeployReportArtifact{
			Component: fmt.Sprintf("component-%d", i), CheckType: "go_module", Baseline: "recorded", Running: "current",
			Files:       []lifecycle.DeployReportFile{{Path: fmt.Sprintf("api/file-%d.go", i)}},
			KeyChanges:  []lifecycle.DeployReportKeyInput{{Name: fmt.Sprintf("key-%d", i)}},
			NewSwitches: []lifecycle.DeployReportSwitch{{Name: fmt.Sprintf("switch-%d", i)}},
		})
	}
	for i := maxDeployArtifacts + 1; i < maxDeployItems+2; i++ {
		report.Artifacts[0].Files = append(report.Artifacts[0].Files, lifecycle.DeployReportFile{Path: fmt.Sprintf("api/extra-%d.go", i)})
		report.Artifacts[0].KeyChanges = append(report.Artifacts[0].KeyChanges, lifecycle.DeployReportKeyInput{Name: fmt.Sprintf("key-extra-%d", i)})
		report.Artifacts[0].NewSwitches = append(report.Artifacts[0].NewSwitches, lifecycle.DeployReportSwitch{Name: fmt.Sprintf("switch-extra-%d", i)})
	}
	got := projectDeployReport(report)
	if len(got.GetArtifacts()) != maxDeployArtifacts || len(got.GetChangedPaths()) != maxDeployItems || len(got.GetBuildKeyNames()) != maxDeployItems || len(got.GetEnvironmentSwitchNames()) != maxDeployItems || !got.GetTruncated() {
		t.Fatalf("bounded sizes: artifacts=%d paths=%d keys=%d switches=%d truncated=%v", len(got.GetArtifacts()), len(got.GetChangedPaths()), len(got.GetBuildKeyNames()), len(got.GetEnvironmentSwitchNames()), got.GetTruncated())
	}
}

type blockingContextFreshnessRunner struct {
	*freshnessRunner
	contexts chan context.Context
}

func (r *blockingContextFreshnessRunner) FreshnessReportByNameContext(ctx context.Context, name, customPath string) (lifecycle.FreshnessReport, error) {
	r.contexts <- ctx
	<-ctx.Done()
	return lifecycle.FreshnessReport{}, ctx.Err()
}

func (r *blockingContextFreshnessRunner) FreshnessInputsByNameContext(ctx context.Context, name, customPath string) (lifecycle.FreshnessReport, error) {
	r.contexts <- ctx
	<-ctx.Done()
	return lifecycle.FreshnessReport{}, ctx.Err()
}

func TestScenarioFreshnessRPCCancelsLifecycleWorkWithRequest(t *testing.T) {
	runner := &blockingContextFreshnessRunner{
		freshnessRunner: &freshnessRunner{},
		contexts:        make(chan context.Context, 1),
	}
	handler := &scenarioControlPlaneHandler{phaseRunner: runner}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := handler.GetScenarioFreshness(ctx, connect.NewRequest(&cliv1.GetScenarioFreshnessRequest{Name: "fixture"}))
		done <- err
	}()
	select {
	case got := <-runner.contexts:
		cancel()
		select {
		case <-got.Done():
		case <-time.After(time.Second):
			t.Fatal("lifecycle freshness context did not cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("lifecycle freshness did not start")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected canceled freshness request to return an error")
		}
	case <-time.After(time.Second):
		t.Fatal("freshness request kept running after caller cancellation")
	}
}

func (r *setupPathRunner) RunPhaseDetailed(name, phase string, opts lifecycle.PhaseOptions) (lifecycle.PhaseResult, error) {
	if name != "fixture" || phase != "setup" {
		return lifecycle.PhaseResult{}, fmt.Errorf("unexpected target %s/%s", name, phase)
	}
	r.path = opts.CustomPath
	return lifecycle.PhaseResult{}, errors.New("test setup ended")
}

func TestSetupRPCForwardsPath(t *testing.T) {
	runner := &setupPathRunner{}
	h := &scenarioControlPlaneHandler{phaseRunner: runner}
	_, err := h.SetupScenario(context.Background(), connect.NewRequest(&cliv1.SetupScenarioRequest{Name: "fixture", Path: "/tmp/fixture"}))
	if err == nil || runner.path != "/tmp/fixture" {
		t.Fatalf("path=%q err=%v", runner.path, err)
	}
}

func TestScenarioLogSourceSelectionAndAggregateBound(t *testing.T) {
	home := t.TempDir()
	dir, err := process.ScenarioLogsDir(home, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vrooli.develop.fixture.api.log", "vrooli.develop.fixture.ui.log", "vrooli.develop.fixture.api.log.bak"} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := process.ScenarioLogPaths(home, "fixture", "api", true, false)
	if err != nil || len(paths) != 1 || !strings.HasSuffix(paths[0], "api.log.bak") {
		t.Fatalf("backup paths=%v err=%v", paths, err)
	}
	paths, err = process.ScenarioLogPaths(home, "fixture", "", false, true)
	if err != nil || len(paths) != 2 {
		t.Fatalf("runtime paths=%v err=%v", paths, err)
	}
	out, err := (&App{}).readLogSnapshots(paths, 1)
	if err != nil || !strings.Contains(out, "api.log <==") || !strings.Contains(out, "ui.log <==") {
		t.Fatalf("snapshot=%q err=%v", out, err)
	}
	for _, p := range paths {
		if err = os.WriteFile(p, []byte(strings.Repeat("x", maxLogSnapshotBytes/2)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err = (&App{}).readLogSnapshots(paths, 1); out != "" || !errors.Is(err, errLogSnapshotTooLarge) {
		t.Fatalf("oversized aggregate bytes=%d err=%v", len(out), err)
	}
	if _, err = process.ScenarioLogPaths(home, "fixture", "../api", false, false); !errors.Is(err, process.ErrInvalidLogSelector) {
		t.Fatalf("unsafe step error=%v", err)
	}
	for i := 0; i < 129; i++ {
		if err = os.WriteFile(filepath.Join(dir, fmt.Sprintf("extra-%d.log", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = process.ScenarioLogPaths(home, "fixture", "", false, true); !errors.Is(err, process.ErrLogSelectionLimit) {
		t.Fatalf("file limit error=%v", err)
	}
}
