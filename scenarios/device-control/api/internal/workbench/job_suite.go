package workbench

import (
	"context"
	"io"
	"net/http"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/workflows"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
)

const (
	validationHealthBudget = 2 * time.Second
	validationAbortBudget  = 3 * time.Second
	// The wait is a caller-bounded long operation; keep the client ceiling at
	// the shared owner execution reservation so it never shortens admission.
	validationOwnerBudget = workflowservice.MaxExecutionReservation
)

type validationOwner struct {
	client   connect.HTTPClient
	selected rpc.SelectedValidationRunServiceClient
	durable  rpc.DurableValidationRunServiceClient
}

// Readiness comes from the same private owner and deployment namespace as
// dispatch. A healthy owner can still refuse a specific selection at admission.
func (v *validationOwner) available(ctx context.Context) bool {
	if v == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, validationHealthBudget)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, localhttp.BaseURL+"/health", nil)
	if err != nil {
		return false
	}
	response, err := v.client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	return err == nil && response.StatusCode == http.StatusOK
}

// Selected observer execution is a private same-instance owner operation.
// Isolated workspaces never fall back to a live service, DNS or TCP.
func localValidationClient() *http.Client {
	return &http.Client{
		Transport:     localhttp.NewTransport(localhttp.ScenarioNamespace("workflow-health"), false),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       validationOwnerBudget,
	}
}

func localValidation() *validationOwner {
	return selectedValidation(localValidationClient())
}

func selectedValidation(client connect.HTTPClient) *validationOwner {
	return &validationOwner{client: client,
		selected: rpc.NewSelectedValidationRunServiceClient(client, localhttp.BaseURL),
		durable:  rpc.NewDurableValidationRunServiceClient(client, localhttp.BaseURL),
	}
}

func (v *validationOwner) run(ctx context.Context, plan jobPlan, key string) (string, jobResult) {
	target := plan.target()
	result := jobResult{Cases: plan.paths, Routes: plan.routes, Target: target}
	bound := func(run *validation.ValidationRun) bool {
		selector := run.GetBrowserCaseSelector()
		return run.GetRunId() != "" && run.GetIdempotencyKey() == key && run.GetScenario() == target &&
			run.GetPath() == plan.root && selector.GetObserverDigest() == plan.digest && slices.Equal(selector.GetCasePaths(), plan.paths)
	}
	// Older owners reject the capability subset. Never retry with the
	// unrestricted start operation, another target or an empty selector.
	started, err := v.selected.StartSelectedValidationRun(ctx, connect.NewRequest(&validation.StartValidationRunRequest{
		Scenario: target, Path: plan.root, IdempotencyKey: key, CapabilitySubset: []string{workflows.ObserverCapability},
		BrowserCaseSelector: &validation.BrowserCaseSelector{CasePaths: plan.paths, ObserverDigest: plan.digest},
	}))
	if err != nil {
		result.Reason = "workflow_health"
		switch connect.CodeOf(err) {
		case connect.CodeFailedPrecondition, connect.CodeInvalidArgument, connect.CodeAlreadyExists:
			result.Reason = "source_changed"
			return "skipped", result
		case connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeUnimplemented:
			return "skipped", result
		default:
			// The caller cannot know whether an interrupted start reserved work.
			return "unconfirmed", result
		}
	}
	if !bound(started.Msg.Run) {
		result.Reason = "owner_mismatch"
		return "unconfirmed", result
	}
	id := started.Msg.Run.GetRunId()
	result.ExecutionID = id
	terminal, err := v.durable.WaitValidationRun(ctx, connect.NewRequest(&validation.WaitValidationRunRequest{RunId: id}))
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), validationAbortBudget)
		defer cancel()
		result.Reason = "interrupted"
		if ctx.Err() != nil {
			result.Reason = "timeout"
		}
		aborted, stopErr := v.durable.AbortValidationRun(cleanup, connect.NewRequest(&validation.AbortValidationRunRequest{
			RunId: id, Reason: "Device Control review deadline elapsed or the request was interrupted",
		}))
		if stopErr == nil && bound(aborted.Msg.Run) && aborted.Msg.Run.GetRunId() == id &&
			aborted.Msg.Run.GetState() == validation.ValidationRunState_VALIDATION_RUN_STATE_CANCELED {
			return "failed", result
		}
		// An abort request alone does not prove execution stopped.
		return "unconfirmed", result
	}
	run := terminal.Msg.Run
	if !bound(run) || run.GetRunId() != id {
		result.Reason = "owner_mismatch"
		return "unconfirmed", result
	}
	verdict := run.GetTerminalResult()
	if run.GetState() != validation.ValidationRunState_VALIDATION_RUN_STATE_SUCCEEDED || verdict.GetScenario() != plan.scenario ||
		verdict.GetStatus() != validation.ValidationStatus_VALIDATION_STATUS_PASSED {
		result.Reason = "suite_failed"
		return "failed", result
	}
	result.Verified = true
	return "passed", result
}
