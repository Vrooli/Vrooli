package computers

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/plain"

	"connectrpc.com/connect"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	dispatchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch/dispatch_v1connect"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	onboardconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard/onboard_v1connect"
	relayv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay"
	relayconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/relay/relayv1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
)

// installSeconds is long enough to build System Monitor on a small server.
const installSeconds = 1800

// Connect asks Bridge to join a server over SSH with the key it already holds.
func (r *Remote) Connect(ctx context.Context, address string) (string, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return "", err
	}
	kind := "hostname"
	if net.ParseIP(address) != nil {
		kind = "ip"
	}
	// Bridge returns the machine it already has for this address.
	machine, err := machinesconnect.NewMachineServiceClient(bridge{r}, base).CreateMachine(ctx, connect.NewRequest(&machinesv1.CreateMachineRequest{Locators: []*machinesv1.ConnectionLocator{{Kind: kind, Value: address}}}))
	if err != nil {
		return "", reason(err)
	}
	started, err := onboardconnect.NewOnboardServiceClient(bridge{r}, base).StartOnboarding(ctx, connect.NewRequest(&onboardv1.StartOnboardingRequest{
		MachineId: machine.Msg.GetMachine().GetId(), Host: address, TargetRevision: "@cp", SetupPreset: "presence",
		// This computer's own files, as Bridge's form sends them, so nothing
		// has to be published first.
		SourceMode: onboardv1.SourceMode_SOURCE_MODE_WORKING_TREE,
	}))
	if err != nil {
		return "", reason(err)
	}
	return started.Msg.GetOpId(), nil
}

// Connecting reads how far a join got.
func (r *Remote) Connecting(ctx context.Context, operationID string) (Progress, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return Progress{}, err
	}
	resp, err := onboardconnect.NewOnboardServiceClient(bridge{r}, base).GetOnboarding(ctx, connect.NewRequest(&onboardv1.GetOnboardingRequest{Id: operationID}))
	if err != nil {
		return Progress{}, reason(err)
	}
	return joinProgress(resp.Msg.GetOp()), nil
}

func joinProgress(op *onboardv1.OnboardingOp) Progress {
	switch op.GetState() {
	case onboardv1.OnboardingState_ONBOARDING_STATE_SUCCEEDED:
		return Progress{State: progressDone, NodeID: op.GetNodeId()}
	case onboardv1.OnboardingState_ONBOARDING_STATE_FAILED:
		if op.GetFailureReason() == "ssh_setup_failed" {
			return Progress{State: progressNeedsPassword}
		}
		return Progress{State: progressFailed, Reason: "Bridge could not join it: " + strings.ReplaceAll(op.GetFailureReason(), "_", " ") + "."}
	case onboardv1.OnboardingState_ONBOARDING_STATE_CANCELLED:
		return Progress{State: progressFailed, Reason: "Joining was cancelled in Bridge."}
	}
	return Progress{State: progressWorking}
}

// Install starts System Monitor on a node, which sets it up first.
func (r *Remote) Install(ctx context.Context, nodeID, requestID string) (string, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return "", err
	}
	resp, err := dispatchconnect.NewDispatchServiceClient(bridge{r}, base).DispatchJob(ctx, connect.NewRequest(&dispatchv1.DispatchJobRequest{
		NodeId: nodeID, Scenario: "vrooli", Verb: "scenario start", Args: []string{"system-monitor"}, TimeoutSeconds: installSeconds, RequestId: requestID,
	}))
	if err != nil {
		return "", reason(err)
	}
	return resp.Msg.GetRunId(), nil
}

// Installing reads how that run went.
func (r *Remote) Installing(ctx context.Context, runID string) (Progress, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return Progress{}, err
	}
	resp, err := runsconnect.NewRunsServiceClient(bridge{r}, base).GetRun(ctx, connect.NewRequest(&runsv1.GetRunRequest{Id: runID}))
	if err != nil {
		return Progress{}, reason(err)
	}
	switch resp.Msg.GetRun().GetStatus() {
	case runsv1.RunStatus_RUN_STATUS_PASSED:
		return Progress{State: progressDone}, nil
	case runsv1.RunStatus_RUN_STATUS_FAILED, runsv1.RunStatus_RUN_STATUS_ABORTED:
		return Progress{State: progressFailed, Reason: "System Monitor did not start there. Bridge has the run's output."}, nil
	}
	return Progress{State: progressWorking}, nil
}

// Running asks the computer itself for its list of apps. It changes nothing
// there. Anything but a list that can be read is an error, never a no.
func (r *Remote) Running(ctx context.Context, nodeID, app string) (bool, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, fetchLimit)
	defer cancel()
	resp, err := relayconnect.NewRelayServiceClient(bridge{r}, base).Call(ctx, connect.NewRequest(&relayv1.RelayCallRequest{
		NodeId: nodeID, Scenario: "vrooli", Command: "scenario list", Args: []string{"--json"}, TimeoutSeconds: int64(fetchLimit / time.Second),
	}))
	if err != nil {
		return false, reason(err)
	}
	var list struct {
		Scenarios *[]struct{ Name, Status string }
	}
	// A log line may stand before the list.
	said := resp.Msg.GetData()
	if i := bytes.IndexByte(said, '{'); i > 0 {
		said = said[i:]
	}
	if resp.Msg.GetOutcome() != relayv1.RelayCallOutcome_RELAY_CALL_OUTCOME_COMPLETED || resp.Msg.GetExitCode() != 0 || json.NewDecoder(bytes.NewReader(said)).Decode(&list) != nil || list.Scenarios == nil {
		return false, plain.New("That computer does not say which apps it has")
	}
	for _, one := range *list.Scenarios {
		if one.Name == app {
			// The list also names apps that are there and were never started.
			return one.Status != "available", nil
		}
	}
	return false, nil
}

// Monitored reads the nodes where a System Monitor command has succeeded.
// Bridge keeps no list of what a node has installed, so this is its evidence.
func (r *Remote) Monitored(ctx context.Context) (map[string]bool, error) {
	base, err := r.base(ctx, "vrooli-bridge")
	if err != nil {
		return nil, err
	}
	resp, err := runsconnect.NewRunsServiceClient(bridge{r}, base).ListRuns(ctx, connect.NewRequest(&runsv1.ListRunsRequest{Limit: 500}))
	if err != nil {
		return nil, reason(err)
	}
	out := map[string]bool{}
	for _, run := range resp.Msg.GetRuns() {
		if run.GetStatus() == runsv1.RunStatus_RUN_STATUS_PASSED && ranSystemMonitor(run) {
			out[run.GetNodeId()] = true
		}
	}
	return out, nil
}

// ranSystemMonitor is true for a run that could only succeed with it there.
func ranSystemMonitor(run *runsv1.Run) bool {
	switch run.GetVerb() {
	case "scenario start", "scenario restart", "scenario status", "scenario test":
		return run.GetScenario() == "system-monitor" || slices.Contains(run.GetArgs(), "system-monitor")
	}
	return false
}
