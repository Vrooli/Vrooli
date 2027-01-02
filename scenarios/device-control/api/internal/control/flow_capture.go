package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (e *flowStep) captureStart(start time.Time) time.Time {
	if !e.flow.RequestStartedAt.IsZero() {
		return e.flow.RequestStartedAt
	}
	return start
}

func (e *flowStep) retain(ref evidence.Reference) error {
	e.result.Evidence = append(e.result.Evidence, ref)
	e.redactionVerified = ref.RedactionVerified
	out := e.outcome()
	out.ObservationStatus, out.ObservationSource, out.ObservedState = "persisted", "evidence-store", ref.ID
	out.CausalityStatus = "not_applicable"
	if ref.Disposition == evidence.DispositionDegraded {
		out.PostconditionStatus = "failed"
		return &strategy.EvidenceUnavailableError{Reason: ref.DispositionReason}
	}
	out.PostconditionStatus = "verified"
	return nil
}

func (e *flowStep) observe(ctx context.Context) error {
	out := e.outcome()
	out.DispatchStatus = "not_applicable"
	started := e.captureStart(time.Now().UTC())
	frame, err := e.adapter.(strategy.Observer).Observe(ctx)
	if err != nil {
		out.ObservationStatus, out.PostconditionStatus = "unavailable", "unavailable"
		return err
	}
	out.ObservationSource, out.ObservedState = "Observer", "frame"
	width, height, err := evidence.VerifyImageDimensions(frame.Bytes, frame.Width, frame.Height)
	if err != nil {
		return err
	}
	img, err := evidence.CaptureWithPolicy(frame.Bytes, frame.MediaType, evidence.DefaultPolicy, e.flow.RedactSensitiveContent, e.flow.AllowUnredactedCapture, e.actor, sensitiveRegions(e.step))
	if err != nil {
		return err
	}
	ref, err := evidence.NewReference(uuid.NewString(), img.Bytes, img)
	if err != nil {
		return err
	}
	if err = e.service.persistArtifact(ctx, ref.ID, img.Bytes, "image"); err != nil {
		return err
	}
	verified := time.Now().UTC()
	elapsed := verified.Sub(started).Milliseconds()
	report := evidence.CaptureReport{
		TargetClass: captureTargetClass(e.service, e.deviceID, e.adapter.ID()), Source: e.adapter.ID(), Transport: e.flow.Transport, Width: width, Height: height,
		RequestToVerifiedMS: &elapsed, VerificationStage: "evidence_persisted", DropAccounting: "not_applicable",
	}
	switch {
	case frame.Timestamp.IsZero():
		report.FreshnessStatus, report.FreshnessReason = "unknown", "observer supplied no capture timestamp"
	case frame.Timestamp.After(verified):
		report.FreshnessStatus, report.FreshnessReason = "unknown", "observer timestamp is later than verification clock"
	default:
		freshness := verified.Sub(frame.Timestamp).Milliseconds()
		report.CaptureAt, report.FreshnessMS, report.FreshnessStatus = &frame.Timestamp, &freshness, "measured"
	}
	if err = evidence.ValidateCaptureReport(report); err != nil {
		return err
	}
	ref.Capture = &report
	e.previousFrame, e.lastFrame = e.lastFrame, append([]byte(nil), img.Bytes...)
	return e.retain(ref)
}

func (e *flowStep) readClipboard(ctx context.Context) error {
	// Preserve a presence check only. Clipboard bytes never enter evidence.
	var output []byte
	if err := e.actuate(ctx, strategy.Actuation{Action: e.step.Kind, Output: &output}); err != nil {
		return err
	}
	if len(output) == 0 {
		return fmt.Errorf("clipboard-read produced no output")
	}
	return nil
}

func (e *flowStep) logs(ctx context.Context) error {
	var output []byte
	pkg, _ := e.step.Arguments["package"].(string)
	if reader, ok := e.adapter.(strategy.ApplicationLogReader); ok && e.step.Kind == "device-logs" && pkg != "" && e.step.Target == "" {
		e.outcome().DispatchStatus = "not_applicable"
		data, err := reader.ReadApplicationLogs(ctx, pkg)
		if err != nil {
			return err
		}
		output = data
	} else {
		component, _ := e.step.Arguments["component"].(string)
		tag, _ := e.step.Arguments["tag"].(string)
		priority, _ := e.step.Arguments["priority"].(string)
		if err := e.actuate(ctx, strategy.Actuation{Action: e.step.Kind, Value: e.step.Target, Package: pkg, Component: component, LogTag: tag, LogPriority: priority, Output: &output}); err != nil {
			return err
		}
	}
	if len(output) == 0 {
		if e.step.Kind == "device-logs" {
			return &strategy.EvidenceUnavailableError{Reason: "No application log entries were available in the bounded snapshot."}
		}
		return fmt.Errorf("%s produced no output", e.step.Kind)
	}
	data, err := evidence.CaptureWithPolicy(output, "text/plain", evidence.DefaultPolicy, e.flow.RedactSensitiveContent, e.flow.AllowUnredactedCapture, e.actor, nil)
	if err != nil {
		return err
	}
	ref, err := evidence.NewLogReference(uuid.NewString(), data.Bytes, data)
	if err != nil {
		return err
	}
	if err = e.service.persistArtifact(ctx, ref.ID, data.Bytes, "log"); err != nil {
		return err
	}
	return e.retain(ref)
}

