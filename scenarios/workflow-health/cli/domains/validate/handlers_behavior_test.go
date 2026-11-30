package validate

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
)

type validationScenarioClient struct {
	validationconnect.ScenarioValidationServiceClient
	request     *scenariovalidationv1.ValidateScenarioRequest
	response    *scenariovalidationv1.ValidateScenarioResponse
	nilResponse bool
	err         error
}

func (c *validationScenarioClient) ValidateScenario(_ context.Context, req *connect.Request[scenariovalidationv1.ValidateScenarioRequest]) (*connect.Response[scenariovalidationv1.ValidateScenarioResponse], error) {
	c.request = req.Msg
	if c.nilResponse {
		return nil, nil
	}
	if c.response == nil {
		c.response = &scenariovalidationv1.ValidateScenarioResponse{Scenario: req.Msg.GetScenario(), Status: scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED}
	}
	return connect.NewResponse(c.response), c.err
}

type validationRunClient struct {
	validationconnect.DurableValidationRunServiceClient
	startRequest *scenariovalidationv1.StartValidationRunRequest
	getRequest   *scenariovalidationv1.GetValidationRunRequest
	waitRequest  *scenariovalidationv1.WaitValidationRunRequest
	abortRequest *scenariovalidationv1.AbortValidationRunRequest
	run          *scenariovalidationv1.ValidationRun
	nilResponse  bool
	err          error
}

func (c *validationRunClient) StartValidationRun(_ context.Context, req *connect.Request[scenariovalidationv1.StartValidationRunRequest]) (*connect.Response[scenariovalidationv1.StartValidationRunResponse], error) {
	c.startRequest = req.Msg
	if c.nilResponse {
		return nil, nil
	}
	run := c.run
	if run == nil {
		run = &scenariovalidationv1.ValidationRun{RunId: "run-started", Scenario: req.Msg.GetScenario()}
	}
	return connect.NewResponse(&scenariovalidationv1.StartValidationRunResponse{Run: run}), c.err
}

func (c *validationRunClient) GetValidationRun(_ context.Context, req *connect.Request[scenariovalidationv1.GetValidationRunRequest]) (*connect.Response[scenariovalidationv1.GetValidationRunResponse], error) {
	c.getRequest = req.Msg
	if c.nilResponse {
		return nil, nil
	}
	return connect.NewResponse(&scenariovalidationv1.GetValidationRunResponse{Run: c.run}), c.err
}
func (c *validationRunClient) WaitValidationRun(_ context.Context, req *connect.Request[scenariovalidationv1.WaitValidationRunRequest]) (*connect.Response[scenariovalidationv1.WaitValidationRunResponse], error) {
	c.waitRequest = req.Msg
	if c.nilResponse {
		return nil, nil
	}
	return connect.NewResponse(&scenariovalidationv1.WaitValidationRunResponse{Run: c.run}), c.err
}
func (c *validationRunClient) AbortValidationRun(_ context.Context, req *connect.Request[scenariovalidationv1.AbortValidationRunRequest]) (*connect.Response[scenariovalidationv1.AbortValidationRunResponse], error) {
	c.abortRequest = req.Msg
	if c.nilResponse {
		return nil, nil
	}
	return connect.NewResponse(&scenariovalidationv1.AbortValidationRunResponse{Run: c.run}), c.err
}

type selectedValidationClient struct {
	validationconnect.SelectedValidationRunServiceClient
	request     *scenariovalidationv1.StartValidationRunRequest
	nilResponse bool
	err         error
}

func (c *selectedValidationClient) StartSelectedValidationRun(_ context.Context, req *connect.Request[scenariovalidationv1.StartValidationRunRequest]) (*connect.Response[scenariovalidationv1.StartValidationRunResponse], error) {
	c.request = req.Msg
	if c.nilResponse {
		return nil, nil
	}
	return connect.NewResponse(&scenariovalidationv1.StartValidationRunResponse{Run: &scenariovalidationv1.ValidationRun{RunId: "run-selected", Scenario: req.Msg.GetScenario()}}), c.err
}

