package scenariohandlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"

	scenario "github.com/vrooli/vrooli/internal/app/scenario"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/shell"
)

type capturedSubprocess struct {
	calls  []shell.Spec
	stdout string
	err    error
	onRun  func(shell.Spec) error
}

func (c *capturedSubprocess) Run(_ struct{}, spec shell.Spec) error {
	c.calls = append(c.calls, spec)
	if c.onRun != nil {
		if err := c.onRun(spec); err != nil {
			return err
		}
	}
	if c.stdout != "" && spec.Stdout != nil {
		_, _ = io.WriteString(spec.Stdout, c.stdout)
	}
	return c.err
}

func newScenarioTestDeps(
	root string,
	globals rootcli.GlobalOptions,
	stdout io.Writer,
	stderr io.Writer,
	capture *capturedSubprocess,
) rootcli.HandlerDeps[struct{}] {
	return rootcli.HandlerDeps[struct{}]{
		Stdout: func(struct{}) io.Writer { return stdout },
		Stderr: func(struct{}) io.Writer { return stderr },
		Root:   func(struct{}) string { return root },
		Globals: func(struct{}) rootcli.GlobalOptions {
			return globals
		},
		OutputFormat: func(struct{}) (cliout.Format, error) { return cliout.FormatHuman, nil },
		LifecycleRunner: func(struct{}) (scenario.PhaseRunner, error) {
			return nil, errors.New("lifecycle runner must not be used by scenario test")
		},
		LocateTestGenieCLI: func(struct{}) (string, error) { return "/bin/test-genie", nil },
		RunSubprocess:      capture.Run,
		CommandEnv:         func(struct{}) []string { return []string{"A=B"} },
	}
}

func TestScenarioTestDelegatesDirectlyToTestGenieExecute(t *testing.T) {
	var stdout, stderr bytes.Buffer
	capture := &capturedSubprocess{}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, &stdout, &stderr, capture)

	if err := TestHandler(deps)(struct{}{}, []string{"plan-manager", "--preset", "comprehensive", "--wait"}); err != nil {
		t.Fatalf("TestHandler returned error: %v", err)
	}
	if len(capture.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(capture.calls))
	}
	call := capture.calls[0]
	if call.Name != "/bin/test-genie" {
		t.Fatalf("name = %q", call.Name)
	}
	wantArgs := []string{"--auto-start", "execute", "plan-manager", "--preset", "comprehensive", "--wait"}
	if !reflect.DeepEqual(call.Args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", call.Args, wantArgs)
	}
	if call.Dir != "/repo" {
		t.Fatalf("dir = %q, want /repo", call.Dir)
	}
	if !reflect.DeepEqual(call.Env, []string{"A=B"}) {
		t.Fatalf("env = %#v", call.Env)
	}
	if call.Stdout != &stdout || call.Stderr != &stderr {
		t.Fatal("subprocess must receive wrapper stdout/stderr for direct passthrough")
	}
}

func TestScenarioTestGlobalJSONForwardsToTestGenie(t *testing.T) {
	capture := &capturedSubprocess{}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{JSON: true}, io.Discard, io.Discard, capture)

	if err := TestHandler(deps)(struct{}{}, []string{"plan-manager", "--wait"}); err != nil {
		t.Fatalf("TestHandler returned error: %v", err)
	}
	wantArgs := []string{"--auto-start", "execute", "plan-manager", "--wait", "--json"}
	if !reflect.DeepEqual(capture.calls[0].Args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", capture.calls[0].Args, wantArgs)
	}
}

func TestScenarioTestDoesNotDuplicateExplicitMachineFormat(t *testing.T) {
	for _, explicit := range []string{"--json", "--jsonl"} {
		capture := &capturedSubprocess{}
		deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{JSON: true}, io.Discard, io.Discard, capture)

		if err := TestHandler(deps)(struct{}{}, []string{"plan-manager", explicit}); err != nil {
			t.Fatalf("TestHandler(%s) returned error: %v", explicit, err)
		}
		wantArgs := []string{"--auto-start", "execute", "plan-manager", explicit}
		if !reflect.DeepEqual(capture.calls[0].Args, wantArgs) {
			t.Fatalf("args = %#v, want %#v", capture.calls[0].Args, wantArgs)
		}
	}
}

