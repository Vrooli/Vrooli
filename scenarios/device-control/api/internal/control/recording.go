package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	authdomain "device-control/internal/auth"
	"device-control/internal/evidence"
	"device-control/strategy"

	"github.com/google/uuid"
)

// ExternalRecordingResult is the reference-only result returned to a ramp
// that interleaves native device verbs with a BAS WebView flow. The capture
// bytes remain in device-control's producer-owned evidence store.
type ExternalRecordingResult struct {
	Reference   evidence.Reference `json:"reference"`
	Path        string             `json:"path"`
	StartOffset int64              `json:"start_offset_ms"`
	EndOffset   int64              `json:"end_offset_ms"`
}

// ExternalRecordingInspection is a read-only owner snapshot. A process or
// artifact observation never clears an uncertain stop outcome.
type ExternalRecordingInspection struct {
	HandleID            string    `json:"handle_id"`
	OwnerState          string    `json:"owner_state"`
	ProcessState        string    `json:"process_state"`
	ArtifactAvailable   bool      `json:"artifact_available"`
	RecoveredEvidenceID string    `json:"recovered_evidence_id,omitempty"`
	ObservedAt          time.Time `json:"observed_at"`
	Reason              string    `json:"reason,omitempty"`
}

// ReviewRecordingResult is the durable, producer-owned review copy built
// from the chapter recordings of one leased journey.
type ReviewRecordingResult struct {
	Reference evidence.Reference `json:"reference"`
	Path      string             `json:"path"`
}

// CaptureRequest uses the same evidence and lease owner as ordinary flows.
// Recording is bounded so a single request can own its complete lifecycle.
type CaptureRequest struct {
	Device       string `json:"device"`
	Actor        string `json:"actor"`
	Kind         string `json:"kind"`
	Seconds      int    `json:"seconds,omitempty"`
	Package      string `json:"package,omitempty"`
	RequireAudio bool   `json:"require_audio,omitempty"`
	// Wake brings a sleeping or locked screen up before a screenshot or
	// recording. Home also returns to the launcher; it may change the foreground
	// application, so it is opt-in.
	Wake bool `json:"wake,omitempty"`
	Home bool `json:"home,omitempty"`
}

const (
	maxCaptureRecordingSeconds  = 60
	captureRecordingStopTimeout = int64(30_000)
	// Run restores the original state with a separate 25-second bounded context.
	captureRecordingRunMargin = int64(25_000)
)

// captureRecordingSchedule derives each bounded step timeout from the requested
// recording duration. The maximum includes audio consent startup, optional
// screen preparation/restoration, and stop/finalization so a 60-second request
// cannot be cut short by the one-call flow deadline.
func captureRecordingSchedule(seconds int, requireAudio, prepare, home bool) (startTimeoutMS, waitTimeoutMS, stopTimeoutMS, flowTimeoutMS int64) {
	startTimeoutMS = 15_000
	if requireAudio {
		// Android's MediaProjection and RECORD_AUDIO prompts are operator-owned.
		// This is a bounded wait only; the service does not approve prompts.
		startTimeoutMS = 65_000
	}
	waitTimeoutMS = int64(seconds+3) * 1000
	stopTimeoutMS = captureRecordingStopTimeout
	prepareTimeoutMS := int64(0)
	if prepare {
		prepareTimeoutMS = 15_000 // wake
		if home {
			prepareTimeoutMS += 15_000
		}
	}
	flowTimeoutMS = startTimeoutMS + waitTimeoutMS + stopTimeoutMS + prepareTimeoutMS + captureRecordingRunMargin
	return startTimeoutMS, waitTimeoutMS, stopTimeoutMS, flowTimeoutMS
}

func minimumCapturedDurationMS(requestedSeconds int) int64 {
	return int64(requestedSeconds) * 900
}

func requestedCaptureDurationMS(requestedSeconds int) int64 {
	return int64(requestedSeconds) * 1000
}

