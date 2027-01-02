package control

import (
	"context"
	"fmt"
	"time"

	"github.com/vrooli/api-core/surfaceactivity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (e *flowStep) semanticAssert(ctx context.Context) error {
	if selected, _ := e.step.Arguments["selected"].(bool); selected {
		snapshot, err := observeSemanticAfterAction(ctx, e.adapter.(strategy.SemanticObserver))
		if err != nil {
			return err
		}
		return verifySelectedSemanticControl(&snapshot, e.step.Target)
	}
	expected, _ := e.step.Arguments["expected"].(string)
	return e.actuate(ctx, strategy.Actuation{Action: e.step.Kind, Value: e.step.Target, Expected: expected})
}

func (e *flowStep) semanticTarget(ctx context.Context) error {
	hasTree := e.declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable
	if actuator, ok := e.adapter.(strategy.SemanticRefActuator); ok && hasTree {
		if handled, err := e.trySemanticRef(ctx, actuator); handled || err != nil {
			return err
		}
	}
	if resolver, ok := e.adapter.(strategy.SemanticSnapshotResolver); ok && hasTree {
		if handled, err := e.trySnapshot(ctx, resolver); handled || err != nil {
			return err
		}
	}
	observer, ok := e.adapter.(strategy.Observer)
	if !ok || e.declaration.Capabilities[strategy.CapScreenshot].Status != strategy.StatusAvailable {
		return &strategy.UnsupportedCapabilityError{Capability: strategy.CapScreenshot, Operation: e.step.Kind}
	}
	if err := authorizeAgentRunOperation(ctx); err != nil {
		return err
	}
	frame, err := observer.Observe(ctx)
	if err != nil {
		return err
	}
	if err = authorizeAgentRunOperation(ctx); err != nil {
		return err
	}
	s := e.service
	s.mu.Lock()
	runner := s.visualInferenceRunner
	s.mu.Unlock()
	resolver := flows.NewResolverWithAnchors(runner, s.anchors)
	resolved, err := resolver.Resolve(ctx, flows.Request{
		Target:  e.step.Target,
		Frame:   flows.Frame{Bytes: frame.Bytes, MediaType: frame.MediaType, Width: frame.Width, Height: frame.Height, OriginalWidth: frame.Width, OriginalHeight: frame.Height},
		Anchors: s.anchors,
		Semantic: func(ctx context.Context, target string) (flows.SemanticMatch, error) {
			semantic, ok := e.adapter.(strategy.SemanticResolver)
			if !ok || !hasTree {
				return flows.SemanticMatch{}, fmt.Errorf("semantic target lookup unavailable")
			}
			match, err := semantic.ResolveSemantic(ctx, target)
			return flows.SemanticMatch{Bounds: match.Bounds, Confidence: match.Confidence}, err
		},
	})
	if err != nil {
		return err
	}
	if len(resolved.DeviceBounds) != 4 {
		return fmt.Errorf("semantic resolver returned invalid device bounds")
	}
	return e.tapResolved(ctx, [4]int(resolved.DeviceBounds), Resolution{Target: e.step.Target, Rung: resolved.Rung, Confidence: resolved.Confidence}, nil)
}

// trySemanticRef executes a semantic target through an opaque provider
// reference from the current semantic observation. It is used when the
// adapter can activate an accessibility element directly and has no
// coordinate-bounds resolver. Missing targets fall through to the visual
// resolver rather than failing a graph that has a screenshot fallback.
func (e *flowStep) trySemanticRef(ctx context.Context, actuator strategy.SemanticRefActuator) (bool, error) {
	snapshot, available := semanticSnapshotFromContext(ctx)
	proof := Resolution{Target: e.step.Target, Rung: "semantic-ref-reuse", Confidence: 1}
	if !available {
		observer, ok := e.adapter.(strategy.SemanticObserver)
		if !ok {
			return false, nil
		}
		if err := authorizeAgentRunOperation(ctx); err != nil {
			return false, err
		}
		started := time.Now()
		observed, err := observer.ObserveSemantics(ctx)
		elapsed := time.Since(started)
		if err != nil || !freshSemanticSnapshot(observed, time.Now()) {
			return false, nil
		}
		snapshot = observed
		proof.Rung = "semantic-ref-observation"
		proof.ObservationMS, proof.ObservationUS = elapsed.Milliseconds(), elapsed.Microseconds()
	}
	if snapshot.Truncated {
		return true, fmt.Errorf("complete semantic observation is required for a semantic reference target")
	}
	var match *strategy.SemanticElement
	for i := range snapshot.Elements {
		item := &snapshot.Elements[i]
		if item.Ref == "" || !item.Enabled || (!item.Clickable && !item.Focusable) {
			continue
		}
		if item.Text == e.step.Target || item.Description == e.step.Target || item.ResourceID == e.step.Target || (item.Ref != "" && item.Ref == e.step.Target) {
			if match != nil {
				return true, fmt.Errorf("semantic target must match exactly one enabled actionable control")
			}
			match = item
		}
	}
	if match == nil {
		return false, nil
	}
	proof.Source, proof.FreshnessMS = snapshot.Source, snapshot.FreshnessMS
	e.result.Resolutions = append(e.result.Resolutions, proof)
	if err := e.dispatch(ctx, func() error { return actuator.ActuateSemanticRef(ctx, match.Ref) }); err != nil {
		return true, err
	}
	return true, nil
}

func (e *flowStep) trySnapshot(ctx context.Context, resolver strategy.SemanticSnapshotResolver) (bool, error) {
	snapshot, available := semanticSnapshotFromContext(ctx)
	proof := Resolution{Target: e.step.Target, Rung: "semantic-snapshot-reuse", Confidence: 1}
	if !available {
		observer, ok := e.adapter.(strategy.SemanticObserver)
		if !ok {
			return false, nil
		}
		if err := authorizeAgentRunOperation(ctx); err != nil {
			return false, err
		}
		start := time.Now()
		observed, err := observer.ObserveSemantics(ctx)
		elapsed := time.Since(start)
		if err != nil || !freshSemanticSnapshot(observed, time.Now()) {
			return false, nil
		}
		snapshot = observed
		proof.Rung = "semantic-snapshot-observation"
		proof.ObservationMS, proof.ObservationUS = elapsed.Milliseconds(), elapsed.Microseconds()
	}
	proof.Source, proof.FreshnessMS = snapshot.Source, snapshot.FreshnessMS
	bounds, err := resolver.ResolveSemanticSnapshot(ctx, e.step.Target, snapshot)
	if err != nil {
		return true, err
	}
	return true, e.tapResolved(ctx, bounds, proof, &snapshot)
}

func (e *flowStep) tapResolved(ctx context.Context, bounds [4]int, proof Resolution, snapshot *strategy.SemanticSnapshot) error {
	if bounds[2] <= bounds[0] || bounds[3] <= bounds[1] {
		return fmt.Errorf("semantic snapshot resolver returned invalid device bounds")
	}
	e.result.Resolutions = append(e.result.Resolutions, proof)
	x, y := (bounds[0]+bounds[2])/2, (bounds[1]+bounds[3])/2
	event := strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: e.step.Kind, X: float64(x), Y: float64(y)}}
	if err := e.actuate(ctx, event); err != nil {
		return err
	}
	if isDeviceTargetActor(e.session.Actor) && safeActivityTarget(snapshot, e.step.Target) {
		e.service.presentDeviceActivity(ctx, e.session, surfaceactivity.Event{
			Kind: surfaceactivity.Tap, At: &surfaceactivity.Point{X: x, Y: y},
		})
	}
	return nil
}