func TestScenarioTestDoesNotUseLifecycleRunner(t *testing.T) {
	capture := &capturedSubprocess{}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, io.Discard, io.Discard, capture)

	if err := TestHandler(deps)(struct{}{}, []string{"plan-manager"}); err != nil {
		t.Fatalf("TestHandler returned error: %v", err)
	}
}

func TestScenarioTestCohortInvokesCanonicalExperienceForEachScenario(t *testing.T) {
	var stdout, stderr bytes.Buffer
	capture := &capturedSubprocess{}
	capture.onRun = func(spec shell.Spec) error {
		if len(spec.Args) > 2 && spec.Args[0] == "--auto-start" && spec.Args[1] == "runs" && spec.Args[2] == "show" {
			if len(spec.Args) != 6 || spec.Args[5] != "--json" {
				t.Fatalf("run identity args = %#v", spec.Args)
			}
			target := spec.Args[3]
			_, err := io.WriteString(spec.Stdout, `{"run":{"run_id":"`+spec.Args[4]+`","target":"`+target+`","tree_digest":"td:build-`+target+`"}}`)
			return err
		}
		if len(spec.Args) > 2 && spec.Args[0] == "--auto-start" && spec.Args[1] == "runs" && spec.Args[2] == "store-experience-cohort" {
			if len(spec.Args) != 6 || spec.Args[3] != "--request-json" {
				t.Fatalf("store args = %#v", spec.Args)
			}
			var request struct {
				Scenarios []struct {
					Scenario      string `json:"scenario"`
					RunID         string `json:"runId"`
					BuildIdentity string `json:"buildIdentity"`
					InvokerStatus string `json:"invokerStatus"`
				} `json:"scenarios"`
			}
			if err := json.Unmarshal([]byte(spec.Args[4]), &request); err != nil {
				t.Fatalf("store request JSON: %v", err)
			}
			if len(request.Scenarios) != 3 || request.Scenarios[0].RunID != "run-brand-manager" || request.Scenarios[0].BuildIdentity != "td:build-brand-manager" || request.Scenarios[0].InvokerStatus != "not_evaluated" {
				t.Fatalf("store request did not preserve canonical join data: %+v", request)
			}
			_, err := io.WriteString(spec.Stdout, `{"receipt":{"receiptId":"stored-r1"},"artifact":{"id":"stored-r1"}}`)
			return err
		}
		if !reflect.DeepEqual(spec.Args[3:], []string{"--phases", "experience", "--wait", "--json"}) {
			t.Fatalf("cohort child args = %#v", spec.Args)
		}
		status := map[string]string{"brand-manager": "NOT_EVALUATED", "nutrition-planner": "FAIL", "web-console": "PASS"}[spec.Args[2]]
		_, err := io.WriteString(spec.Stdout, `{"success":true,"verdict":"`+status+`","executionId":"run-`+spec.Args[2]+`","phases":[{"name":"experience","logPath":"coverage/experience.log"}]}`)
		return err
	}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, &stdout, &stderr, capture)
	err := TestHandler(deps)(struct{}{}, []string{"--cohort", "brand-manager,nutrition-planner,web-console"})
	if err == nil {
		t.Fatal("mixed cohort should not pass")
	}
	if len(capture.calls) != 7 {
		t.Fatalf("calls = %d, want three evaluations, three exact run reads and receipt persistence", len(capture.calls))
	}
	var receipt ExperienceCohortReceipt
	if err := json.Unmarshal(stdout.Bytes(), &receipt); err != nil {
		t.Fatalf("receipt JSON: %v", err)
	}
	if receipt.SchemaVersion != 1 || receipt.Status != "failed" || len(receipt.Runs) != 3 {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.Runs[0].Status != "not_evaluated" || receipt.Runs[1].Status != "fail" || receipt.Runs[2].Status != "pass" {
		t.Fatalf("statuses = %+v", receipt.Runs)
	}
	if receipt.Runs[0].RunID != "run-brand-manager" || receipt.Runs[0].BuildID != "td:build-brand-manager" || len(receipt.Runs[0].Evidence) != 1 {
		t.Fatalf("run provenance = %+v", receipt.Runs[0])
	}
	if receipt.PersistenceStatus != "stored" || !json.Valid(receipt.StoredReceipt) {
		t.Fatalf("durable receipt = status %q data %s", receipt.PersistenceStatus, receipt.StoredReceipt)
	}
}

