package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (t *agentIteration) observe(ctx context.Context) bool {
	t.worldModel = internalflows.AgentWorld{
		Goal: t.run.Goal, Capabilities: maps.Clone(t.declaration.Capabilities), StepKinds: t.stepKinds, State: t.state, Policy: t.policy,
		App: internalflows.AgentAppContext{ApplicationID: t.declaration.DeviceID, Revision: t.declaration.StrategyID}, DPadNavigation: t.dpadEnabled,
		Steering: append([]string(nil), t.steering...),
	}
	t.worldModel.Policy.RequireConfirmationFor = slices.Clone(t.policy.RequireConfirmationFor)
	needDirectSemanticLabels := t.run.PlanningMode == AgentPlanningDirect && (t.exactSelection || directAgentSemanticLabelIntent(t.run.Goal, t.allowed))
	directRouteApplies := t.hasTypedDirectRoute && (t.iteration == 1 || t.memoryDisabled)

	canObserveTree := t.declaration.Capabilities[strategy.CapSemanticTree].Status == strategy.StatusAvailable && (t.planner != nil || t.semanticOptions != nil || needDirectSemanticLabels)
	if !directRouteApplies && t.observationPlan.ObserveAccessibility && canObserveTree {
		t.observeTree(ctx, true)
	}
	// Capture images only for planners that can consume them and when the
	// device is awake and unlocked. The preference selects whether image is
	// the primary modality or a bounded fallback; pixels stay out of JSON.
	semanticTargetsUnavailable := t.planner != nil && t.worldModel.Semantics != nil && !internalflows.HasAddressableSemanticControls(t.worldModel)
	imageFallback := t.observationPlan.ImageFallback && (t.worldModel.Semantics == nil || t.worldModel.Semantics.Truncated || semanticTargetsUnavailable)
	if t.observationPlan.CaptureImage || imageFallback {
		reason := "semantic observation was unavailable or truncated"
		if semanticTargetsUnavailable {
			reason = "semantic snapshot has no uniquely addressable actionable control"
		}
		t.capturePlannerFrame(ctx, imageFallback, reason)
	}

	if t.observationPlan.AccessibilityFallback && !t.worldModel.FrameAvailable && canObserveTree {
		t.run.StageMetrics.ObservationFallbackReasons = appendUniqueObservation(t.run.StageMetrics.ObservationFallbackReasons, "preferred image observation was unavailable; using semantic observation")
		t.observeTree(ctx, false)
	}
	if !directRouteApplies && t.policy.ObservationPreference == internalflows.ObservationSemanticOnly && t.worldModel.Semantics == nil {
		t.run.Result.Disposition = "failed"
		t.appendChapter(fmt.Sprintf("observation-%d", t.iteration), "failed", "semantic-only observation was requested but no semantic snapshot is available")
		return false
	}
	if !directRouteApplies && t.policy.ObservationPreference == internalflows.ObservationImageOnly && !t.worldModel.FrameAvailable {
		t.run.Result.Disposition = "failed"
		t.appendChapter(fmt.Sprintf("observation-%d", t.iteration), "failed", "image-only observation was requested but no bounded frame is available")
		return false
	}
	if t.worldModel.Semantics != nil && !t.worldModel.FrameAvailable {
		t.run.StageMetrics.SelectedObservationModalities = appendUniqueObservation(t.run.StageMetrics.SelectedObservationModalities, "semantic")
	}
	t.worldModel.History = append([]internalflows.AgentHistory(nil), t.history...)
	// The planner receives typed state, semantics, and at most one fresh
	// frame per bounded iteration. It cannot request unbounded screenshots.

	// Preserve the admission set across turns, including turns where a new
	// semantic observation makes a previously unavailable target selectable.
	t.offered = agentOfferedPlannerSteps(t.stepKinds, t.worldModel, t.planner == nil && t.semanticOptions == nil)
	t.worldModel.StepKinds = slices.Clone(t.offered)
	iterationPromptHash, _ := internalflows.HashAgentPayload(t.worldModel)
	if t.run.PromptHash == "" {
		t.run.PromptHash = iterationPromptHash
	}
	t.appendChapter(fmt.Sprintf("world-model-%d", t.iteration), "passed", fmt.Sprintf("bounded world model captured; prompt_hash=%s policy_hash=%s", iterationPromptHash, t.run.PolicyHash))

	return true
}

func (t *agentIteration) observeTree(ctx context.Context, reuse bool) {
	var snapshot strategy.SemanticSnapshot
	if reuse && t.observed != nil && freshSemanticSnapshot(*t.observed, time.Now()) {
		snapshot = *t.observed
		t.observed = nil
		t.run.StageMetrics.SemanticSnapshotCacheReuses++
	} else {
		t.observed = nil
		started := time.Now()
		var err error
		snapshot, err = t.service.ObserveSemantics(ctx, t.run.DeviceID, t.run.Actor, "", t.declaration.Transport)
		elapsed := time.Since(started)
		t.run.StageMetrics.ObservationMS += elapsed.Milliseconds()
		if err != nil {
			t.worldModel.SemanticUnavailable = "semantic observation unavailable"
			return
		}
		recordSemanticObservation(&t.run.StageMetrics, snapshot, elapsed)
	}
	t.worldModel.Semantics = &snapshot
	t.recordObservation(snapshot)
}