type activeFlowRecording struct {
	recorder strategy.SessionRecorder
	handle   strategy.RecordingHandle
	audio    bool
}

func (e *flowStep) recording(ctx context.Context) error {
	if e.step.Kind == "recording-start" {
		class := strategy.ClaimClass(claimClassForStep(e.step))
		audio, _ := e.step.Arguments["require_audio"].(bool)
		active := activeFlowRecording{recorder: e.adapter.(strategy.SessionRecorder), audio: audio}
		err := e.dispatch(ctx, func() error {
			var err error
			if audio {
				active.handle, err = e.adapter.(strategy.AudioSessionRecorder).StartRecordingWithAudio(ctx, class)
			} else {
				active.handle, err = active.recorder.StartRecording(ctx, class)
			}
			return err
		})
		if err == nil {
			e.recordings[e.step.ID] = active
		}
		return err
	}
	key := e.step.Target
	active, ok := e.recordings[key]
	if !ok {
		return fmt.Errorf("recording %q is not active", key)
	}
	var artifact strategy.RecordingArtifact
	err := e.dispatch(ctx, func() error {
		// Stop can consume a native handle even on error. Never replay it.
		delete(e.recordings, key)
		var err error
		artifact, err = active.recorder.StopRecording(ctx, active.handle)
		if err != nil {
			e.uncertainRecording(active)
			e.result.Incomplete = true
		}
		return err
	})
	if err != nil && len(artifact.Bytes) == 0 {
		return err
	}
	// Saving returned bytes does not re-enter the device. A timed-out stop
	// can still supply the only evidence of an uncertain recording.
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	evidenceErr := e.storeRecording(storeCtx, artifact, active)
	if err != nil && evidenceErr != nil {
		return errors.Join(err, fmt.Errorf("persist returned recording artifact: %w", evidenceErr))
	}
	if err != nil {
		return err
	}
	return evidenceErr
}

func (r *flowRun) uncertainRecording(active activeFlowRecording) {
	if active.handle.ID == "" {
		return
	}
	s := r.service
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.externalRecordings[active.handle.ID]; !exists {
		s.externalRecordings[active.handle.ID] = externalRecording{DeviceID: r.deviceID, LeaseID: r.session.ID, Actor: r.actor, Transport: r.flow.Transport, StrategyID: r.adapter.ID(), Recorder: active.recorder, Handle: active.handle, State: stateUncertain}
	}
}

func (e *flowStep) storeRecording(ctx context.Context, artifact strategy.RecordingArtifact, active activeFlowRecording) error {
	class := evidence.ClaimClass(artifact.ClaimClass)
	if class == "" {
		class = evidence.ClaimClass(claimClassForStep(e.step))
	}
	ref, err := e.service.persistRecordingEvidence(ctx, artifact, e.actor, e.deviceID, e.session.ID, e.flow.Transport, e.adapter.ID(), class, e.captureStart(active.handle.StartedAt), e.flow.RedactSensitiveContent, e.flow.AllowUnredactedCapture)
	if err != nil {
		return err
	}
	minimum, _ := number(e.step.Arguments["minimum_duration_ms"])
	var frames int
	var duration int64
	if ref.Capture != nil {
		if ref.Capture.FrameCount != nil {
			frames = *ref.Capture.FrameCount
		}
		if ref.Capture.DurationMS != nil {
			duration = *ref.Capture.DurationMS
		}
	}
	switch {
	case active.audio && (ref.AudioTrackPresent == nil || !*ref.AudioTrackPresent):
		ref.Disposition, ref.DispositionReason = evidence.DispositionDegraded, "requested audio track was absent or could not be verified"
	case class != evidence.ClaimStatic && (frames < 2 || float64(duration) < minimum):
		ref.Disposition, ref.DispositionReason = evidence.DispositionDegraded, "recording is too short to establish the requested interval"
	}
	return e.retain(ref)
}

// Cleanup owns only recording handles whose Stop method has never run.
func (r *flowRun) cleanupRecordings(ctx context.Context) {
	for key, active := range r.recordings {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_, err := active.recorder.StopRecording(cleanup, active.handle)
		cancel()
		chapter := Chapter{ID: "cleanup-recording-" + key, Title: "recording cleanup", Disposition: "passed", Message: "recording stopped during cleanup; no recording evidence retained"}
		if err != nil {
			r.uncertainRecording(active)
			chapter.Disposition, chapter.Message = "failed", "recording stop outcome uncertain: "+err.Error()
		}
		r.result.Chapters = append(r.result.Chapters, chapter)
		r.result.Incomplete = true
		if r.result.Disposition == "passed" {
			r.result.Disposition = "failed"
		}
	}
}

func captureTargetClass(s *Service, deviceID, strategyID string) string {
	if strings.Contains(strings.ToLower(strategyID), "fixture") || strings.Contains(strings.ToLower(strategyID), "fake") {
		return "fixture"
	}
	if s != nil && s.devices != nil {
		if record, ok := s.devices.Get(deviceID); ok {
			if record.Kind == "fixture" {
				return "fixture"
			}
			switch deviceFromRecord(record).Kind {
			case "physical":
				return "physical_device"
			case "emulator":
				return "simulator"
			case "desktop":
				return "host"
			}
		}
	}
	return "unknown"
}