func TestScenarioTestCohortPreservesNotEvaluatedWhenTestGenieExitsNonzero(t *testing.T) {
	var stdout bytes.Buffer
	capture := &capturedSubprocess{}
	capture.onRun = func(spec shell.Spec) error {
		if len(spec.Args) > 2 && spec.Args[0] == "--auto-start" && spec.Args[1] == "runs" && spec.Args[2] == "show" {
			target := spec.Args[3]
			_, err := io.WriteString(spec.Stdout, `{"run":{"run_id":"`+spec.Args[4]+`","target":"`+target+`","tree_digest":"td:build-unavailable"}}`)
			return err
		}
		if len(spec.Args) > 2 && spec.Args[0] == "--auto-start" && spec.Args[1] == "runs" && spec.Args[2] == "store-experience-cohort" {
			var request struct {
				Scenarios []struct {
					InvokerStatus string `json:"invokerStatus"`
				} `json:"scenarios"`
			}
			if err := json.Unmarshal([]byte(spec.Args[4]), &request); err != nil {
				t.Fatalf("store request JSON: %v", err)
			}
			if len(request.Scenarios) != 1 || request.Scenarios[0].InvokerStatus != "not_evaluated" {
				t.Fatalf("persisted invocation status = %+v, want not_evaluated", request.Scenarios)
			}
			_, err := io.WriteString(spec.Stdout, `{"receipt":{"receiptId":"stored-unavailable"},"artifact":{"id":"stored-unavailable"}}`)
			return err
		}
		_, writeErr := io.WriteString(spec.Stdout, `{"success":false,"verdict":"NOT_EVALUATED","executionId":"run-unavailable","metadata":{"buildId":"build-unavailable"},"phases":[{"name":"experience","logPath":"coverage/experience.log"}]}`)
		if writeErr != nil {
			return writeErr
		}
		return errors.New("exit status 1")
	}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, &stdout, io.Discard, capture)
	err := TestHandler(deps)(struct{}{}, []string{"--cohort", "react-component-library"})
	if err == nil {
		t.Fatal("not-evaluated cohort must remain non-passing")
	}
	var receipt ExperienceCohortReceipt
	if err := json.Unmarshal(stdout.Bytes(), &receipt); err != nil {
		t.Fatalf("receipt JSON: %v", err)
	}
	if receipt.Status != "failed" || len(receipt.Runs) != 1 || receipt.Runs[0].Status != "not_evaluated" || receipt.Runs[0].Error != "" {
		t.Fatalf("cohort erased the canonical not-evaluated verdict: %+v", receipt)
	}
	if receipt.PersistenceStatus != "stored" {
		t.Fatalf("receipt persistence = %q (%s)", receipt.PersistenceStatus, receipt.PersistenceError)
	}
}