// agentOfferedPlannerSteps returns the declared steps a planner can ground
// from the current world model. Observation is owned by the bounded loop, a
// coordinate tap needs a captured frame, and a semantic target needs complete
// semantics or a frame.
func agentOfferedPlannerSteps(declared []string, world internalflows.AgentWorld, includeObserve bool) []string {
	return slices.DeleteFunc(slices.Clone(declared), func(kind string) bool {
		switch kind {
		case "observe":
			return !includeObserve
		case "tap":
			return !world.FrameAvailable
		case "semantic-target":
			return !world.FrameAvailable && (world.Semantics == nil || world.Semantics.Truncated)
		default:
			return false
		}
	})
}

func (r *agentExecution) recordObservation(snapshot strategy.SemanticSnapshot) {
	if len(r.history) == 0 {
		return
	}
	prior := &r.history[len(r.history)-1]
	prior.AfterSnapshotHash = internalflows.SemanticSnapshotFingerprint(&snapshot)
	if prior.BeforeSnapshotHash != "" && prior.AfterSnapshotHash != "" {
		changed := prior.BeforeSnapshotHash != prior.AfterSnapshotHash
		prior.SnapshotChanged = &changed
	}
}

func (t *agentIteration) canObserveImage() bool {
	return t.planner != nil && t.declaration.Capabilities[strategy.CapScreenshot].Status == strategy.StatusAvailable && t.state.ScreenState == "on" && t.state.LockState == "unlocked"
}

func (t *agentIteration) capturePlannerFrame(ctx context.Context, fallback bool, fallbackReason string) {
	if !t.canObserveImage() || t.visualObservationAttempted || t.worldModel.FrameAvailable {
		return
	}
	t.visualObservationAttempted = true
	t.run.StageMetrics.VisualObservationCalls++
	if observer, ok := t.adapter.(strategy.Observer); ok {
		frameStarted := time.Now()
		var frame strategy.Frame
		frameErr := authorizeAgentRunOperation(ctx)
		if frameErr == nil {
			frame, frameErr = observeAttached(ctx, t.service, t.record, func() (strategy.Frame, error) {
				return observer.Observe(ctx)
			})
		}
		frameDuration := time.Since(frameStarted)
		t.run.StageMetrics.ObservationMS += frameDuration.Milliseconds()
		t.run.StageMetrics.VisualObservationUS += frameDuration.Microseconds()
		if frameErr == nil && len(frame.Bytes) > 0 && len(frame.Bytes) <= 16*1024*1024 && frame.Width > 0 && frame.Height > 0 && strings.HasPrefix(strings.ToLower(frame.MediaType), "image/") {
			t.run.StageMetrics.VisualPreparationCalls++
			prepareStarted := time.Now()
			prepared, prepareErr := internalflows.PrepareFrame(frame.Bytes, frame.MediaType, 1024)
			if prepareErr == nil && prepared.OriginalWidth == frame.Width && prepared.OriginalHeight == frame.Height && len(prepared.Bytes) <= 4*1024*1024 {
				t.worldModel.FrameAvailable = true
				t.worldModel.FrameMediaType = prepared.MediaType
				t.worldModel.FrameWidth = prepared.Width
				t.worldModel.FrameHeight = prepared.Height
				t.worldModel.FrameBytes = prepared.Bytes
				frameDigest := sha256.Sum256(prepared.Bytes)
				t.worldModel.FrameDigest = hex.EncodeToString(frameDigest[:])
				t.run.StageMetrics.SelectedObservationModalities = appendUniqueObservation(t.run.StageMetrics.SelectedObservationModalities, "image")
				if fallback {
					t.run.StageMetrics.SelectedObservationModalities = appendUniqueObservation(t.run.StageMetrics.SelectedObservationModalities, "semantic+image")
					t.run.StageMetrics.ObservationFallbackReasons = appendUniqueObservation(t.run.StageMetrics.ObservationFallbackReasons, fallbackReason)
				}
			}
			preparationDuration := time.Since(prepareStarted)
			t.run.StageMetrics.VisualPreparationUS += preparationDuration.Microseconds()
			t.run.StageMetrics.ObservationMS += preparationDuration.Milliseconds()
		}
	} else {
		t.run.StageMetrics.VisualObservationTimingUnavailableCalls++
	}
	if !t.worldModel.FrameAvailable {
		t.appendChapter(fmt.Sprintf("world-model-frame-%d", t.iteration), "degraded", "visual observation unavailable or outside the bounded planner frame limits")
	}
}

func agentVisibleControls(snapshot *strategy.SemanticSnapshot) ([]string, bool) {
	if snapshot == nil {
		return nil, false
	}
	seen := map[string]bool{}
	var controls []string
	for _, element := range snapshot.Elements {
		if !element.Enabled || element.Editable || (!element.Clickable && !element.Focusable) {
			continue
		}
		label := element.Text
		if label == "" {
			label = element.Description
		}
		if label == "" {
			label = element.ResourceID
		}
		label = strings.TrimSpace(label)
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		if len(controls) == 12 {
			return controls, true
		}
		controls = append(controls, label)
	}
	return controls, snapshot.Truncated
}
