package resourcehandlers

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/projectstate"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/credentialauthority"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	testscenario "github.com/vrooli/vrooli/internal/scenario/scenariotest"
	"github.com/vrooli/vrooli/internal/securestore"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
	"github.com/vrooli/vrooli/internal/testenv"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"

	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/rootcli/rootclitest"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/resources"
	n8nresource "github.com/vrooli/vrooli/internal/resources/n8n"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/vroolierr"
)

type testContext struct {
	stdout *bytes.Buffer
	stderr *bytes.Buffer
	stdin  io.Reader
}

type mcpTestContext struct {
	testContext
	args []string
}

func (ctx *mcpTestContext) HandleResourceMCP(args []string) error {
	ctx.args = append([]string(nil), args...)
	return nil
}

func TestResourceMCPDelegatesToSharedHandlerBeforeControllerSetup(t *testing.T) {
	ctx := &mcpTestContext{testContext: testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}}
	handler := RootHandler(rootcli.HandlerDeps[*mcpTestContext]{
		Stdout: func(ctx *mcpTestContext) io.Writer { return ctx.stdout },
		ResourceController: func(*mcpTestContext) (*resources.Controller, error) {
			t.Fatal("resource controller must not be created for shared MCP commands")
			return nil, nil
		},
	})
	if err := handler(ctx, []string{"mcp", "status", "--check-updates"}); err != nil {
		t.Fatalf("resource mcp status: %v", err)
	}
	if got := strings.Join(ctx.args, " "); got != "status --check-updates" {
		t.Fatalf("shared handler received args %q", got)
	}
}

func TestN8NWorkflowImportReadsOnlyBoundedStdinBeforeOwnerLookup(t *testing.T) {
	for name, input := range map[string]io.Reader{
		"empty":     bytes.NewReader(nil),
		"too large": bytes.NewReader(bytes.Repeat([]byte("x"), n8nresource.MaxSyntheticWorkflowBytes+1)),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, stdin: input}
			handlers := buildResourceN8NRuntimeHandlers(rootcli.HandlerDeps[testContext]{
				Stdout: func(c testContext) io.Writer { return c.stdout },
				Stdin:  func(c testContext) io.Reader { return c.stdin },
				OutputFormat: func(testContext) (cliout.Format, error) {
					return cliout.FormatHuman, nil
				},
			})
			handler := handlers[string(resourcecli.N8NRuntimeImportWorkflow)]
			if handler == nil {
				t.Fatal("n8n import-workflow handler was not registered")
			}
			args := []string{"--sandbox-id", "5e33a6f0-b1bf-4f5d-9315-95ba60d9e025", "--runtime-id", "n8n:5e33a6f0-b1bf-4f5d-9315-95ba60d9e025", "--operation-id", "f0a7d3e6-2a6b-4f8a-9714-1bb8be3eb1e2"}
			err := handler(ctx, nil, args)
			if err == nil || !strings.Contains(err.Error(), "stdin") && name == "empty" || !strings.Contains(err.Error(), "limit") && name == "too large" {
				t.Fatalf("unexpected stdin boundary error: %v", err)
			}
		})
	}
}

func TestN8NHTTPMockStartReadsOnlyBoundedStdinBeforeOwnerLookup(t *testing.T) {
	for name, input := range map[string]io.Reader{
		"empty":     bytes.NewReader(nil),
		"too large": bytes.NewReader(bytes.Repeat([]byte("x"), n8nresource.MaxSyntheticHTTPMockConfigBytes+1)),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, stdin: input}
			handlers := buildResourceN8NRuntimeHandlers(rootcli.HandlerDeps[testContext]{
				Stdout:       func(c testContext) io.Writer { return c.stdout },
				Stdin:        func(c testContext) io.Reader { return c.stdin },
				OutputFormat: func(testContext) (cliout.Format, error) { return cliout.FormatHuman, nil },
			})
			handler := handlers[string(resourcecli.N8NRuntimeCompanionStartHTTPMock)]
			if handler == nil {
				t.Fatal("HTTP mock companion handler was not registered")
			}
			err := handler(ctx, nil, []string{"--sandbox-id", "5e33a6f0-b1bf-4f5d-9315-95ba60d9e025", "--config-stdin"})
			if err == nil || !strings.Contains(err.Error(), "stdin") && name == "empty" || !strings.Contains(err.Error(), "limit") && name == "too large" {
				t.Fatalf("unexpected HTTP mock stdin boundary error: %v", err)
			}
		})
	}
}