// persistRecordingEvidence is shared by one-call capture, authored flows, and
// interleaved external recordings so every retained clip gets the same typed
// content, timing, audio, and drop-accounting report.
func (s *Service) persistRecordingEvidence(ctx context.Context, artifact strategy.RecordingArtifact, actor, deviceID, leaseID, transport, strategyID string, class evidence.ClaimClass, captureStartedAt time.Time, redactSensitive, allowUnredacted bool) (evidence.Reference, error) {
	strategyID = firstNonEmpty(strategyID, "unknown")
	if captureStartedAt.IsZero() {
		captureStartedAt = time.Now().UTC()
	} else {
		captureStartedAt = captureStartedAt.UTC()
	}
	redacted, err := evidence.CaptureWithPolicy(artifact.Bytes, "video/mp4", evidence.DefaultPolicy, redactSensitive, allowUnredacted, actor, nil)
	if err != nil {
		return evidence.Reference{}, err
	}
	frameCount, duration, effectiveFPS, err := evidence.MeasureVideo(redacted.Bytes)
	if err != nil {
		return evidence.Reference{}, err
	}
	videoWidth, videoHeight, err := evidence.InspectVideoDimensions(redacted.Bytes)
	if err != nil {
		return evidence.Reference{}, err
	}
	if artifact.Method == "screenshot-fallback" && artifact.EffectiveFPS > 0 && artifact.EffectiveFPS < effectiveFPS {
		effectiveFPS = artifact.EffectiveFPS
	}
	if class == "" {
		class = evidence.ClaimTransition
	}
	id := uuid.NewString()
	ref, err := evidence.NewClaimedVideoReference(id, redacted.Bytes, redacted, artifact.Method, effectiveFPS, class)
	if err != nil {
		return evidence.Reference{}, err
	}
	if err := s.persistRecording(ctx, id, redacted.Bytes, deviceID, leaseID); err != nil {
		return evidence.Reference{}, err
	}
	verifiedAt := time.Now().UTC()
	frameCountValue, durationMS, fpsValue := frameCount, duration.Milliseconds(), effectiveFPS
	requestToVerified := verifiedAt.Sub(captureStartedAt).Milliseconds()
	if requestToVerified < 0 {
		requestToVerified = 0
	}
	report := evidence.CaptureReport{
		TargetClass: captureTargetClass(s, deviceID, strategyID), Source: strategyID, Transport: transport,
		Width: videoWidth, Height: videoHeight,
		RequestToVerifiedMS: &requestToVerified, VerificationStage: "evidence_persisted",
		FrameCount: &frameCountValue, DurationMS: &durationMS, EffectiveFPS: &fpsValue,
		AudioPreRollMS: artifact.AudioPreRollMS, AudioMetricsStatus: artifact.AudioMetricsStatus,
		AudioMetricsReason: artifact.AudioMetricsReason, AudioRMSDBFS: artifact.AudioRMSDBFS,
		AudioPeakSample: artifact.AudioPeakSample, DropAccounting: "unknown",
		DropReason: "encoded artifact has no source-frame counter; source drops were not measured",
	}
	if artifact.PrimaryDropCounterSource != "" || artifact.PrimaryDropCounterScope != "" || artifact.SourceFrames != nil || artifact.DroppedFrames != nil {
		report.DropAccounting = "measured"
		report.DropReason = ""
		report.DropCounterSource = artifact.PrimaryDropCounterSource
		report.DropCounterScope = artifact.PrimaryDropCounterScope
		report.SourceFrames = artifact.SourceFrames
		report.DroppedFrames = artifact.DroppedFrames
	}
	if counters := artifact.AuxiliarySamplerCounters; counters != nil {
		report.AuxiliarySampler = &evidence.SamplerCounters{Source: counters.Source, Scope: counters.Scope, WindowStartedAt: counters.WindowStartedAt, WindowEndedAt: counters.WindowEndedAt, Attempts: counters.Attempts, CommandFailures: counters.CommandFailures, RejectedFrames: counters.RejectedFrames, AcceptedFrames: counters.AcceptedFrames, ThinnedFrames: counters.ThinnedFrames, RetainedFrames: counters.RetainedFrames}
	}
	encodedTimeline, timelineErr := evidence.MeasureVideoTimeline(redacted.Bytes)
	if timelineErr != nil {
		reason := "encoded presentation timestamps unavailable: " + timelineErr.Error()
		report.EncodedTimeline = &evidence.VideoTimeline{Accounting: "unknown", Reason: reason, AudioVideoOffsetAccounting: "unknown", AudioVideoOffsetReason: reason}
	} else {
		report.EncodedTimeline = &encodedTimeline
	}
	if err := evidence.ValidateCaptureReport(report); err != nil {
		return evidence.Reference{}, err
	}
	ref.Capture = &report
	return ref, nil
}