func validateContext(flags map[string]string, positional map[string]string, out *bytes.Buffer) cliapp.RunContext {
	return cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "path"}, {Name: "case-paths"}, {Name: "timeout"}, {Name: "reason"}, {Name: "idempotency-key"}, {Name: "parent-run-id"}}, Positionals: []cliapp.Positional{{Name: "scenario"}, {Name: "run-id"}}},
		Flags:  flags, Positionals: positional, Stdout: out,
	})
}

func TestScenarioForwardsPathRendersFindingsAndReturnsFailedStatus(t *testing.T) {
	client := &validationScenarioClient{response: &scenariovalidationv1.ValidateScenarioResponse{
		Scenario: "demo", Status: scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_FAILED,
		Assessment: &commonv1.MaturityAssessment{Findings: []*commonv1.AssessmentFinding{{Code: "MISSING_TEST", Message: "behavior absent", Severity: "WARN", Location: "cli/x.go", Remediation: "add command coverage"}}},
	}}
	var out bytes.Buffer
	h := &handlers{client: client}
	err := h.scenario(validateContext(map[string]string{"path": " /tmp/demo "}, map[string]string{"scenario": "demo"}, &out))
	require.ErrorContains(t, err, "did not pass")
	require.Equal(t, &scenariovalidationv1.ValidateScenarioRequest{Scenario: "demo", Path: " /tmp/demo "}, client.request)
	require.Contains(t, out.String(), "Validated demo: status=failed")
	require.Contains(t, out.String(), "MISSING_TEST")
	require.Contains(t, out.String(), "add command coverage")
}

func TestScenarioMapsDependencyAndEmptyResponseErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client *validationScenarioClient
		want   string
	}{
		{name: "dependency error", client: &validationScenarioClient{err: connect.NewError(connect.CodeUnavailable, errors.New("validation service offline"))}, want: "validation service offline"},
		{name: "nil response", client: &validationScenarioClient{nilResponse: true}, want: "server returned no validation response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := (&handlers{client: tc.client}).scenario(validateContext(nil, map[string]string{"scenario": "demo"}, &out))
			require.ErrorContains(t, err, tc.want)
			require.Empty(t, out.String(), "errors must not render a successful validation report")
		})
	}
}

func TestDurableRunCommandsForwardIdentityTimeoutAndReason(t *testing.T) {
	client := &validationRunClient{run: &scenariovalidationv1.ValidationRun{RunId: "run-7", Scenario: "demo", State: scenariovalidationv1.ValidationRunState_VALIDATION_RUN_STATE_RUNNING}}
	h := &handlers{durable: client}
	var out bytes.Buffer
	require.NoError(t, h.start(validateContext(map[string]string{"path": "/tmp/demo", "idempotency-key": "stable-key", "parent-run-id": "parent-1"}, map[string]string{"scenario": "demo"}, &out)))
	require.Equal(t, "demo", client.startRequest.GetScenario())
	require.Equal(t, "/tmp/demo", client.startRequest.GetPath())
	require.Equal(t, "stable-key", client.startRequest.GetIdempotencyKey())
	require.Equal(t, "parent-1", client.startRequest.GetParentRunId())
	require.Contains(t, out.String(), "run-7")

	require.NoError(t, h.get(validateContext(nil, map[string]string{"run-id": " run-7 "}, &out)))
	require.Equal(t, " run-7 ", client.getRequest.GetRunId())
	require.Contains(t, out.String(), "Validation run run-7")

	require.NoError(t, h.wait(validateContext(map[string]string{"timeout": "2m30s"}, map[string]string{"run-id": "run-7"}, &out)))
	require.Equal(t, "run-7", client.waitRequest.GetRunId())
	require.Equal(t, int64(150), client.waitRequest.GetTimeout().GetSeconds())

	require.NoError(t, h.abort(validateContext(map[string]string{"reason": "operator stop"}, map[string]string{"run-id": "run-7"}, &out)))
	require.Equal(t, "run-7", client.abortRequest.GetRunId())
	require.Equal(t, "operator stop", client.abortRequest.GetReason())
}

