package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// One-shot authority, readback ownership and saved revision attribution are
// never taken from serialized flow arguments.
type flowOptions struct {
	confirmed           bool
	ephemeral           bool // the caller owns the receipt, resolved inputs must not enter the replay cache
	agentLaunchReadback bool
	binding             RunBinding
	routedLease         string
	afterPublish        func(RunResult)
	// beforeStep runs before a flow step is admitted; returning a *flowStepHalt
	// stops the flow before any effect with an explicit chapter disposition.
	// afterStep observes each chapter, including a halted chapter, for callers
	// that project one flow step at a time (for example an interactive batch).
	beforeStep func(Step) error
	afterStep  func(Step, Chapter)
}

// flowStepHalt lets a step-boundary precondition stop a flow without inventing
// an adapter failure. The chapter records the halt disposition and message.
type flowStepHalt struct {
	Disposition string
	Message     string
}

func (h *flowStepHalt) Error() string { return h.Message }

type flowRun struct {
	service             *Service
	flow                Flow
	session             Session
	deviceID, actor     string
	adapter             strategy.Strategy
	declaration         strategy.Declaration
	result              RunResult
	agentLaunchReadback bool
	routedLease         string
	beforeStep          func(Step) error
	afterStep           func(Step, Chapter)
	webView             engine.EngineSession

	previousFrame, lastFrame []byte
	receipts                 map[string]Step
	recordings               map[string]activeFlowRecording
	restoration              sessions.StateManager
	baseline                 strategy.DeviceState
	restorePrepared          bool
}

func (s *Service) Run(ctx context.Context, flow Flow, deviceID, actor string) (RunResult, error) {
	return s.RunWithLease(ctx, flow, deviceID, actor, "")
}

func (s *Service) RunWithLease(ctx context.Context, flow Flow, deviceID, actor, leaseToken string) (RunResult, error) {
	return s.RunWithLeaseConfirmed(ctx, flow, deviceID, actor, leaseToken, false)
}

func (s *Service) RunWithLeaseConfirmed(ctx context.Context, flow Flow, deviceID, actor, leaseToken string, confirmed bool) (RunResult, error) {
	resolved, err := s.resolveDeviceID(deviceID)
	if err != nil {
		return RunResult{}, err
	}
	if s.remoteOperationTarget(resolved) {
		return s.runRemoteFlow(ctx, flow, resolved, actor, leaseToken, confirmed)
	}
	return s.runWithOptions(ctx, flow, resolved, actor, leaseToken, flowOptions{confirmed: confirmed})
}

// AcquireReviewLease atomically compares the idle turn seen at review. A
// different operator taking and releasing control invalidates that review.
// The resulting private lease is separate from live workspace control.
func (s *Service) AcquireReviewLease(ctx context.Context, deviceID, owner, idleID string, ttl time.Duration) (Session, error) {
	if owner == "" || idleID == "" || ttl <= 0 || ttl > 5*time.Minute {
		return Session{}, ErrDeviceTargetLease
	}
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	turn := s.deviceTargetTurnLocked(deviceID)
	if turn.transferring || turn.idleControlID(owner) != idleID {
		return Session{}, ErrDeviceTargetLease
	}
	return s.acquireSessionLocked(ctx, deviceID, "workbench:"+owner, ttl, false, time.Time{})
}

// RunReviewedWithLease is the single-use Studio path. Never silently acquire
// a replacement lease or publish resolved form data to the replay cache.
func (s *Service) RunReviewedWithLease(ctx context.Context, flow Flow, deviceID, owner, token string) (RunResult, error) {
	session, err := s.sessionToken(ctx, deviceID, token, false)
	if err != nil || owner == "" || session.Actor != "workbench:"+owner {
		return RunResult{}, ErrDeviceTargetLease
	}
	return s.executeWithBinding(ctx, flow, deviceID, session.Actor, session, false, flowOptions{confirmed: true, ephemeral: true})
}