func (s *Service) Capture(ctx context.Context, request CaptureRequest) (RunResult, error) {
	return s.capture(ctx, request, true, time.Now().UTC())
}

func (s *Service) capture(ctx context.Context, request CaptureRequest, allowWirelessRecovery bool, requestStartedAt time.Time) (RunResult, error) {
	kind := strings.ToLower(strings.TrimSpace(request.Kind))
	if kind != "screenshot" && kind != "recording" && kind != "logs" && kind != "console" && kind != "network" {
		return RunResult{}, fmt.Errorf("capture kind must be screenshot, recording, logs, console, or network")
	}
	if kind == "recording" && (request.Seconds < 1 || request.Seconds > maxCaptureRecordingSeconds) {
		return RunResult{}, fmt.Errorf("recording duration must be between 1 and %d seconds", maxCaptureRecordingSeconds)
	}
	if request.RequireAudio && kind != "recording" {
		return RunResult{}, fmt.Errorf("audio is available only for recording")
	}
	if kind == "logs" && strings.TrimSpace(request.Package) == "" {
		return RunResult{}, fmt.Errorf("application logs require an exact package")
	}
	device, err := s.resolveExactOrUniqueDevice(ctx, request.Device)
	if err != nil {
		return RunResult{}, err
	}
	if kind == "console" || kind == "network" {
		return RunResult{Disposition: "no_evidence", Binding: RunBinding{DeviceID: device.ID}, Chapters: []Chapter{{ID: "capture", Title: kind, Disposition: "unavailable", Message: "Direct device capture is unavailable; a debuggable WebView may be inspected through the WebView attachment and browser workflow. No conclusion about events is possible."}}}, nil
	}
	prepare := (request.Home || request.Wake) && (kind == "screenshot" || kind == "recording")
	profiles := device.Transports
	if len(profiles) == 0 {
		profiles = []strategy.DeviceTransport{{Name: device.Transport}}
	} else if preferred := strings.TrimSpace(device.Transport); preferred != "" {
		for i := range profiles {
			if strings.EqualFold(profiles[i].Name, preferred) {
				ordered := make([]strategy.DeviceTransport, 0, len(profiles))
				ordered = append(ordered, profiles[i])
				for j := range profiles {
					if j != i {
						ordered = append(ordered, profiles[j])
					}
				}
				profiles = ordered
				break
			}
		}
	}
	transport := ""
	found := false
	wirelessRouteUnavailable := false
	for _, profile := range profiles {
		currentTransport, routeErr := s.requireCurrentEffectRoute(device.ID, profile.Name)
		if routeErr != nil {
			if strings.EqualFold(profile.Name, "wireless") {
				wirelessRouteUnavailable = true
			}
			continue
		}
		candidate, ok := s.strategyForFlow(device.ID, currentTransport)
		if !ok {
			continue
		}
		var declaration strategy.Declaration
		var probeErr error
		if prober, ok := candidate.(strategy.CaptureDescriber); ok {
			declaration, probeErr = prober.DescribeCapture(ctx, kind)
		} else {
			declaration, probeErr = candidate.Describe(ctx)
		}
		if probeErr != nil || declaration.Status != strategy.StatusAvailable {
			continue
		}
		if kind == "screenshot" {
			_, supported := candidate.(strategy.Observer)
			if !supported || declaration.Capabilities[strategy.CapScreenshot].Status != strategy.StatusAvailable {
				continue
			}
		} else if kind == "recording" {
			_, supported := candidate.(strategy.SessionRecorder)
			if !supported || (declaration.Capabilities[strategy.CapNativeRecording].Status != strategy.StatusAvailable && declaration.Capabilities[strategy.CapScreenRecording].Status != strategy.StatusAvailable) {
				continue
			}
			if request.RequireAudio {
				if _, ok := candidate.(strategy.AudioSessionRecorder); !ok || declaration.Capabilities[strategy.CapRecordingAudio].Status != strategy.StatusAvailable {
					continue
				}
			}
		} else {
			_, supported := candidate.(strategy.ApplicationLogReader)
			if !supported || declaration.Capabilities[strategy.CapDeviceLogs].Status != strategy.StatusAvailable {
				continue
			}
		}
		transport, found = profile.Name, true
		break
	}
	if !found {
		if allowWirelessRecovery && wirelessRouteUnavailable && s.recoverWirelessBeforeUse(ctx, device.ID) {
			return s.capture(ctx, request, false, requestStartedAt)
		}
		message := "no available transport provides this capture"
		if request.RequireAudio {
			message = "no available transport provides recording with audio"
		}
		return RunResult{Disposition: "capability_gap", Binding: RunBinding{DeviceID: device.ID}, Chapters: []Chapter{{ID: "capture", Title: kind, Disposition: "unavailable", Message: message}}, NextActions: s.captureGapNextActions(ctx, device, kind)}, nil
	}
	flow := Flow{ID: "capture-" + uuid.NewString(), Name: kind + " capture", Transport: transport, RedactSensitiveContent: kind == "logs", MaxDurationMS: 65000, RestoreInitialState: prepare, RequestStartedAt: requestStartedAt}
	if prepare {
		// Keep wake, optional home, capture, and restoration inside one leased
		// flow. If Android is locked, use only the active credential profile
		// whose last outcome does not indicate a bad or missing credential.
		flow.RequireUnlocked = true
		if s.auth != nil {
			if profile, reason := authdomain.UnlockCandidate(s.auth.List(ctx), device.ID); reason == "" {
				flow.AuthProfileID = profile.ID
			}
		}
		flow.Steps = append(flow.Steps, Step{ID: "wake", Kind: "screen", Target: "wake", RequiredCapabilities: []string{strategy.CapScreenControl}, TimeoutMS: 15000})
		if request.Home {
			// Capture's Home option navigates to the launcher for this one flow.
			// home-set changes the device's default launcher and requires a target
			// plus readback arguments, so it is not appropriate here.
			flow.Steps = append(flow.Steps, Step{ID: "home", Kind: "key", Target: "HOME", RequiredCapabilities: []string{strategy.CapInput}, TimeoutMS: 15000})
		}
	}
	if kind == "screenshot" {
		flow.Steps = append(flow.Steps, Step{ID: "capture", Kind: "observe", RequiredCapabilities: []string{strategy.CapScreenshot}, TimeoutMS: 20000})
	} else if kind == "recording" {
		startTimeoutMS, waitTimeoutMS, stopTimeoutMS, flowTimeoutMS := captureRecordingSchedule(request.Seconds, request.RequireAudio, prepare, request.Home)
		flow.MaxDurationMS = flowTimeoutMS
		flow.Steps = append(flow.Steps, Step{ID: "record", Kind: "recording-start", TimeoutMS: startTimeoutMS, Arguments: map[string]any{"require_audio": request.RequireAudio}}, Step{ID: "duration", Kind: "wait", TimeoutMS: waitTimeoutMS, Arguments: map[string]any{"settle_ms": float64(requestedCaptureDurationMS(request.Seconds))}}, Step{ID: "stop", Kind: "recording-stop", Target: "record", TimeoutMS: stopTimeoutMS, Arguments: map[string]any{"minimum_duration_ms": float64(minimumCapturedDurationMS(request.Seconds))}})
	} else {
		flow.Steps = append(flow.Steps, Step{ID: "logs", Kind: "device-logs", RequiredCapabilities: []string{strategy.CapDeviceLogs}, TimeoutMS: 10000, Arguments: map[string]any{"package": strings.TrimSpace(request.Package)}})
	}
	result, err := s.Run(ctx, flow, device.ID, firstNonEmpty(strings.TrimSpace(request.Actor), "device-capture"))
	if result.Disposition != "passed" {
		result.NextActions = captureFailureNextActions(device, result.Chapters, s.unlockSetupAction(ctx, device))
	}
	return result, err
}