func TestDurableRunCommandsRejectEmptyProviderResponses(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*handlers, cliapp.RunContext) error
	}{
		{name: "get", run: (*handlers).get},
		{name: "wait", run: (*handlers).wait},
		{name: "abort", run: (*handlers).abort},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &validationRunClient{nilResponse: true}
			h := &handlers{durable: client}
			err := tc.run(h, validateContext(nil, map[string]string{"run-id": "run-7"}, &bytes.Buffer{}))
			require.ErrorContains(t, err, "server returned no validation run response")
		})
	}
}

func TestDurableRunCommandsMapDependencyErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*handlers, cliapp.RunContext) error
		want string
	}{
		{name: "get", call: (*handlers).get, want: "get workflow validation run"},
		{name: "wait", call: (*handlers).wait, want: "wait for workflow validation run"},
		{name: "abort", call: (*handlers).abort, want: "abort workflow validation run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &validationRunClient{err: connect.NewError(connect.CodeUnavailable, errors.New("run provider offline"))}
			ctx := validateContext(map[string]string{"timeout": "1s"}, map[string]string{"run-id": "run-7"}, &bytes.Buffer{})
			err := tc.call(&handlers{durable: client}, ctx)
			require.ErrorContains(t, err, tc.want)
			require.ErrorContains(t, err, "run provider offline")
		})
	}
}

func TestWaitRejectsInvalidTimeoutBeforeCallingProvider(t *testing.T) {
	client := &validationRunClient{}
	err := (&handlers{durable: client}).wait(validateContext(map[string]string{"timeout": "soon"}, map[string]string{"run-id": "run-7"}, &bytes.Buffer{}))
	require.ErrorContains(t, err, "timeout must be a Go duration")
	require.Nil(t, client.waitRequest, "invalid timeout must not call the provider")
}

func TestStartMapsDependencyErrorAndRejectsMissingRun(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client *validationRunClient
		want   string
	}{
		{name: "dependency error", client: &validationRunClient{err: connect.NewError(connect.CodeUnavailable, errors.New("run service offline"))}, want: "run service offline"},
		{name: "nil response", client: &validationRunClient{nilResponse: true}, want: "server returned no validation run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (&handlers{durable: tc.client}).start(validateContext(nil, map[string]string{"scenario": "demo"}, &bytes.Buffer{}))
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestStartSelectedRejectsEmptyCasesAndNeverFallsBack(t *testing.T) {
	client := &selectedValidationClient{}
	h := &handlers{selected: client}
	var out bytes.Buffer
	err := h.startSelected(validateContext(map[string]string{"case-paths": "cases/a.yaml, ,cases/b.yaml"}, map[string]string{"scenario": "demo"}, &out))
	require.ErrorContains(t, err, "nonempty registered case paths")
	require.Nil(t, client.request, "invalid selectors must not call either provider")

	err = h.startSelected(validateContext(map[string]string{"case-paths": " cases/a.yaml, cases/b.yaml ", "path": "/tmp/demo"}, map[string]string{"scenario": "demo"}, &out))
	require.NoError(t, err)
	require.Equal(t, "demo", client.request.GetScenario())
	require.Equal(t, "/tmp/demo", client.request.GetPath())
	require.Equal(t, []string{"cases/a.yaml", "cases/b.yaml"}, client.request.GetBrowserCaseSelector().GetCasePaths())
	require.Contains(t, out.String(), "run-selected")

	client.err = connect.NewError(connect.CodeUnimplemented, errors.New("selected runs unsupported"))
	err = h.startSelected(validateContext(map[string]string{"case-paths": "cases/a.yaml"}, map[string]string{"scenario": "demo"}, &out))
	require.ErrorContains(t, err, "selected runs unsupported")
}

func TestStartSelectedRejectsMissingProviderResponse(t *testing.T) {
	client := &selectedValidationClient{nilResponse: true}
	err := (&handlers{selected: client}).startSelected(validateContext(map[string]string{"case-paths": "cases/a.yaml"}, map[string]string{"scenario": "demo"}, &bytes.Buffer{}))
	require.ErrorContains(t, err, "server returned no validation run")
	require.NotNil(t, client.request, "a valid selector reaches the selected provider")
}
