package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

const routeCaptureRecordTimeout = 15 * time.Second

// SetRouteOutcomeSink wires the benchmark router feedback owner. It is
// optional: route-bound calls fail closed when no sink is configured, while
// ordinary flows and sessions remain unaffected.
func (s *Service) SetRouteOutcomeSink(sink routecapture.Sink) {
	s.mu.Lock()
	s.routeSink = sink
	s.mu.Unlock()
}

func (s *Service) routeOutcomeSink() routecapture.Sink {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.routeSink
}

func (s *Service) bindRouteCapture(ctx context.Context, request *routecapture.Request) (*routecapture.Request, routecapture.Binding, error) {
	normalized, err := routecapture.NormalizeRequest(request)
	if err != nil {
		return nil, routecapture.Binding{}, err
	}
	if normalized == nil {
		return nil, routecapture.Binding{}, nil
	}
	sink := s.routeOutcomeSink()
	if sink == nil {
		return nil, routecapture.Binding{}, routecapture.ErrCaptureUnavailable
	}
	binding, err := sink.BindRouteDecision(ctx, normalized.DecisionID)
	if err != nil {
		return nil, routecapture.Binding{}, err
	}
	if strings.TrimSpace(binding.DecisionID) == "" {
		binding.DecisionID = normalized.DecisionID
	}
	return normalized, binding, nil
}

// bindRouteRuntime resolves a route decision for a live agent-session run and
// returns the selected configuration's typed runtime. It fails closed when no
// runtime-capable sink is installed rather than letting the session ignore the
// selected configuration.
func (s *Service) bindRouteRuntime(ctx context.Context, request *routecapture.Request) (*routecapture.Request, routecapture.Binding, *routecapture.Runtime, error) {
	normalized, err := routecapture.NormalizeRequest(request)
	if err != nil {
		return nil, routecapture.Binding{}, nil, err
	}
	if normalized == nil {
		return nil, routecapture.Binding{}, nil, nil
	}
	sink := s.routeOutcomeSink()
	if sink == nil {
		return nil, routecapture.Binding{}, nil, routecapture.ErrCaptureUnavailable
	}
	runtimeSink, ok := sink.(routecapture.RuntimeSink)
	if !ok {
		return nil, routecapture.Binding{}, nil, routecapture.ErrRuntimeUnavailable
	}
	binding, runtime, err := runtimeSink.ResolveRouteRuntime(ctx, normalized.DecisionID)
	if err != nil {
		return nil, routecapture.Binding{}, nil, err
	}
	if strings.TrimSpace(binding.DecisionID) == "" {
		binding.DecisionID = normalized.DecisionID
	}
	return normalized, binding, &runtime, nil
}

func (s *Service) recordRouteCapture(ctx context.Context, binding routecapture.Binding, outcome routecapture.Outcome) routecapture.Result {
	result := routecapture.Result{
		DecisionID: outcome.DecisionID, BenchmarkID: binding.BenchmarkID,
		Source: outcome.Source, SourceID: outcome.SourceID,
	}
	if outcome.Metric != nil {
		metric := *outcome.Metric
		result.Metric = &metric
	}
	sink := s.routeOutcomeSink()
	if sink == nil {
		result.Error = routecapture.ErrCaptureUnavailable.Error()
		return result
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), routeCaptureRecordTimeout)
	defer cancel()
	receipt, err := sink.RecordRouteOutcome(recordCtx, outcome)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.FeedbackID = receipt.FeedbackID
	result.Optimal = receipt.Optimal
	result.ModelVersion = receipt.ModelVersion
	reward, regret := receipt.Reward, receipt.Regret
	result.Reward, result.Regret = &reward, &regret
	return result
}

// RunWithRouteCapture executes an ordinary flow and, when route is supplied,
// binds the run to a persisted benchmark route decision before any device
// action and records its measured completion automatically. Unknown decisions
// fail before execution; a capture failure never hides the device outcome and
// is reported in RunResult.RouteCapture.
func (s *Service) RunWithRouteCapture(ctx context.Context, flow Flow, deviceID, actor, leaseToken string, confirmed bool, route *routecapture.Request) (RunResult, error) {
	return s.RunWithRouteCaptureAndStepHook(ctx, flow, deviceID, actor, leaseToken, confirmed, route, nil)
}

// RunWithRouteCaptureAndStepHook is the node-side flow entry point. A trusted
// control plane may dispatch one remote batch with a token-authenticated
// step-boundary hook; every other caller gets the ordinary flow owner path.
func (s *Service) RunWithRouteCaptureAndStepHook(ctx context.Context, flow Flow, deviceID, actor, leaseToken string, confirmed bool, route *routecapture.Request, stepHook *StepHookBinding) (RunResult, error) {
	normalized, binding, err := s.bindRouteCapture(ctx, route)
	if err != nil {
		return RunResult{}, fmt.Errorf("route capture: %w", err)
	}
	run := func() (RunResult, error) {
		if stepHook != nil {
			return s.runWithStepHook(ctx, flow, deviceID, actor, leaseToken, confirmed, stepHook)
		}
		return s.RunWithLeaseConfirmed(ctx, flow, deviceID, actor, leaseToken, confirmed)
	}
	if normalized == nil {
		return run()
	}
	if flow.SuppressActuation {
		return RunResult{}, fmt.Errorf("route capture: %w: preview flows cannot be scored as live outcomes", routecapture.ErrInvalidRequest)
	}
	started := time.Now()
	result, runErr := run()
	success := runErr == nil && result.Disposition == "passed"
	sourceID := strings.TrimSpace(result.RunID)
	if sourceID == "" {
		sourceID = uuid.NewString()
	}
	note := normalized.Note
	if runErr != nil {
		note = routeCaptureNote(note, "flow error: "+runErr.Error())
	}
	outcome := routecapture.Outcome{
		DecisionID: normalized.DecisionID, Source: "flow", SourceID: sourceID,
		Success: success, Metric: normalized.Metric,
		WallMS: time.Since(started).Milliseconds(), Actions: len(result.Chapters),
		Note: note,
	}
	if outcome.Metric == nil {
		outcome.Metric = binding.Metric.TelemetryValue(outcome.WallMS, outcome.Actions, outcome.InferenceCalls)
	}
	captured := s.recordRouteCapture(ctx, binding, outcome)
	result.RouteCapture = &captured
	return result, runErr
}

func routeCaptureNote(existing, addition string) string {
	addition = strings.TrimSpace(addition)
	if addition == "" {
		return existing
	}
	combined := strings.TrimSpace(existing + " " + addition)
	if len(combined) > routecapture.MaxNoteLength {
		combined = combined[len(combined)-routecapture.MaxNoteLength:]
	}
	return combined
}