// prepareScreen is used by install and app-launch operations that intentionally
// leave the requested app ready on screen. Capture uses a flow-owned wake step
// so its original screen state is restored after evidence collection.
func (s *Service) prepareScreen(ctx context.Context, device Device, request CaptureRequest) []Chapter {
	result, err := s.Screen(ctx, ScreenRequest{Device: device.ID, Actor: request.Actor, Operation: "ready", Home: request.Home})
	var outcome *OperationOutcome
	for i := range result.Outcomes {
		if result.Outcomes[i].Action == "ready" {
			copyOfOutcome := result.Outcomes[i]
			outcome = &copyOfOutcome
			break
		}
	}
	if err != nil {
		return []Chapter{{ID: "prepare", Title: "wake screen", Disposition: "skipped", Message: err.Error(), Outcome: outcome}}
	}
	return []Chapter{{ID: "prepare", Title: "wake screen", Disposition: "passed", Message: fmt.Sprintf("screen %s via %s", result.After.ScreenState, result.Transport), Outcome: outcome}}
}

func (s *Service) StartExternalRecording(ctx context.Context, deviceID, actor, leaseToken string, requestedTransport ...string) (strategy.RecordingHandle, error) {
	session, err := s.sessionForLease(ctx, deviceID, leaseToken)
	if err != nil {
		return strategy.RecordingHandle{}, err
	}
	transport := ""
	if len(requestedTransport) > 0 {
		transport = strings.TrimSpace(requestedTransport[0])
	}
	if transport == "" {
		if record, found := s.devices.Get(deviceID); found {
			transport = record.Transport
		}
		if transport == "" {
			transport = "usb"
		}
	}
	var routeErr error
	transport, routeErr = s.requireCurrentEffectRoute(deviceID, transport)
	if routeErr != nil {
		return strategy.RecordingHandle{}, routeErr
	}
	strat, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return strategy.RecordingHandle{}, fmt.Errorf("unknown or unavailable device %q", deviceID)
	}
	recorder, ok := strat.(strategy.SessionRecorder)
	if !ok {
		return strategy.RecordingHandle{}, &strategy.AvailabilityError{Reason: "device strategy does not expose screen recording", NextAction: "Use a device strategy that declares screen recording."}
	}
	handle, err := recorder.StartRecording(ctx, strategy.ClaimTransition)
	if err != nil {
		return strategy.RecordingHandle{}, err
	}
	s.mu.Lock()
	s.externalRecordings[handle.ID] = externalRecording{DeviceID: deviceID, LeaseID: session.ID, Actor: actor, Transport: transport, StrategyID: strat.ID(), Recorder: recorder, Handle: handle}
	s.mu.Unlock()
	return handle, nil
}