func TestN8NVirtualAPIStartReadsOnlyBoundedStdinBeforeOwnerLookup(t *testing.T) {
	for name, input := range map[string]io.Reader{
		"empty":     bytes.NewReader(nil),
		"too large": bytes.NewReader(bytes.Repeat([]byte("x"), (2<<20)+1)),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, stdin: input}
			handlers := buildResourceN8NRuntimeHandlers(rootcli.HandlerDeps[testContext]{
				Stdout: func(c testContext) io.Writer { return c.stdout }, Stdin: func(c testContext) io.Reader { return c.stdin },
				OutputFormat: func(testContext) (cliout.Format, error) { return cliout.FormatHuman, nil },
			})
			handler := handlers[string(resourcecli.N8NRuntimeVirtualAPIStart)]
			if handler == nil {
				t.Fatal("virtual API start handler was not registered")
			}
			err := handler(ctx, nil, []string{"--sandbox-id", "5e33a6f0-b1bf-4f5d-9315-95ba60d9e025", "--contract-stdin"})
			if err == nil {
				t.Fatal("expected stdin boundary error")
			}
		})
	}
}

func TestN8NHTTPMockRouteHitsHandlerDispatchesToOwnerValidation(t *testing.T) {
	_, file, _, ok := goruntime.Caller(0)
	if !ok {
		t.Fatal("could not locate handler test source")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	handlers := buildResourceN8NRuntimeHandlers(rootcli.HandlerDeps[testContext]{
		Stdout:       func(c testContext) io.Writer { return c.stdout },
		OutputFormat: func(testContext) (cliout.Format, error) { return cliout.FormatJSON, nil },
	})
	handler := handlers[string(resourcecli.N8NRuntimeCompanionRouteHits)]
	if handler == nil {
		t.Fatal("companion-route-hits handler was not registered")
	}
	args := []string{"--sandbox-id", "not-a-uuid", "--companion-runtime-id", "owner-issued", "--json"}
	err := handler(ctx, resources.NewController(root, t.TempDir()), args)
	if err == nil || !strings.Contains(err.Error(), "UUID") {
		t.Fatalf("route-hit handler did not dispatch into owner sandbox validation: %v", err)
	}
	if ctx.stdout.Len() != 0 {
		t.Fatalf("invalid route-hit request wrote a response: %s", ctx.stdout.String())
	}
}

func TestN8NWebhookDispatchReadsOnlyBoundedStdinBeforeOwnerLookup(t *testing.T) {
	for name, input := range map[string]io.Reader{
		"empty":     bytes.NewReader(nil),
		"too large": bytes.NewReader(bytes.Repeat([]byte("x"), n8nresource.MaxSyntheticWebhookEventBytes+1)),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, stdin: input}
			handlers := buildResourceN8NRuntimeHandlers(rootcli.HandlerDeps[testContext]{
				Stdout:       func(c testContext) io.Writer { return c.stdout },
				Stdin:        func(c testContext) io.Reader { return c.stdin },
				OutputFormat: func(testContext) (cliout.Format, error) { return cliout.FormatHuman, nil },
			})
			handler := handlers[string(resourcecli.N8NRuntimeDispatchWebhookEvent)]
			if handler == nil {
				t.Fatal("webhook event handler was not registered")
			}
			err := handler(ctx, nil, []string{"--sandbox-id", "5e33a6f0-b1bf-4f5d-9315-95ba60d9e025", "--runtime-id", "n8n:5e33a6f0-b1bf-4f5d-9315-95ba60d9e025", "--operation-id", "f0a7d3e6-2a6b-4f8a-9714-1bb8be3eb1e2", "--event-stdin"})
			if err == nil || !strings.Contains(err.Error(), "stdin") && name == "empty" || !strings.Contains(err.Error(), "limit") && name == "too large" {
				t.Fatalf("unexpected webhook event stdin boundary error: %v", err)
			}
		})
	}
}

func TestN8NManualExecutionHandlerRejectsCallerWorkflowIDBeforeOwnerLookup(t *testing.T) {
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	handlers := buildResourceN8NRuntimeHandlers(rootcli.HandlerDeps[testContext]{
		Stdout:       func(c testContext) io.Writer { return c.stdout },
		OutputFormat: func(testContext) (cliout.Format, error) { return cliout.FormatJSON, nil },
	})
	handler := handlers[string(resourcecli.N8NRuntimeExecuteManualWorkflow)]
	if handler == nil {
		t.Fatal("execute-manual-workflow handler was not registered")
	}
	args := []string{
		"--sandbox-id", "5e33a6f0-b1bf-4f5d-9315-95ba60d9e025",
		"--runtime-id", "n8n:5e33a6f0-b1bf-4f5d-9315-95ba60d9e025",
		"--operation-id", "f0a7d3e6-2a6b-4f8a-9714-1bb8be3eb1e2",
		"--workflow-id", "arbitrary",
	}
	if err := handler(ctx, nil, args); err == nil || !strings.Contains(err.Error(), "workflow-id") {
		t.Fatalf("handler accepted free-form workflow identity before owner lookup: %v", err)
	}
}

