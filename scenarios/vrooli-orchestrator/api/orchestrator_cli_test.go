package main

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	vroolicli "github.com/vrooli/vrooli-cli-go"
)

type orchestratorCLICall struct {
	args     []string
	env      []string
	deadline time.Time
}

type orchestratorCLIRunner struct {
	calls  []orchestratorCLICall
	output []byte
	err    error
}

type orchestratorProfileStore struct {
	profiles map[string]*Profile
	active   *Profile
}

func (s *orchestratorProfileStore) GetProfile(name string) (*Profile, error) {
	profile, ok := s.profiles[name]
	if !ok {
		return nil, errors.New("profile not found")
	}
	return profile, nil
}

func (s *orchestratorProfileStore) GetActiveProfile() (*Profile, error) {
	return s.active, nil
}

func (s *orchestratorProfileStore) SetActiveProfile(profileID string) error {
	for _, profile := range s.profiles {
		if profile.ID == profileID {
			s.active = profile
			return nil
		}
	}
	return errors.New("profile not found")
}

func (s *orchestratorProfileStore) ClearActiveProfile() error {
	s.active = nil
	return nil
}

var _ vroolicli.Runner = (*orchestratorCLIRunner)(nil)
var _ vroolicli.EnvRunner = (*orchestratorCLIRunner)(nil)

func (r *orchestratorCLIRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.record(ctx, nil, args...)
}

func (r *orchestratorCLIRunner) RunCombined(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.record(ctx, nil, args...)
}

func (r *orchestratorCLIRunner) RunEnv(ctx context.Context, name string, env []string, args ...string) ([]byte, error) {
	return r.record(ctx, env, args...)
}

func (r *orchestratorCLIRunner) RunCombinedEnv(ctx context.Context, name string, env []string, args ...string) ([]byte, error) {
	return r.record(ctx, env, args...)
}

func (r *orchestratorCLIRunner) record(ctx context.Context, env []string, args ...string) ([]byte, error) {
	call := orchestratorCLICall{args: append([]string(nil), args...), env: append([]string(nil), env...)}
	if deadline, ok := ctx.Deadline(); ok {
		call.deadline = deadline
	}
	r.calls = append(r.calls, call)
	if err := ctx.Err(); err != nil {
		return append([]byte(nil), r.output...), err
	}
	return append([]byte(nil), r.output...), r.err
}

func newOrchestratorManagerWithRunner(runner *orchestratorCLIRunner) *OrchestratorManager {
	return &OrchestratorManager{
		logger: &Logger{Logger: log.New(io.Discard, "", 0)},
		cli:    vroolicli.New(vroolicli.WithRunner(runner)),
	}
}

func useIsolatedOrchestratorCLI(manager *OrchestratorManager) {
	manager.cli = vroolicli.New(vroolicli.WithRunner(&orchestratorCLIRunner{output: []byte("test output")}))
}

func TestLifecycleCommandsUseSharedCLIWithProfileEnvironmentAndTimeouts(t *testing.T) {
	runner := &orchestratorCLIRunner{output: []byte("started")}
	manager := newOrchestratorManagerWithRunner(runner)

	checks := []struct {
		name    string
		timeout time.Duration
		args    []string
		invoke  func(context.Context) map[string]interface{}
	}{
		{name: "resource start", timeout: 60 * time.Second, args: []string{"resource", "postgres", "start"}, invoke: func(ctx context.Context) map[string]interface{} { return manager.startResource(ctx, "postgres") }},
		{name: "resource stop", timeout: 30 * time.Second, args: []string{"resource", "postgres", "stop"}, invoke: func(ctx context.Context) map[string]interface{} { return manager.stopResource(ctx, "postgres") }},
		{name: "scenario run alias", timeout: 120 * time.Second, args: []string{"scenario", "run", "api-library"}, invoke: func(ctx context.Context) map[string]interface{} { return manager.startScenario(ctx, "api-library") }},
		{name: "scenario stop", timeout: 60 * time.Second, args: []string{"scenario", "stop", "api-library"}, invoke: func(ctx context.Context) map[string]interface{} { return manager.stopScenario(ctx, "api-library") }},
	}

	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			before := len(runner.calls)
			status := check.invoke(context.Background())
			if status["success"] != true {
				t.Fatalf("status success = %v, want true; status=%v", status["success"], status)
			}
			if status["output"] != "started" {
				t.Fatalf("status output = %v, want started", status["output"])
			}
			if len(runner.calls) != before+1 {
				t.Fatalf("CLI calls = %d, want %d", len(runner.calls)-before, 1)
			}
			call := runner.calls[before]
			if strings.Join(call.args, " ") != strings.Join(check.args, " ") {
				t.Fatalf("CLI args = %v, want %v", call.args, check.args)
			}
			if !containsEnv(call.env, "VROOLI_ORCHESTRATOR_MODE=true") {
				t.Fatalf("orchestrator mode missing from child environment")
			}
			remaining := time.Until(call.deadline)
			if remaining <= check.timeout-2*time.Second || remaining > check.timeout {
				t.Fatalf("CLI deadline remaining = %s, want within 2s of %s", remaining, check.timeout)
			}
		})
	}
}