func (s *Service) StopExternalRecording(ctx context.Context, deviceID, actor, leaseToken, handleID string) (result ExternalRecordingResult, retErr error) {
	if _, err := s.sessionForLease(ctx, deviceID, leaseToken); err != nil {
		return ExternalRecordingResult{}, err
	}
	s.mu.Lock()
	recording, ok := s.externalRecordings[handleID]
	if !ok || recording.DeviceID != deviceID {
		s.mu.Unlock()
		return ExternalRecordingResult{}, fmt.Errorf("recording %q is not active for device %q", handleID, deviceID)
	}
	closing, admitted := recording.State.beginClose()
	if !admitted {
		s.mu.Unlock()
		if recording.Recovered != nil {
			return *recording.Recovered, fmt.Errorf("recording %q stop outcome uncertain; automatic replay is unavailable", handleID)
		}
		return ExternalRecordingResult{}, fmt.Errorf("recording %q stop is in progress or its outcome uncertain; automatic replay is unavailable", handleID)
	}
	recording.State = closing
	s.externalRecordings[handleID] = recording
	s.mu.Unlock()
	// The recorder can consume its native handle before returning an error.
	// Keep that unresolved owner state and never replay an ambiguous stop.
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		next, removed := recording.State.closeResult(retErr)
		if removed {
			delete(s.externalRecordings, handleID)
		} else {
			recording.State = next
			if result.Reference.ID != "" {
				copy := result
				recording.Recovered = &copy
			}
			s.externalRecordings[handleID] = recording
		}
	}()
	if strings.TrimSpace(actor) == "" {
		actor = recording.Actor
	}
	artifact, stopErr := recording.Recorder.StopRecording(ctx, recording.Handle)
	if stopErr != nil {
		defer func() {
			if !errors.Is(retErr, stopErr) {
				retErr = errors.Join(retErr, fmt.Errorf("recording stop outcome uncertain: %w", stopErr))
			}
		}()
	}
	if stopErr != nil && len(artifact.Bytes) == 0 {
		return ExternalRecordingResult{}, fmt.Errorf("recording stop outcome uncertain: %w", stopErr)
	}
	// A recorder may produce an artifact and separately fail restoration. Use
	// the normal evidence storage path before reporting both.
	class := evidence.ClaimClass(artifact.ClaimClass)
	if class == "" {
		class = evidence.ClaimTransition
	}
	ref, err := s.persistRecordingEvidence(ctx, artifact, actor, deviceID, recording.LeaseID, recording.Transport, recording.StrategyID, class, recording.Handle.StartedAt, false, false)
	if err != nil {
		return ExternalRecordingResult{}, fmt.Errorf("persist external recording: %w", err)
	}
	// A successor lease may stop an abandoned handle for cleanup. Its output
	// remains attributed to the lease that started the recording.
	end := int64(0)
	if ref.Capture != nil && ref.Capture.DurationMS != nil {
		end = *ref.Capture.DurationMS
	}
	if end <= 0 {
		end = time.Since(recording.Handle.StartedAt).Milliseconds()
	}
	if end < 0 {
		end = 0
	}
	path, err := s.artifactPath(ctx, ref.ID)
	if err != nil {
		return ExternalRecordingResult{}, fmt.Errorf("resolve external recording path: %w", err)
	}
	if !filepath.IsAbs(path) {
		return ExternalRecordingResult{}, fmt.Errorf("external recording path is not absolute")
	}
	result = ExternalRecordingResult{Reference: ref, Path: path, StartOffset: 0, EndOffset: end}
	if stopErr != nil {
		return result, fmt.Errorf("recording stop outcome uncertain: %w", stopErr)
	}
	return result, nil
}