func TestN8NManualExecutionFailureKeepsOnlyAllowlistedDiagnostics(t *testing.T) {
	cause := errors.New("raw engine output private-value-99")
	hash := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name     string
		class    string
		digest   string
		wantHint string
	}{
		{name: "known class and digest", class: "engine-execution-error", digest: hash, wantHint: "failure_class=engine-execution-error diagnostic_sha256=" + hash},
		{name: "unknown class omitted", class: "private-value-99", digest: hash, wantHint: "failure_class=unknown diagnostic_sha256=" + hash},
		{name: "invalid digest omitted", class: "node-api-error", digest: "private-value-99", wantHint: "failure_class=node-api-error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := n8nManualExecutionFailure(n8nresource.ManualWorkflowExecutionReceipt{Status: "failed", FailureClass: tc.class, FailureDiagnosticSHA256: tc.digest}, cause)
			var typed *vroolierr.Error
			if !errors.As(err, &typed) || typed.Code != "n8n_manual_execution_failed" || typed.Category != rootcli.ErrorCategoryRuntime || typed.Message != "synthetic Manual Trigger execution failed" || typed.Hint != tc.wantHint {
				t.Fatalf("failed execution was not translated to the stable content-free error contract: typed=%+v err=%v", typed, err)
			}
			if strings.Contains(err.Error(), "private-value-99") {
				t.Fatalf("raw engine diagnostic escaped the safe envelope: %v", err)
			}
		})
	}
	if got := n8nManualExecutionFailure(n8nresource.ManualWorkflowExecutionReceipt{Status: "completed"}, cause); got != cause {
		t.Fatalf("non-failure receipt should retain the original control flow error: %v", got)
	}
	if got := n8nManualExecutionFailure(n8nresource.ManualWorkflowExecutionReceipt{Status: "failed"}, cause); got != cause {
		t.Fatalf("preflight failure without execution diagnostics should preserve its existing error: %v", got)
	}
}

func TestN8NWorkflowExecutionFailureKeepsOnlyAllowlistedDiagnostics(t *testing.T) {
	cause := errors.New("raw engine output private-value-99")
	digest := strings.Repeat("d", 64)
	err := n8nWorkflowExecutionFailure(n8nresource.WorkflowExecutionReceipt{Status: "failed", FailureClass: "engine-execution-error", FailureDiagnosticSHA256: digest}, cause)
	var typed *vroolierr.Error
	if !errors.As(err, &typed) || typed.Code != "n8n_workflow_execution_failed" || typed.Category != rootcli.ErrorCategoryRuntime || typed.Message != "synthetic workflow execution failed" || typed.Hint != "failure_class=engine-execution-error diagnostic_sha256="+digest {
		t.Fatalf("workflow failure was not translated to the content-free contract: typed=%+v err=%v", typed, err)
	}
	if strings.Contains(err.Error(), "private-value-99") {
		t.Fatalf("raw engine output escaped the safe envelope: %v", err)
	}
	if got := n8nWorkflowExecutionFailure(n8nresource.WorkflowExecutionReceipt{Status: "completed"}, cause); got != cause {
		t.Fatalf("completed receipt should preserve existing control flow error: %v", got)
	}
	if got := n8nWorkflowExecutionFailure(n8nresource.WorkflowExecutionReceipt{Status: "failed", FailureClass: "unknown-private"}, cause); got != cause {
		t.Fatalf("unclassified receipt without digest should preserve original error: %v", got)
	}
}

func TestN8NWorkflowImportFailureKeepsOnlyAllowlistedDiagnostics(t *testing.T) {
	cause := errors.New("raw importer output secret-value")
	digest := strings.Repeat("f", 64)
	err := n8nWorkflowImportFailure(n8nresource.WorkflowImportReceipt{Status: "import-failed", FailureClass: "server-cli-import-error", FailureDiagnosticSHA256: digest}, cause)
	var typed *vroolierr.Error
	if !errors.As(err, &typed) || typed.Code != "n8n_workflow_import_failed" || typed.Category != rootcli.ErrorCategoryRuntime || typed.Message != "synthetic workflow import failed" || typed.Hint != "failure_class=server-cli-import-error diagnostic_sha256="+digest {
		t.Fatalf("workflow import failure was not translated to content-free contract: typed=%+v err=%v", typed, err)
	}
	if strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("raw importer output escaped safe envelope: %v", err)
	}
	if got := n8nWorkflowImportFailure(n8nresource.WorkflowImportReceipt{Status: "imported-inactive"}, cause); got != cause {
		t.Fatalf("success receipt should preserve existing control flow: %v", got)
	}
}

