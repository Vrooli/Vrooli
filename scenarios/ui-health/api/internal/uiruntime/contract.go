// Package uiruntime is UI Health's browser runtime/render check group. It
// drives the target UI inside a host iframe through Device Control's
// workflow engine and verifies the @vrooli/iframe-bridge handshake.
//
// It uses Device Control's WorkflowsService.ExecuteAdhocWorkflow (not CaptureService — that
// rejects the about:blank host shell) with a thin timeline reader: the handshake
// assert + render screenshot ride in the RPC ExecutionTimeline; console/network
// are best-effort. Everything degrades gracefully — an unreachable Device Control or UI
// yields skipped findings, never a hard failure.
package uiruntime

import (
	"context"
	"errors"

	"ui-health/internal/codefacts"
	"ui-health/internal/services/manifestvalidation"
)

const testBrowserUnavailableEndpoint = "http://127.0.0.1:1"

type browserUnavailableEndpointContextKey struct{}

// WithTestBrowserUnavailableEndpoint recognizes the test-only unavailable
// marker. No request is sent to the marker or the running browser owner.
func WithTestBrowserUnavailableEndpoint(ctx context.Context, endpoint string) (context.Context, error) {
	if endpoint != testBrowserUnavailableEndpoint {
		return nil, errors.New("test-only Device Control endpoint must be exactly http://127.0.0.1:1")
	}
	return context.WithValue(ctx, browserUnavailableEndpointContextKey{}, endpoint), nil
}

func testBrowserUnavailableEndpointFromContext(ctx context.Context) string {
	endpoint, _ := ctx.Value(browserUnavailableEndpointContextKey{}).(string)
	return endpoint
}

// Input is what the validation handler hands the runtime group. It carries the
// already-resolved Code Facts so the group need not re-query.
type Input struct {
	Scenario    string
	ScenarioDir string
	Facts       codefacts.Facts
}

// Checker runs the runtime/render group and returns findings to fold into the
// single ui-health report. Check never returns an error: infrastructure absence
// (Device Control down, UI not resolvable) is reported as skipped findings.
type Checker interface {
	Check(ctx context.Context, in Input) []manifestvalidation.Finding
}