// InspectExternalRecording reads one retained recording owner through its
// strategy and never replays StopRecording or changes lifecycle inventory.
func (s *Service) InspectExternalRecording(ctx context.Context, deviceID, leaseToken, handleID string) (ExternalRecordingInspection, error) {
	if _, err := s.sessionForLease(ctx, deviceID, leaseToken); err != nil {
		return ExternalRecordingInspection{}, err
	}
	s.mu.Lock()
	recording, ok := s.externalRecordings[handleID]
	if !ok || recording.DeviceID != deviceID {
		s.mu.Unlock()
		return ExternalRecordingInspection{}, fmt.Errorf("recording %q is not retained for device %q", handleID, deviceID)
	}
	inspection := ExternalRecordingInspection{HandleID: handleID, OwnerState: "active", ProcessState: "unknown", ObservedAt: time.Now().UTC()}
	switch recording.State {
	case stateUncertain:
		inspection.OwnerState = "uncertain"
	case stateClosing:
		inspection.OwnerState = "stopping"
	}
	if recording.State == stateClosing {
		inspection.Reason = "the owner stop request has not returned"
		if recording.Recovered != nil {
			inspection.RecoveredEvidenceID = recording.Recovered.Reference.ID
		}
		s.mu.Unlock()
		return inspection, nil
	}
	if recording.Recovered != nil {
		inspection.RecoveredEvidenceID = recording.Recovered.Reference.ID
	}
	inspector, supported := recording.Recorder.(strategy.RecordingInspector)
	s.mu.Unlock()
	if !supported {
		inspection.Reason = "recording strategy does not expose read-only native status"
		return inspection, nil
	}
	native, err := inspector.InspectRecording(ctx, recording.Handle)
	if err != nil {
		inspection.Reason = "recording strategy could not verify native process or artifact state"
		return inspection, nil
	}
	inspection.ProcessState = native.State
	inspection.ArtifactAvailable = native.ArtifactAvailable
	inspection.ObservedAt = native.ObservedAt
	inspection.Reason = native.Reason
	return inspection, nil
}