func TestN8NWebhookDispatchFailureKeepsOnlyAllowlistedDiagnostics(t *testing.T) {
	cause := errors.New("raw runtime output private-value-99")
	digest := strings.Repeat("b", 64)
	for _, tc := range []struct {
		name     string
		class    string
		sha      string
		wantHint string
	}{
		{name: "publish class and hash", class: "workflow-publish-error", sha: digest, wantHint: "failure_class=workflow-publish-error diagnostic_sha256=" + digest},
		{name: "dispatch class only", class: "webhook-dispatch-error", wantHint: "failure_class=webhook-dispatch-error"},
		{name: "unknown class with hash", class: "private-value-99", sha: digest, wantHint: "failure_class=unknown diagnostic_sha256=" + digest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			receipt := n8nresource.SyntheticWebhookReceipt{Status: "dispatch-failed", FailureClass: tc.class, FailureDiagnosticSHA256: tc.sha}
			err := n8nWebhookDispatchFailure(receipt, cause)
			var typed *vroolierr.Error
			if !errors.As(err, &typed) || typed.Code != "n8n_webhook_dispatch_failed" || typed.Category != rootcli.ErrorCategoryRuntime || typed.Message != "synthetic Webhook dispatch failed" || typed.Hint != tc.wantHint {
				t.Fatalf("webhook failure was not translated to the stable content-free contract: typed=%+v err=%v", typed, err)
			}
			if strings.Contains(err.Error(), "private-value-99") || strings.Contains(err.Error(), "raw runtime output") {
				t.Fatalf("raw runtime diagnostics escaped the safe envelope: %v", err)
			}
		})
	}
	if got := n8nWebhookDispatchFailure(n8nresource.SyntheticWebhookReceipt{Status: "completed"}, cause); got != cause {
		t.Fatalf("completed receipt should preserve existing control flow: %v", got)
	}
	if got := n8nWebhookDispatchFailure(n8nresource.SyntheticWebhookReceipt{Status: "dispatch-failed"}, cause); got != cause {
		t.Fatalf("preflight failure without owner diagnostics should preserve the original error: %v", got)
	}
}

func TestInspectDataHelpDoesNotRequireControllerOrCredential(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		t.Run(flag, func(t *testing.T) {
			ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
			handler := resourceInspectDataHandler(rootcli.HandlerDeps[testContext]{
				Stdout: func(c testContext) io.Writer { return c.stdout },
			})
			if err := handler(ctx, nil, []string{flag}); err != nil {
				t.Fatalf("help must succeed without loading a manifest or credential: %v", err)
			}
			for _, expected := range []string{"inspect-data", "--git-blob-sha1", "--max-bytes", "--logical-id", "--out"} {
				if !strings.Contains(ctx.stdout.String(), expected) {
					t.Fatalf("help omits %s: %s", expected, ctx.stdout.String())
				}
			}
		})
	}
}

func TestConformance(t *testing.T) {
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	handler := RootHandler(rootcli.HandlerDeps[testContext]{
		Stdout:  func(ctx testContext) io.Writer { return ctx.stdout },
		Stderr:  func(ctx testContext) io.Writer { return ctx.stderr },
		Globals: func(testContext) rootcli.GlobalOptions { return rootcli.GlobalOptions{} },
		OutputFormat: func(testContext) (cliout.Format, error) {
			return cliout.FormatHuman, nil
		},
	})

	rootclitest.AssertHelpWithNoArgs(t, func() error { return handler(ctx, nil) }, ctx.stdout, "vrooli resource")
}

func TestEnforceResourceHostRequirementsSkipsNonMutatingActions(t *testing.T) {
	called := 0
	prev := enforceHostRequirementsFn
	enforceHostRequirementsFn = func(_ vrooliruntime.Options) (hostreqkit.Report, error) {
		called++
		return hostreqkit.Report{}, nil
	}
	t.Cleanup(func() { enforceHostRequirementsFn = prev })

	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{
		Stdout: func(c testContext) io.Writer { return c.stdout },
		Stderr: func(c testContext) io.Writer { return c.stderr },
	}
	controller := &resources.Controller{Root: "/root", Home: "/home"}

	for _, action := range []string{"status", "logs", "stop", "uninstall"} {
		if err := enforceResourceHostRequirements(ctx, deps, controller, "postgres", action); err != nil {
			t.Fatalf("enforceResourceHostRequirements(%s): %v", action, err)
		}
	}
	if called != 0 {
		t.Fatalf("enforce must not fire for non-mutating actions; calls=%d", called)
	}
}

func TestDisableStopsManagedServiceBeforeChangingEnabledState(t *testing.T) {
	var calls []string
	manifest := resources.ResourceManifest{Driver: "managed-service"}
	if err := stopBeforeDisable("fixture-managed", manifest,
		func() error { calls = append(calls, "stop"); return nil },
		func() error { calls = append(calls, "disable"); return nil },
	); err != nil {
		t.Fatalf("disable managed service: %v", err)
	}
	if got := strings.Join(calls, ","); got != "stop,disable" {
		t.Fatalf("managed-service disable order = %q, want stop,disable", got)
	}
}