// runWithLeaseOptions is the local-only form used by callers that need
// per-step hooks (for example an interactive session batch that halts at an
// action boundary for pause or steering). Remote targets keep their bounded
// per-action dispatch lane so a mid-batch pause never becomes inconsistent with
// the node's own session.
func (s *Service) runWithLeaseOptions(ctx context.Context, flow Flow, deviceID, actor, leaseToken string, opts flowOptions) (RunResult, error) {
	resolved, err := s.resolveDeviceID(deviceID)
	if err != nil {
		return RunResult{}, err
	}
	if s.remoteOperationTarget(resolved) {
		return RunResult{}, fmt.Errorf("per-step flow hooks are not available for a remote-hosted device")
	}
	return s.runWithOptions(ctx, flow, resolved, actor, leaseToken, opts)
}

func (s *Service) runWithOptions(ctx context.Context, flow Flow, deviceID, actor, leaseToken string, opts flowOptions) (RunResult, error) {
	var session Session
	if leaseToken != "" {
		routedSession, release, routed, err := s.sessionForRoutedOperation(ctx, deviceID, actor, leaseToken, routedFlowTTL)
		if err != nil {
			return RunResult{}, err
		}
		defer release()
		session = routedSession
		if routed {
			opts.routedLease = leaseToken
		}
	}
	return s.executeWithBinding(ctx, flow, deviceID, actor, session, false, opts)
}

func (s *Service) execute(ctx context.Context, flow Flow, deviceID, actor string, sess Session, releaseLease, confirmed bool) (RunResult, error) {
	return s.executeWithBinding(ctx, flow, deviceID, actor, sess, releaseLease, flowOptions{confirmed: confirmed})
}