func TestScenarioTestPreflightsGeneratedOwnersBeforeDelegation(t *testing.T) {
	previous := provisionGeneratedPackagesForTest
	t.Cleanup(func() { provisionGeneratedPackagesForTest = previous })
	called := false
	provisionGeneratedPackagesForTest = func(root, home string, stdout, logWriter io.Writer) error {
		called = true
		if root != "/repo" || home != "/home/operator" {
			t.Fatalf("preflight roots = %q, %q", root, home)
		}
		if stdout == nil || logWriter == nil {
			t.Fatal("preflight must receive diagnostic writers")
		}
		return nil
	}

	capture := &capturedSubprocess{}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, io.Discard, io.Discard, capture)
	deps.HomeDir = func(struct{}) (string, error) { return "/home/operator", nil }

	if err := TestHandler(deps)(struct{}{}, []string{"test-genie"}); err != nil {
		t.Fatalf("TestHandler returned error: %v", err)
	}
	if !called {
		t.Fatal("expected generated-owner preflight before delegation")
	}
}

func TestScenarioTestStopsBeforeDelegationWhenGeneratedOwnerIsStale(t *testing.T) {
	previous := provisionGeneratedPackagesForTest
	t.Cleanup(func() { provisionGeneratedPackagesForTest = previous })
	provisionGeneratedPackagesForTest = func(string, string, io.Writer, io.Writer) error {
		return errors.New("proto.gen_out_of_sync")
	}

	capture := &capturedSubprocess{}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, io.Discard, io.Discard, capture)
	deps.HomeDir = func(struct{}) (string, error) { return "/home/operator", nil }

	if err := TestHandler(deps)(struct{}{}, []string{"test-genie"}); err == nil {
		t.Fatal("expected generated-owner preflight failure")
	}
	if len(capture.calls) != 0 {
		t.Fatal("test-genie must not be launched after a stale generated-owner failure")
	}
}

func TestScenarioTestHelpSkipsGeneratedOwnerPreflight(t *testing.T) {
	for _, helpFlag := range []string{"--help", "-h"} {
		t.Run(helpFlag, func(t *testing.T) {
			previous := provisionGeneratedPackagesForTest
			t.Cleanup(func() { provisionGeneratedPackagesForTest = previous })
			preflightCalled := false
			provisionGeneratedPackagesForTest = func(string, string, io.Writer, io.Writer) error {
				preflightCalled = true
				return nil
			}

			capture := &capturedSubprocess{}
			deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, io.Discard, io.Discard, capture)
			deps.HomeDir = func(struct{}) (string, error) { return "/home/operator", nil }

			if err := TestHandler(deps)(struct{}{}, []string{"command-center", helpFlag}); err != nil {
				t.Fatalf("TestHandler(%s) returned error: %v", helpFlag, err)
			}
			if preflightCalled {
				t.Fatal("generated-owner preflight must not run for help")
			}
			wantArgs := []string{"--auto-start", "execute", "command-center", helpFlag}
			if len(capture.calls) != 1 || !reflect.DeepEqual(capture.calls[0].Args, wantArgs) {
				t.Fatalf("subprocess args = %#v, want %#v", capture.calls, wantArgs)
			}
		})
	}
}

func TestScenarioTestHelpAfterFlagTerminatorRunsPreflight(t *testing.T) {
	previous := provisionGeneratedPackagesForTest
	t.Cleanup(func() { provisionGeneratedPackagesForTest = previous })
	preflightCalled := false
	provisionGeneratedPackagesForTest = func(string, string, io.Writer, io.Writer) error {
		preflightCalled = true
		return nil
	}

	capture := &capturedSubprocess{}
	deps := newScenarioTestDeps("/repo", rootcli.GlobalOptions{}, io.Discard, io.Discard, capture)
	deps.HomeDir = func(struct{}) (string, error) { return "/home/operator", nil }

	if err := TestHandler(deps)(struct{}{}, []string{"command-center", "--", "--help"}); err != nil {
		t.Fatalf("TestHandler returned error: %v", err)
	}
	if !preflightCalled {
		t.Fatal("a help token after the flag terminator is a positional argument, not a help request")
	}
	wantArgs := []string{"--auto-start", "execute", "command-center", "--", "--help"}
	if len(capture.calls) != 1 || !reflect.DeepEqual(capture.calls[0].Args, wantArgs) {
		t.Fatalf("subprocess args = %#v, want %#v", capture.calls, wantArgs)
	}
}