func TestDisableDoesNotInvokeUnsupportedStopForNonServiceResource(t *testing.T) {
	calls := 0
	manifest := resources.ResourceManifest{Driver: "external-cli"}
	if err := stopBeforeDisable("fixture", manifest,
		func() error { calls++; return nil },
		func() error { calls++; return nil },
	); err != nil {
		t.Fatalf("disable external CLI: %v", err)
	}
	if calls != 1 {
		t.Fatalf("non-service disable invoked %d operations, want only config update", calls)
	}
}

func TestDisableLeavesResourceEnabledWhenStopFails(t *testing.T) {
	stopErr := errors.New("backend did not stop")
	disabled := false
	err := stopBeforeDisable("fixture-managed", resources.ResourceManifest{Driver: "managed-service"},
		func() error { return stopErr },
		func() error { disabled = true; return nil },
	)
	if !errors.Is(err, stopErr) || disabled {
		t.Fatalf("disable after failed stop: err=%v disabled=%t", err, disabled)
	}
}

func TestUninstallDisablesOnlyAfterSuccessfulRemoval(t *testing.T) {
	var calls []string
	err := uninstallThenDisable("openrgb",
		func() error { calls = append(calls, "uninstall"); return nil },
		func() error { calls = append(calls, "disable"); return nil },
	)
	if err != nil {
		t.Fatalf("uninstall then disable: %v", err)
	}
	if got := strings.Join(calls, ","); got != "uninstall,disable" {
		t.Fatalf("operation order = %q, want uninstall,disable", got)
	}

	removeErr := errors.New("uninstall failed")
	disabled := false
	err = uninstallThenDisable("openrgb", func() error { return removeErr }, func() error { disabled = true; return nil })
	if !errors.Is(err, removeErr) || disabled {
		t.Fatalf("failed uninstall changed enabled state: err=%v disabled=%t", err, disabled)
	}
}

func TestEnforceResourceHostRequirementsFiresForMutatingActions(t *testing.T) {
	prev := enforceHostRequirementsFn
	var captured []vrooliruntime.Options
	enforceHostRequirementsFn = func(opts vrooliruntime.Options) (hostreqkit.Report, error) {
		captured = append(captured, opts)
		return hostreqkit.Report{}, nil
	}
	t.Cleanup(func() { enforceHostRequirementsFn = prev })

	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{
		Stdout: func(c testContext) io.Writer { return c.stdout },
		Stderr: func(c testContext) io.Writer { return c.stderr },
	}
	controller := &resources.Controller{Root: "/root", Home: "/home"}

	for _, action := range []string{"install", "start", "restart"} {
		if err := enforceResourceHostRequirements(ctx, deps, controller, "postgres", action); err != nil {
			t.Fatalf("enforceResourceHostRequirements(%s): %v", action, err)
		}
	}
	if len(captured) != 3 {
		t.Fatalf("expected 3 enforce calls, got %d", len(captured))
	}
	for _, opts := range captured {
		if opts.Resources != "postgres" {
			t.Fatalf("Resources = %q, want postgres", opts.Resources)
		}
		if opts.Environment != "development" {
			t.Fatalf("Environment = %q, want development", opts.Environment)
		}
		if opts.Scenarios != "none" {
			t.Fatalf("Scenarios = %q, want none", opts.Scenarios)
		}
		if opts.When != "develop" {
			t.Fatalf("When = %q, want develop", opts.When)
		}
		if opts.Label != "resource:postgres" {
			t.Fatalf("Label = %q, want resource:postgres", opts.Label)
		}
		if !opts.AutoInstall {
			t.Fatal("AutoInstall must be true")
		}
	}
}

func TestEnforceResourceHostRequirementsPropagatesErrors(t *testing.T) {
	prev := enforceHostRequirementsFn
	enforceHostRequirementsFn = func(_ vrooliruntime.Options) (hostreqkit.Report, error) {
		return hostreqkit.Report{}, errors.New("docker missing")
	}
	t.Cleanup(func() { enforceHostRequirementsFn = prev })

	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{
		Stdout: func(c testContext) io.Writer { return c.stdout },
		Stderr: func(c testContext) io.Writer { return c.stderr },
	}
	controller := &resources.Controller{Root: "/root", Home: "/home"}

	err := enforceResourceHostRequirements(ctx, deps, controller, "postgres", "install")
	if err == nil || !strings.Contains(err.Error(), "docker missing") {
		t.Fatalf("expected docker missing error, got %v", err)
	}
}