// FinalizeReviewRecording concatenates already-retained chapter recordings.
// It is deliberately a continuation of the same device-control recording
// mechanism: callers cannot provide arbitrary paths or raw bytes, only
// producer-issued evidence ids whose content and provenance match the lease.
func (s *Service) FinalizeReviewRecording(ctx context.Context, deviceID, actor, leaseToken string, referenceIDs []string) (ReviewRecordingResult, error) {
	session, err := s.sessionForLease(ctx, deviceID, leaseToken)
	if err != nil {
		return ReviewRecordingResult{}, err
	}
	if len(referenceIDs) == 0 {
		return ReviewRecordingResult{}, fmt.Errorf("review recording requires at least one chapter reference")
	}
	workDir, err := os.MkdirTemp("", "device-control-review-")
	if err != nil {
		return ReviewRecordingResult{}, fmt.Errorf("create review recording workspace: %w", err)
	}
	defer os.RemoveAll(workDir)
	inputs := make([]string, 0, len(referenceIDs))
	audioTracks := make([]bool, 0, len(referenceIDs))
	audioCount := 0
	for index, id := range referenceIDs {
		data, kind, readErr := s.ArtifactContext(ctx, id)
		if readErr != nil {
			return ReviewRecordingResult{}, fmt.Errorf("read chapter recording %q: %w", id, readErr)
		}
		if err := s.verifyRecordingProvenance(ctx, id, data, deviceID, session.ID); err != nil {
			return ReviewRecordingResult{}, err
		}
		// Artifact kinds are currently kept in memory, so retained recordings
		// lose their kind when the service restarts. Validate those bytes as a
		// video rather than rejecting a recoverable producer-owned artifact.
		if kind == "" {
			if _, _, _, probeErr := evidence.MeasureVideo(data); probeErr != nil {
				return ReviewRecordingResult{}, fmt.Errorf("chapter evidence %q has no retained kind and is not a readable video: %w", id, probeErr)
			}
		} else if kind != "video" {
			return ReviewRecordingResult{}, fmt.Errorf("chapter evidence %q is %q, not video", id, kind)
		}
		hasAudio, audioErr := evidence.InspectAudioTrack(data)
		if audioErr != nil {
			return ReviewRecordingResult{}, fmt.Errorf("inspect audio in chapter %q: %w", id, audioErr)
		}
		audioTracks = append(audioTracks, hasAudio)
		if hasAudio {
			audioCount++
		}
		path := filepath.Join(workDir, fmt.Sprintf("chapter-%04d.mp4", index))
		if writeErr := os.WriteFile(path, data, 0o600); writeErr != nil {
			return ReviewRecordingResult{}, fmt.Errorf("write chapter recording %q: %w", id, writeErr)
		}
		inputs = append(inputs, path)
	}
	outputPath := filepath.Join(workDir, "review.mp4")
	args := []string{"-y", "-loglevel", "error"}
	filters := make([]string, 0, len(inputs))
	for index, input := range inputs {
		args = append(args, "-i", input)
		filters = append(filters, fmt.Sprintf("[%d:v]scale=720:1280:force_original_aspect_ratio=decrease,pad=720:1280:(ow-iw)/2:(oh-ih)/2,setsar=1[v%d]", index, index))
		if audioCount > 0 {
			if audioTracks[index] {
				filters = append(filters, fmt.Sprintf("[%d:a:0]aresample=48000:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo[a%d]", index, index))
			} else {
				data, readErr := os.ReadFile(input)
				if readErr != nil {
					return ReviewRecordingResult{}, fmt.Errorf("read silent chapter duration: %w", readErr)
				}
				_, duration, _, measureErr := evidence.MeasureVideo(data)
				if measureErr != nil {
					return ReviewRecordingResult{}, fmt.Errorf("measure silent chapter duration: %w", measureErr)
				}
				filters = append(filters, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=duration=%.6f,asetpts=PTS-STARTPTS[a%d]", duration.Seconds(), index))
			}
		}
	}
	labels := make([]string, 0, len(inputs))
	for index := range inputs {
		labels = append(labels, fmt.Sprintf("[v%d]", index))
		if audioCount > 0 {
			labels = append(labels, fmt.Sprintf("[a%d]", index))
		}
	}
	audioOutputs := 0
	if audioCount > 0 {
		audioOutputs = 1
	}
	filter := strings.Join(filters, ";") + ";" + strings.Join(labels, "") + fmt.Sprintf("concat=n=%d:v=1:a=%d[outv]", len(inputs), audioOutputs)
	if audioCount > 0 {
		filter += "[outa]"
	}
	args = append(args, "-filter_complex", filter, "-map", "[outv]")
	if audioCount > 0 {
		args = append(args, "-map", "[outa]", "-c:a", "aac")
	}
	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", outputPath)
	if combined, runErr := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); runErr != nil {
		return ReviewRecordingResult{}, fmt.Errorf("concatenate chapter recordings: %w (%s)", runErr, strings.TrimSpace(string(combined)))
	}
	combined, err := os.ReadFile(outputPath)
	if err != nil {
		return ReviewRecordingResult{}, fmt.Errorf("read review recording: %w", err)
	}
	redacted, err := evidence.CaptureWithPolicy(combined, "video/mp4", evidence.DefaultPolicy, false, false, actor, nil)
	if err != nil {
		return ReviewRecordingResult{}, fmt.Errorf("redact review recording: %w", err)
	}
	_, _, fps, err := evidence.MeasureVideo(redacted.Bytes)
	if err != nil {
		return ReviewRecordingResult{}, fmt.Errorf("measure review recording: %w", err)
	}
	id := uuid.NewString()
	ref, err := evidence.NewClaimedVideoReference(id, redacted.Bytes, redacted, "chapter-concat", fps, evidence.ClaimTransition)
	if err != nil {
		return ReviewRecordingResult{}, fmt.Errorf("validate review recording: %w", err)
	}
	if audioCount > 0 && (ref.AudioTrackPresent == nil || !*ref.AudioTrackPresent) {
		return ReviewRecordingResult{}, fmt.Errorf("review recording audio track is absent or could not be verified")
	}
	if audioCount == 0 {
		ref.AudioTrackCoverage = "no_chapters"
	} else if audioCount == len(inputs) {
		ref.AudioTrackCoverage = "all_chapters"
	} else {
		ref.AudioTrackCoverage = "some_chapters"
	}
	if err := s.persistRecording(ctx, id, redacted.Bytes, deviceID, session.ID); err != nil {
		return ReviewRecordingResult{}, err
	}
	path, err := s.artifactPath(ctx, id)
	if err != nil {
		return ReviewRecordingResult{}, fmt.Errorf("resolve review recording path: %w", err)
	}
	if !filepath.IsAbs(path) {
		return ReviewRecordingResult{}, fmt.Errorf("review recording path is not absolute")
	}
	return ReviewRecordingResult{Reference: ref, Path: path}, nil
}
