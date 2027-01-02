package workbench

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
)

type suiteDeadlineProbe struct {
	deadline time.Time
}

func (p *suiteDeadlineProbe) RoundTrip(req *http.Request) (*http.Response, error) {
	p.deadline, _ = req.Context().Deadline()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
}

type suiteProbeOwner struct {
	handler http.Handler
}

func (o suiteProbeOwner) Do(req *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	o.handler.ServeHTTP(recorder, req)
	return recorder.Result(), nil
}

func TestLocalValidationClientIsBounded(t *testing.T) {
	client := localValidationClient()
	require.Equal(t, validationOwnerBudget, client.Timeout)
	require.Equal(t, workflowservice.MaxExecutionReservation, client.Timeout)
	require.NotNil(t, client.Transport)
	require.ErrorIs(t, client.CheckRedirect(&http.Request{}, nil), http.ErrUseLastResponse)

	probe := &suiteDeadlineProbe{}
	client.Transport = probe
	started := time.Now()
	resp, err := client.Post(localhttp.BaseURL+"/probe", "application/json", strings.NewReader("{}"))
	require.NoError(t, err)
	_, err = io.Copy(io.Discard, resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.WithinDuration(t, started.Add(validationOwnerBudget), probe.deadline, 2*time.Second)
}

func TestValidationAvailableUsesHealthBudget(t *testing.T) {
	var deadline time.Time
	owner := selectedValidation(suiteProbeOwner{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		deadline, _ = r.Context().Deadline()
		if r.Method != http.MethodGet || r.URL.Path != "/health" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	})})
	started := time.Now()
	require.True(t, owner.available(context.Background()))
	require.WithinDuration(t, started.Add(validationHealthBudget), deadline, time.Second)
}

type suiteBudgetOwner struct {
	rpc.UnimplementedDurableValidationRunServiceHandler
	rpc.UnimplementedSelectedValidationRunServiceHandler
	started       *validation.ValidationRun
	waitDeadline  time.Time
	abortDeadline time.Time
}

func (o *suiteBudgetOwner) runFor(req *validation.StartValidationRunRequest) *validation.ValidationRun {
	return &validation.ValidationRun{RunId: "owner-1", Scenario: req.Scenario, Path: req.Path, IdempotencyKey: req.IdempotencyKey,
		State: validation.ValidationRunState_VALIDATION_RUN_STATE_RUNNING, BrowserCaseSelector: req.BrowserCaseSelector}
}

func (o *suiteBudgetOwner) StartSelectedValidationRun(_ context.Context, req *connect.Request[validation.StartValidationRunRequest]) (*connect.Response[validation.StartValidationRunResponse], error) {
	o.started = o.runFor(req.Msg)
	return connect.NewResponse(&validation.StartValidationRunResponse{Run: o.started}), nil
}

func (o *suiteBudgetOwner) WaitValidationRun(ctx context.Context, _ *connect.Request[validation.WaitValidationRunRequest]) (*connect.Response[validation.WaitValidationRunResponse], error) {
	o.waitDeadline, _ = ctx.Deadline()
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("wait failed"))
}

func (o *suiteBudgetOwner) AbortValidationRun(ctx context.Context, req *connect.Request[validation.AbortValidationRunRequest]) (*connect.Response[validation.AbortValidationRunResponse], error) {
	o.abortDeadline, _ = ctx.Deadline()
	run := o.runFor(&validation.StartValidationRunRequest{Scenario: o.started.Scenario, Path: o.started.Path,
		IdempotencyKey: o.started.IdempotencyKey, BrowserCaseSelector: o.started.BrowserCaseSelector})
	run.RunId = req.Msg.RunId
	run.State = validation.ValidationRunState_VALIDATION_RUN_STATE_CANCELED
	return connect.NewResponse(&validation.AbortValidationRunResponse{Run: run}), nil
}

func TestValidationRunPreservesCallerWaitAndBoundsAbort(t *testing.T) {
	owner := &suiteBudgetOwner{}
	router := http.NewServeMux()
	router.Handle(rpc.NewDurableValidationRunServiceHandler(owner))
	router.Handle(rpc.NewSelectedValidationRunServiceHandler(owner))
	client := selectedValidation(suiteProbeOwner{handler: router})
	plan := jobPlan{scenario: "fixture", root: "/cases", digest: "digest", paths: []string{"a"}}

	parent, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	started := time.Now()
	status, result := client.run(parent, plan, "key-1")
	require.Equal(t, "failed", status)
	require.Equal(t, "interrupted", result.Reason)
	require.WithinDuration(t, started.Add(20*time.Second), owner.waitDeadline, time.Second)
	require.WithinDuration(t, started.Add(validationAbortBudget), owner.abortDeadline, time.Second)
}