func TestEnforceResourceHostRequirementsUsesCompletedSetup(t *testing.T) {
	t.Setenv("VROOLI_CLI_ARTIFACT_MODE", "")
	t.Setenv(projectstate.SetupEnvironmentVariable, "")
	prev := enforceHostRequirementsFn
	var captured vrooliruntime.Options
	enforceHostRequirementsFn = func(opts vrooliruntime.Options) (hostreqkit.Report, error) {
		captured = opts
		return hostreqkit.Report{}, nil
	}
	t.Cleanup(func() { enforceHostRequirementsFn = prev })

	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{
		Stdout: func(c testContext) io.Writer { return c.stdout },
		Stderr: func(c testContext) io.Writer { return c.stderr },
	}
	root, home := t.TempDir(), t.TempDir()
	check := func(project, want string) {
		t.Helper()
		controller := resources.NewController(project, home)
		captured = vrooliruntime.Options{}
		if err := enforceResourceHostRequirements(ctx, deps, controller, "postgres", "install"); err != nil {
			t.Fatal(err)
		}
		if captured.Environment != want {
			t.Fatalf("PostgreSQL install used %q, want %q", captured.Environment, want)
		}
	}
	check(root, "development")
	if err := projectstate.MarkBootstrapComplete(home, root, "production"); err != nil {
		t.Fatal(err)
	}
	check(root, "production")
	check(t.TempDir(), "development")
	t.Setenv(projectstate.SetupEnvironmentVariable, "minimal")
	check(root, "minimal")
}

func TestEnforceResourceHostRequirementsUsesProductionForCLIArtifact(t *testing.T) {
	t.Setenv("VROOLI_CLI_ARTIFACT_MODE", "1")
	prev := enforceHostRequirementsFn
	var captured vrooliruntime.Options
	enforceHostRequirementsFn = func(opts vrooliruntime.Options) (hostreqkit.Report, error) {
		captured = opts
		return hostreqkit.Report{}, nil
	}
	t.Cleanup(func() { enforceHostRequirementsFn = prev })

	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{
		Stdout: func(c testContext) io.Writer { return c.stdout },
		Stderr: func(c testContext) io.Writer { return c.stderr },
	}
	controller := &resources.Controller{Root: "/root", Home: "/home", Environment: "development"}

	if err := enforceResourceHostRequirements(ctx, deps, controller, "postgres", "start"); err != nil {
		t.Fatalf("enforceResourceHostRequirements: %v", err)
	}
	if captured.Environment != "production" {
		t.Fatalf("Environment = %q, want production", captured.Environment)
	}
}

func TestSingleResourceLifecyclePrecancelHasNoSideEffects(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	sideEffects := 0
	deps := rootcli.HandlerDeps[testContext]{Stdout: func(c testContext) io.Writer { return c.stdout }, Stderr: func(c testContext) io.Writer { return c.stderr }, OperationContext: func(testContext) context.Context { return parent }, EnsureCLI: func(testContext, string) error { sideEffects++; return errors.New("unexpected CLI installation") }}
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	err := singleResourceControlHandler(deps, "restart")(ctx, resources.NewController(t.TempDir(), t.TempDir()), []string{"fixture"})
	if !errors.Is(err, context.Canceled) || sideEffects != 0 {
		t.Fatalf("cancelled lifecycle performed work: sideEffects=%d err=%v", sideEffects, err)
	}
}

func TestSingleResourceLifecycleCancelsActualNativeDriverProbe(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, "probe-entered")
	binary := filepath.Join(root, "fake-cli")
	t.Setenv("VROOLI_CANCEL_TEST_PROBE", marker)
	installMarker := filepath.Join(root, "unexpected-install")
	t.Setenv("VROOLI_CANCEL_TEST_INSTALL", installMarker)
	if err := os.WriteFile(binary, []byte(shelltest.BashShebang()+"if [ \"$1\" = install ]; then printf unexpected > \"$VROOLI_CANCEL_TEST_INSTALL\"; exit 0; fi\nprintf entered > \"$VROOLI_CANCEL_TEST_PROBE\"\nexec sleep 2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	testscenario.WriteProjectResourceConfig(t, root, "cancel-fixture", true)
	testresource.WriteResourceManifest(t, root, "cancel-fixture", testresource.ResourceManifest("cancel-fixture", testresource.WithResourceDriver("external-cli"), testresource.WithResourceBinary(binary), testresource.WithResourceVersionArgs("--version"), testresource.WithResourceInstall(manifestpkg.ResourceInstall{Command: []string{binary, "install"}})))
	previous := enforceHostRequirementsFn
	enforceHostRequirementsFn = func(vrooliruntime.Options) (hostreqkit.Report, error) { return hostreqkit.Report{}, nil }
	t.Cleanup(func() { enforceHostRequirementsFn = previous })
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{Stdout: func(c testContext) io.Writer { return c.stdout }, Stderr: func(c testContext) io.Writer { return c.stderr }, OperationContext: func(testContext) context.Context { return parent }}
	done := make(chan error, 1)
	go func() {
		done <- singleResourceControlHandler(deps, "restart")(ctx, resources.NewController(root, t.TempDir()), []string{"cancel-fixture"})
	}()
	entered := time.NewTicker(time.Millisecond)
	defer entered.Stop()
	deadline := time.After(time.Second)
wait:
	for {
		select {
		case <-entered.C:
			if _, err := os.Stat(marker); err == nil {
				break wait
			}
		case err := <-done:
			t.Fatalf("driver did not enter fake probe: %v", err)
		case <-deadline:
			t.Fatal("fake probe did not start")
		}
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("actual handler/driver lost cancellation: %v", err)
		}
	case <-time.After(time.Millisecond * 500):
		err := <-done
		t.Fatalf("driver probe ignored cancellation: %v", err)
	}
	if _, err := os.Stat(installMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled probe fell through to install: %v", err)
	}
}