func (s *Service) executeWithBinding(ctx context.Context, flow Flow, deviceID, actor string, sess Session, releaseLease bool, opts flowOptions) (RunResult, error) {
	if err := validateFlowConfirmation(flow, opts.confirmed); err != nil {
		return RunResult{}, err
	}
	transport, err := s.requireCurrentEffectRoute(deviceID, flow.Transport)
	if err != nil {
		return RunResult{}, err
	}
	// Adapter preflight can itself query the device. Implicit runs have no
	// session fence yet and must check the selected attachment directly.
	if sess.ID == "" {
		err = s.checkAttachment(ctx, deviceID, s.attachmentFor(deviceID))
	} else {
		err = s.checkLeaseAttachment(ctx, sess)
	}
	if err != nil {
		return RunResult{}, err
	}
	adapter, ok := s.strategyForEffect(deviceID, transport)
	if !ok {
		if transport == "" {
			return RunResult{}, fmt.Errorf("unknown device %q", deviceID)
		}
		return RunResult{}, fmt.Errorf("transport %q is unavailable for device %q; request usb or promote the device before requesting wireless", transport, deviceID)
	}
	if strings.TrimSpace(transport) == "" {
		if device, found := s.devices.Get(deviceID); found {
			transport = device.Transport
			if strings.EqualFold(transport, "wireless") && !s.hasTransportStrategy(deviceID) {
				transport = "usb"
			}
		}
	}
	adapter, transport, gaps := s.preflight(ctx, flow, deviceID, adapter, transport)
	if !gaps.Runnable {
		return RunResult{RunID: uuid.NewString(), Disposition: "capability_gap", Binding: opts.binding, Chapters: []Chapter{{ID: "preflight", Title: "Capability preflight", Disposition: "failed", Message: strings.Join(gaps.Gaps, "; ")}}}, nil
	}
	flow.Transport = transport
	if flow.AllowUnredactedCapture {
		if err := evidence.ValidateOptOut(actor); err != nil {
			return RunResult{}, err
		}
	}
	var localDesktopRelease *desktopLocalStrategy
	if sess.ID == "" {
		// The local signed desktop helper owns the exclusion lease created by
		// its claim. A flow on that strategy must reuse that exact lease instead
		// of acquiring a second, competing session on the same desktop.
		if local, ok := adapter.(*desktopLocalStrategy); ok {
			sess, err = local.AgentLease(ctx)
			if err != nil {
				return RunResult{}, err
			}
			localDesktopRelease = local
		} else {
			sess, err = s.AcquireContext(ctx, deviceID, actor, 10*time.Minute)
			if err != nil {
				return RunResult{}, err
			}
			releaseLease = true
		}
	}
	if releaseLease || localDesktopRelease != nil {
		defer func() {
			if localDesktopRelease != nil {
				localDesktopRelease.releaseClaim(ctx)
			}
			_, _ = s.ReleaseContext(ctx, sess.ID)
		}()
	}
	duration := flow.MaxDurationMS
	if duration <= 0 || duration > maxFlowDurationMS {
		duration = maxFlowDurationMS
	}
	runctx, finish, err := s.registerSessionOperation(ctx, sess, deviceID, time.Duration(duration)*time.Millisecond)
	if err != nil {
		return RunResult{}, err
	}
	defer finish()
	binding := opts.binding
	binding.DeviceID, binding.Transport, binding.LeaseID = deviceID, flow.Transport, sess.ID
	binding.ApplicationID, binding.ApplicationRevision = flow.ApplicationID, flow.ApplicationRevision
	r := &flowRun{service: s, flow: flow, deviceID: deviceID, actor: actor, session: sess, adapter: adapter, declaration: gaps.declaration, agentLaunchReadback: opts.agentLaunchReadback, routedLease: opts.routedLease, beforeStep: opts.beforeStep, afterStep: opts.afterStep,
		result:   RunResult{RunID: uuid.NewString(), Disposition: "passed", Binding: binding, Chapters: []Chapter{}, Resolutions: []Resolution{}, Evidence: []evidence.Reference{}},
		receipts: map[string]Step{}, recordings: map[string]activeFlowRecording{}}
	if err := r.unlock(runctx); err != nil {
		r.result.Disposition = "auth_failed"
		r.result.Chapters = append(r.result.Chapters, Chapter{ID: "authentication", Title: "Require unlocked device", Disposition: "failed", Message: err.Error()})
		r.restore(ctx)
		return r.result, nil
	}
	for index, step := range flow.Steps {
		if r.beforeStep != nil {
			if haltErr := r.beforeStep(step); haltErr != nil {
				chapter := Chapter{ID: step.ID, Title: step.Kind, Disposition: "not_executed", Message: haltErr.Error()}
				var halt *flowStepHalt
				if errors.As(haltErr, &halt) {
					if halt.Disposition != "" {
						chapter.Disposition = halt.Disposition
					}
					if halt.Message != "" {
						chapter.Message = halt.Message
					}
				}
				r.result.Chapters = append(r.result.Chapters, chapter)
				if r.result.Disposition == "passed" {
					r.result.Disposition = "stopped"
				}
				if r.afterStep != nil {
					r.afterStep(step, chapter)
				}
				break
			}
		}
		item := flowStep{flowRun: r, step: step, op: strategy.Operation(step.Kind), chapter: Chapter{ID: step.ID, Title: step.Kind, Disposition: "passed", Message: "completed"}}
		item.run(ctx, runctx)
		if r.webView != nil && (item.chapter.Disposition != "passed" || index+1 == len(flow.Steps) || strategy.Operation(flow.Steps[index+1].Kind).Route != strategy.RouteWebView) {
			if err := r.webView.Close(ctx); err != nil {
				r.result.Disposition, item.chapter.Disposition = "failed", "failed"
				item.chapter.Message = "WebView cleanup pending. Recover the attachment before retrying."
			}
			r.webView = nil
		}
		r.result.Chapters = append(r.result.Chapters, item.chapter)
		if r.afterStep != nil {
			r.afterStep(step, item.chapter)
		}
		if item.chapter.Disposition != "passed" {
			break
		}
	}
	r.cleanupRecordings(ctx)
	r.restore(ctx)
	if opts.ephemeral {
		return r.result, nil
	}
	// Publish only after owner attribution, all evidence, and cleanup are final.
	s.mu.Lock()
	s.runs[r.result.RunID] = r.result
	s.flowRuns[r.result.RunID] = flow
	s.runDevices[r.result.RunID] = deviceID
	s.mu.Unlock()
	if opts.afterPublish != nil {
		opts.afterPublish(r.result)
	}
	return r.result, nil
}