func TestLifecycleCommandPreservesOutputAndReportsFailure(t *testing.T) {
	runner := &orchestratorCLIRunner{output: []byte("partial output"), err: errors.New("resource failed")}
	manager := newOrchestratorManagerWithRunner(runner)

	status := manager.startResource(context.Background(), "postgres")
	if status["success"] != false {
		t.Fatalf("status success = %v, want false", status["success"])
	}
	if status["output"] != "partial output" {
		t.Fatalf("status output = %v, want partial output", status["output"])
	}
	if status["error"] == nil || !strings.Contains(status["error"].(string), "resource failed") {
		t.Fatalf("status error = %v, want resource failure", status["error"])
	}
}

func TestLifecycleCommandPropagatesCancellation(t *testing.T) {
	runner := &orchestratorCLIRunner{}
	manager := newOrchestratorManagerWithRunner(runner)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	status := manager.stopScenario(ctx, "api-library")
	if status["success"] != false {
		t.Fatalf("status success = %v, want false", status["success"])
	}
	if status["error"] == nil || !strings.Contains(status["error"].(string), context.Canceled.Error()) {
		t.Fatalf("status error = %v, want cancellation", status["error"])
	}
}

func TestDeactivationFailureRetainsProfileAndCanRetry(t *testing.T) {
	active := &Profile{Name: "work", ID: "work-id", Scenarios: []string{"api-library"}, Resources: []string{"postgres"}}
	store := &orchestratorProfileStore{profiles: map[string]*Profile{"work": active}, active: active}
	runner := &orchestratorCLIRunner{output: []byte("partial output"), err: errors.New("stop unavailable")}
	manager := newOrchestratorManagerWithRunner(runner)
	manager.profileManager = store

	failed, err := manager.GetDeactivationResult(context.Background())
	if err != nil {
		t.Fatalf("GetDeactivationResult returned error: %v", err)
	}
	if failed.Success {
		t.Fatal("deactivation succeeded despite scenario stop failure")
	}
	if failed.ScenariosStatus["api-library"].(map[string]interface{})["success"] != false {
		t.Fatalf("scenario failure was not recorded: %+v", failed.ScenariosStatus)
	}
	if len(failed.ResourcesStatus) != 0 {
		t.Fatalf("resources should remain running after scenario stop failure: %+v", failed.ResourcesStatus)
	}
	if store.active != active {
		t.Fatal("active profile was cleared before the failed stop could be retried")
	}
	if len(runner.calls) != 1 || strings.Join(runner.calls[0].args, " ") != "scenario stop api-library" {
		t.Fatalf("calls after failed scenario stop = %+v", runner.calls)
	}

	// The retry uses the retained profile identity; after scenario stop succeeds,
	// resource stop runs and only then is active state cleared.
	runner.err = nil
	retried, err := manager.GetDeactivationResult(context.Background())
	if err != nil {
		t.Fatalf("retry returned error: %v", err)
	}
	if !retried.Success || store.active != nil {
		t.Fatalf("retry did not complete deactivation: result=%+v active=%+v", retried, store.active)
	}
	if retried.ScenariosStatus["api-library"].(map[string]interface{})["success"] != true || retried.ResourcesStatus["postgres"].(map[string]interface{})["success"] != true {
		t.Fatalf("retry omitted owner stop results: scenarios=%+v resources=%+v", retried.ScenariosStatus, retried.ResourcesStatus)
	}
}

func TestActivationAbortsWhenCurrentProfileCannotStop(t *testing.T) {
	active := &Profile{Name: "old", ID: "old-id", Scenarios: []string{"api-library"}}
	target := &Profile{Name: "new", ID: "new-id", Resources: []string{"redis"}}
	store := &orchestratorProfileStore{profiles: map[string]*Profile{"old": active, "new": target}, active: active}
	runner := &orchestratorCLIRunner{output: []byte("partial output"), err: errors.New("stop unavailable")}
	manager := newOrchestratorManagerWithRunner(runner)
	manager.profileManager = store

	result, err := manager.ActivateProfile(context.Background(), "new", nil)
	if err != nil {
		t.Fatalf("activation should return a structured failure: %v", err)
	}
	if result.Success || !strings.Contains(result.Error, "could not deactivate") {
		t.Fatalf("unexpected activation result: %+v", result)
	}
	if store.active != active {
		t.Fatal("failed deactivation replaced the retained active profile")
	}
	if len(runner.calls) != 1 || strings.Join(runner.calls[0].args, " ") != "scenario stop api-library" {
		t.Fatalf("activation started new profile after stop failure: %+v", runner.calls)
	}
}

func containsEnv(env []string, want string) bool {
	for _, entry := range env {
		if entry == want {
			return true
		}
	}
	return false
}