// Reading has to work when nothing can be built.
func TestReadingAResourceBuildsNothing(t *testing.T) {
	root := t.TempDir()
	binary := filepath.Join(root, "fake-cli")
	if err := os.WriteFile(binary, []byte(shelltest.BashShebang()+"echo fine\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	testscenario.WriteProjectResourceConfig(t, root, "fixture", true)
	testresource.WriteResourceManifest(t, root, "fixture", testresource.ResourceManifest("fixture", testresource.WithResourceDriver("external-cli"), testresource.WithResourceBinary(binary), testresource.WithResourceVersionArgs("--version")))
	asked := errors.New("a build was asked for")
	deps := rootcli.HandlerDeps[testContext]{
		Stdout:       func(c testContext) io.Writer { return c.stdout },
		Stderr:       func(c testContext) io.Writer { return c.stderr },
		OutputFormat: func(testContext) (cliout.Format, error) { return cliout.FormatJSON, nil },
		EnsureCLI:    func(testContext, string) error { return asked },
	}
	handlers := buildResourceCommandHandlers(deps)
	for _, command := range []resourcecli.CommandID{resourcecli.CommandStatus, resourcecli.CommandInfo, resourcecli.CommandLogs} {
		ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
		err := handlers[string(command)](ctx, resources.NewController(root, t.TempDir()), []string{"fixture"})
		if errors.Is(err, asked) || command != resourcecli.CommandLogs && (err != nil || !strings.Contains(ctx.stdout.String(), "fixture")) {
			t.Errorf("%v: %v, %s", command, err, ctx.stdout)
		}
	}
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	if err := handlers[string(resourcecli.CommandStart)](ctx, resources.NewController(root, t.TempDir()), []string{"fixture"}); !errors.Is(err, asked) {
		t.Errorf("a start needs the command: %v", err)
	}
}

func TestInspectDataActualHandlerRejectsInvalidArgumentsWithoutController(t *testing.T) {
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{Stdout: func(c testContext) io.Writer { return c.stdout }}
	handler := buildResourceAcquisitionCommandHandlers(deps)["inspect-data"]
	if handler == nil {
		t.Fatal("inspect-data not registered")
	}
	for _, args := range [][]string{{}, {"fixture"}, {"fixture", "--url", "https://example.test/data"}, {"fixture", "--bogus"}} {
		if err := handler(ctx, nil, args); err == nil {
			t.Fatalf("invalid args accepted %q", args)
		}
	}
}

func TestInspectDataActualHandlerPublishesVerifiedMetadataAndJSONReceipt(t *testing.T) {
	root := t.TempDir()
	manifest := testresource.ResourceManifest("inspect-fixture", testresource.WithResourceDriver("managed-service"))
	manifest.Credentials = manifestpkg.ResourceCredentials{Descriptors: []manifestpkg.CredentialDescriptor{{LogicalID: "vrooli/inspect-fixture", Field: "token"}}}
	testresource.WriteResourceManifest(t, root, manifest.Name, manifest)
	authority, err := credentialauthority.NewAuthority(testenv.NewCredentialStore(securestore.ErrNotFound))
	if err != nil {
		t.Fatal(err)
	}
	if err = authority.Put("vrooli/inspect-fixture", "token", "handler-private-token"); err != nil {
		t.Fatal(err)
	}
	oldAuthority := credentialauthority.DefaultAuthority
	credentialauthority.DefaultAuthority = func() (*credentialauthority.Authority, error) { return authority, nil }
	t.Cleanup(func() { credentialauthority.DefaultAuthority = oldAuthority })
	body := []byte(`{"valid":true}`)
	git := fmt.Sprintf("%x", sha1.Sum(append([]byte(fmt.Sprintf("blob %d%c", len(body), 0)), body...)))
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer handler-private-token" {
			t.Error("missing auth")
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	manifest.ManagedService.DataArtifacts = []resourcedeployment.ManagedServiceDataArtifact{{Name: "config", Path: "config.json", Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{URL: srv.URL, Auth: &binaryfetch.AcquisitionAuth{Scheme: "bearer", LogicalID: "vrooli/inspect-fixture", Field: "token"}}}}}}
	testresource.WriteResourceManifest(t, root, manifest.Name, manifest)

	oldClient := binaryfetch.HTTPClient
	binaryfetch.HTTPClient = srv.Client()
	t.Cleanup(func() { binaryfetch.HTTPClient = oldClient })
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{Stdout: func(c testContext) io.Writer { return c.stdout }}
	out := filepath.Join(t.TempDir(), "config.json")
	err = buildResourceAcquisitionCommandHandlers(deps)["inspect-data"](ctx, resources.NewController(root, t.TempDir()), []string{manifest.Name, "--url", srv.URL, "--git-blob-sha1", git, "--max-bytes", "1024", "--out", out, "--logical-id", "vrooli/inspect-fixture", "--field", "token"})
	if err != nil {
		t.Fatal(err)
	}
	var receipt binaryfetch.DataInspectionReceipt
	if err = json.Unmarshal(ctx.stdout.Bytes(), &receipt); err != nil || receipt.Bytes != int64(len(body)) || receipt.SHA256 != fmt.Sprintf("%x", sha256.Sum256(body)) {
		t.Fatalf("wrong receipt %+v %v", receipt, err)
	}
	if strings.Contains(ctx.stdout.String()+ctx.stderr.String(), "handler-private-token") {
		t.Fatal("secret in output")
	}
	got, err := os.ReadFile(out)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatal("wrong published data", err)
	}
}