func (r *flowRun) checkRoutedLease(ctx context.Context) error {
	if r.routedLease == "" {
		return nil
	}
	if !r.service.routedLeaseHeld(ctx, r.deviceID, r.routedLease) {
		return fmt.Errorf("routed lease is no longer held")
	}
	return nil
}

func (r *flowRun) unlock(ctx context.Context) error {
	if err := r.checkRoutedLease(ctx); err != nil {
		return err
	}
	if !r.flow.RequireUnlocked && r.flow.AuthProfileID == "" {
		return nil
	}
	reader, ok := r.adapter.(strategy.StateReader)
	if !ok {
		return fmt.Errorf("strategy does not expose live lock-state verification")
	}
	state, err := reader.ReadState(ctx)
	if err != nil || (state.LockState != "locked" && state.LockState != "unlocked") {
		return fmt.Errorf("device lock state is unknown; flow stopped")
	}
	if state.LockState == "unlocked" {
		if r.flow.RestoreInitialState && !r.flow.SuppressActuation {
			r.prepareRestoration(state)
		}
		return nil
	}
	if r.flow.SuppressActuation {
		return fmt.Errorf("device is locked and preview cannot unlock it")
	}
	if r.flow.AuthProfileID == "" {
		return fmt.Errorf("device is locked and no authentication profile was supplied")
	}
	r.prepareRestoration(state)
	unlock, err := r.service.UnlockDevice(ctx, r.flow.AuthProfileID, r.deviceID, r.actor, r.session.LeaseToken)
	if err != nil {
		return fmt.Errorf("unlock precondition failed: %w", err)
	}
	if unlock.Outcome != authdomain.OutcomeUnlocked && unlock.Outcome != authdomain.OutcomeAlreadyUnlocked {
		return fmt.Errorf("unlock precondition failed: %s", unlock.Outcome)
	}
	return nil
}

func (r *flowRun) prepareRestoration(snapshot strategy.DeviceState) {
	restorer, ok := r.adapter.(strategy.StateRestorer)
	if !ok {
		return
	}
	r.baseline = mergeRestorationSnapshot(r.baseline, snapshot)
	if r.restorePrepared {
		return
	}
	r.restoration.Push("device-state", func(ctx context.Context) error {
		if err := r.service.checkAttachment(ctx, r.deviceID, r.session.Bridge); err != nil {
			return err
		}
		return restorer.RestoreState(ctx, r.baseline)
	})
	r.restorePrepared = true
}

func (r *flowRun) restore(ctx context.Context) {
	// Detach cancellation only. Cleanup must retain the original identity.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	r.result.Restoration = r.restoration.Restore(cleanup)
	for _, event := range r.result.Restoration {
		if event.Status == "failed" {
			r.result.Disposition = "failed"
			r.result.Chapters = append(r.result.Chapters, Chapter{ID: "restoration-" + event.Name, Title: "state restoration", Disposition: "failed", Message: event.Reason})
		}
	}
}
func mergeRestorationSnapshot(restorationState, snapshot strategy.DeviceState) strategy.DeviceState {
	if snapshot.LockState == "locked" {
		restorationState.LockState = snapshot.LockState
	}
	if snapshot.ScreenState == "on" || snapshot.ScreenState == "off" {
		restorationState.ScreenState = snapshot.ScreenState
	}
	if snapshot.Orientation != "" && restorationState.Orientation == "" {
		restorationState.Orientation = snapshot.Orientation
		restorationState.AutoRotate = snapshot.AutoRotate
		restorationState.RotationSettings = snapshot.RotationSettings
	}
	return restorationState
}

func validateFlowConfirmation(flow Flow, confirmed bool) error {
	for _, step := range flow.Steps {
		if strategy.Operation(step.Kind).Confirm && !confirmed {
			return fmt.Errorf("flow contains %s and requires explicit confirmation", step.Kind)
		}
	}
	return nil
}