func TestNoReclaimStartRefusesBeforeDriverAndDoesNotLeakPolicy(t *testing.T) {
	t.Setenv("VROOLI_CAPACITY_ENFORCE", "off")
	root := t.TempDir()
	binary := filepath.Join(root, "fake-cli")
	marker := filepath.Join(root, "started")
	t.Setenv("VROOLI_ADMISSION_TEST_MARKER", marker)
	if err := os.WriteFile(binary, []byte(shelltest.BashShebang()+`printf entered > "$VROOLI_ADMISSION_TEST_MARKER"
`), 0o700); err != nil {
		t.Fatal(err)
	}
	testscenario.WriteProjectResourceConfig(t, root, "admission-fixture", true)
	testresource.WriteResourceManifest(t, root, "admission-fixture", testresource.ResourceManifest("admission-fixture", testresource.WithResourceDriver("external-cli"), testresource.WithResourceBinary(binary), testresource.WithResourceVersionArgs("--version")))
	previous := enforceHostRequirementsFn
	enforceHostRequirementsFn = func(vrooliruntime.Options) (hostreqkit.Report, error) { return hostreqkit.Report{}, nil }
	t.Cleanup(func() { enforceHostRequirementsFn = previous })
	ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	deps := rootcli.HandlerDeps[testContext]{Stdout: func(c testContext) io.Writer { return c.stdout }, Stderr: func(c testContext) io.Writer { return c.stderr }}
	controller := resources.NewController(root, t.TempDir())
	err := singleResourceControlHandler(deps, "start")(ctx, controller, []string{"admission-fixture", "--no-reclaim"})
	if err == nil || !strings.Contains(err.Error(), "no-reclaim") {
		t.Fatalf("strict startup lost admission policy: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("refused startup invoked driver: %v", err)
	}
	if controller.NoReclaim {
		t.Fatal("request policy escaped into shared controller")
	}
	if err := singleResourceControlHandler(deps, "start")(ctx, controller, []string{"admission-fixture"}); err != nil {
		t.Fatalf("ordinary advisory start failed: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("ordinary start never invoked driver: %v", err)
	}
}

func TestResourceStartHelpHasNoLifecycleSideEffects(t *testing.T) {
	for _, flag := range []string{"--help", "-h"} {
		ctx := testContext{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
		calls := 0
		deps := rootcli.HandlerDeps[testContext]{Stdout: func(c testContext) io.Writer { return c.stdout }, EnsureCLI: func(testContext, string) error { calls++; return errors.New("unexpected install") }}
		err := singleResourceControlHandler(deps, "start")(ctx, nil, []string{flag})
		if err != nil || calls != 0 || !strings.Contains(ctx.stdout.String(), "--no-reclaim") {
			t.Fatalf("help needs a controller or loses required admission option: err=%v calls=%d output=%s", err, calls, ctx.stdout)
		}
	}
}
