package control

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	authdomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/auth"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

func TestCaptureUsesProbedObserverAndPreservesFullFrame(t *testing.T) {
	adapter := fakes.New("capture-fixture", strategy.StatusAvailable, strategy.CapScreenshot)
	svc := newCaptureService(t, adapter)
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "fixture", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot", Actor: "test"})
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	require.Len(t, result.Evidence, 1)
	require.Equal(t, "image", result.Evidence[0].Kind)
	require.NotNil(t, result.Evidence[0].Capture)
	require.Equal(t, "fixture", result.Evidence[0].Capture.TargetClass)
	require.Equal(t, "capture-fixture", result.Evidence[0].Capture.Source)
	require.Equal(t, "usb", result.Evidence[0].Capture.Transport)
	require.Equal(t, 2, result.Evidence[0].Capture.Width)
	require.Equal(t, 2, result.Evidence[0].Capture.Height)
	require.NotNil(t, result.Evidence[0].Capture.FreshnessMS)
	require.Equal(t, "measured", result.Evidence[0].Capture.FreshnessStatus)
	require.NotNil(t, result.Evidence[0].Capture.RequestToVerifiedMS)
	require.Equal(t, "evidence_persisted", result.Evidence[0].Capture.VerificationStage)
	require.Equal(t, "not_applicable", result.Evidence[0].Capture.DropAccounting)
	require.False(t, result.Evidence[0].RedactionVerified)
	require.Contains(t, result.Evidence[0].AppliedRules, "redaction_not_requested")
	require.Empty(t, svc.ListLiveSessions())
}

func TestCaptureHomeNavigatesWithoutChangingDefaultLauncher(t *testing.T) {
	adapter := &flowAuthStrategy{Strategy: fakes.New("capture-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapScreenControl)}
	svc := newCaptureService(t, adapter)
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})

	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot", Wake: true, Home: true, Actor: "test"})
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	var homePresses int
	for _, call := range adapter.Calls() {
		if call.Key != nil && call.Key.Key == "HOME" {
			homePresses++
		}
		require.NotEqual(t, "home-set", call.Action)
	}
	require.Equal(t, 1, homePresses)
}

func TestCapturePrefersSelectedWirelessTransportOverUSB(t *testing.T) {
	adapter := fakes.New("capture-fixture", strategy.StatusAvailable, strategy.CapScreenshot)
	svc := newCaptureService(t, adapter)
	now := time.Now().UTC()
	svc.devices.Upsert(devicedomain.Record{
		ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "wireless", Endpoint: "192.0.2.8:5555",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now,
		Transports: []strategy.DeviceTransport{
			{Name: "usb", StrategyID: adapter.ID(), Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now)},
			{Name: "wireless", StrategyID: adapter.ID(), Endpoint: "192.0.2.8:5555", Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now)},
		},
	})
	svc.transportStrategies["target"] = adapter

	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot", Actor: "test"})
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	require.Equal(t, "wireless", result.Binding.Transport)
}

type recoveringCaptureFixture struct {
	*fakes.Strategy
	online     bool
	reconnects int
}

func (f *recoveringCaptureFixture) Describe(ctx context.Context) (strategy.Declaration, error) {
	if !f.online {
		return strategy.UnavailableDeclaration(f.ID(), "disconnected", []strategy.Capability{{Name: strategy.CapScreenshot}}, "reconnect"), nil
	}
	return f.Strategy.Describe(ctx)
}

func (f *recoveringCaptureFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	if !f.online {
		return strategy.DeviceState{}, errors.New("disconnected")
	}
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}

func (f *recoveringCaptureFixture) ReconnectWireless(context.Context) error {
	f.reconnects++
	f.online = true
	return nil
}

func (*recoveringCaptureFixture) WirelessEndpoint() string { return "192.0.2.9:5555" }

func TestCaptureReconnectsStaleWirelessRouteBeforeCapabilityPreflight(t *testing.T) {
	adapter := &recoveringCaptureFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot)}
	svc := newCaptureService(t, adapter)
	now := time.Now().UTC()
	svc.devices.Upsert(devicedomain.Record{
		ID: "target", Kind: "physical", Serial: "serial-1", StrategyID: adapter.ID(), Transport: "wireless", Endpoint: "192.0.2.8:5555",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: now,
		Transports: []strategy.DeviceTransport{{Name: "wireless", StrategyID: adapter.ID(), Endpoint: "192.0.2.8:5555", Health: strategy.HealthUnreachable, ObservedAt: strategy.TimePtr(now)}},
	})
	svc.transportStrategies["target"] = adapter

	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot", Actor: "test"})
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	require.Equal(t, "wireless", result.Binding.Transport)
	require.Equal(t, 1, adapter.reconnects)
}

func TestCaptureUnlocksAndRestoresOriginalOffScreen(t *testing.T) {
	adapter := &flowAuthStrategy{
		Strategy:    fakes.New("capture-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapScreenControl),
		locked:      true,
		screenState: "off",
	}
	svc := newCaptureService(t, adapter)
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	resolver := &flowAuthResolver{value: "runtime-only-fixture"}
	store, err := authdomain.NewStore(nil, resolver)
	require.NoError(t, err)
	svc.auth = store
	profile, err := store.Create(context.Background(), authdomain.Profile{
		ID: "capture-profile", DeviceID: "target", Method: authdomain.MethodPIN,
		CredentialIdentity: authdomain.CredentialNamespace + "target/capture-profile", CredentialField: "pin",
		Verification: "fresh_lock_state_unlocked",
	})
	require.NoError(t, err)

	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "screenshot", Wake: true, Actor: "test"})
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition)
	require.True(t, adapter.locked, "capture must restore the original keyguard state")
	require.Equal(t, "off", adapter.screenState, "capture must restore a display that started off")
	require.Len(t, result.Restoration, 1)
	require.Equal(t, "restored", result.Restoration[0].Status)
	require.Len(t, result.Evidence, 1)
	var unlockAudit *Audit
	for _, audit := range auditRecords(t, svc) {
		if audit.Verb == "device_unlock" {
			unlockAudit = &audit
		}
	}
	require.NotNil(t, unlockAudit)
	require.Equal(t, authdomain.OutcomeUnlocked, unlockAudit.Outcome)
	require.Equal(t, profile.ID, unlockAudit.ProfileID)
	require.NotContains(t, string(mustJSON(t, result)), resolver.value)
	require.Empty(t, svc.ListLiveSessions())
}

func TestCaptureReportsMissingRecordingCapabilityWithoutActuation(t *testing.T) {
	adapter := fakes.New("capture-fixture", strategy.StatusAvailable, strategy.CapScreenshot)
	svc := New(strategyregistry.New(adapter))
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "recording", Seconds: 1})
	require.NoError(t, err)
	require.Equal(t, "capability_gap", result.Disposition)
	require.Equal(t, "target", result.Binding.DeviceID)
	require.Empty(t, adapter.Calls())
	require.Empty(t, svc.ListLiveSessions())
}

func TestCaptureNetworkAndConsoleDoNotClaimAbsentEvents(t *testing.T) {
	adapter := fakes.New("capture-fixture", strategy.StatusAvailable, strategy.CapScreenshot)
	svc := New(strategyregistry.New(adapter))
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	for _, kind := range []string{"network", "console"} {
		result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: kind})
		require.NoError(t, err)
		require.Equal(t, "no_evidence", result.Disposition)
		// Capture does not claim events are absent; it names the CDP surface the
		// console/network modalities are read from.
		require.Contains(t, result.Chapters[0].Message, "debug-enabled WebView")
	}
	require.Empty(t, adapter.Calls())
}

type appLogFixture struct {
	*fakes.Strategy
	output      []byte
	packageName string
	err         error
}

func (f *appLogFixture) ReadApplicationLogs(_ context.Context, pkg string) ([]byte, error) {
	f.packageName = pkg
	return f.output, f.err
}

func TestCaptureUnavailableApplicationLogsAreNotNegativeEvidence(t *testing.T) {
	adapter := &appLogFixture{Strategy: fakes.New("log-fixture", strategy.StatusAvailable, strategy.CapDeviceLogs), err: &strategy.EvidenceUnavailableError{Reason: "application process is unavailable"}}
	svc := New(strategyregistry.New(adapter))
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "logs", Package: "com.example.app"})
	require.NoError(t, err)
	require.Equal(t, "no_evidence", result.Disposition)
	require.Contains(t, result.Chapters[0].Message, "process is unavailable")
	require.Empty(t, result.Evidence)
}

func TestCaptureApplicationLogsKeepsEmptyOutputAsNoEvidence(t *testing.T) {
	adapter := &appLogFixture{Strategy: fakes.New("log-fixture", strategy.StatusAvailable, strategy.CapDeviceLogs)}
	svc := New(strategyregistry.New(adapter))
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: adapter.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "logs", Package: "com.example.app"})
	require.NoError(t, err)
	require.Equal(t, "no_evidence", result.Disposition)
	require.Equal(t, "no_evidence", svc.runs[result.RunID].Disposition)
	require.Equal(t, "com.example.app", adapter.packageName)
	require.Empty(t, result.Evidence)
	require.Empty(t, svc.ListLiveSessions())
}

func TestDarkRecordingIsRetainedButDoesNotProveVisibleContent(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	path := filepath.Join(t.TempDir(), "dark.mp4")
	out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=32x32:r=10:d=1", "-c:v", "libx264", "-y", path).CombinedOutput()
	require.NoError(t, err, string(out))
	video, err := os.ReadFile(path)
	require.NoError(t, err)
	fixture := &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording), artifact: strategy.RecordingArtifact{Bytes: video, Method: "native", ClaimClass: strategy.ClaimTransition}}
	svc := newCaptureService(t, fixture)
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "fixture", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "recording", Seconds: 1})
	require.NoError(t, err)
	require.Equal(t, "no_evidence", result.Disposition)
	require.Len(t, result.Evidence, 1)
	require.False(t, result.Evidence[0].ContentVerified)
	require.NotNil(t, result.Evidence[0].Capture)
	require.Equal(t, "fixture", result.Evidence[0].Capture.TargetClass)
	require.NotNil(t, result.Evidence[0].Capture.FrameCount)
	require.Equal(t, 32, result.Evidence[0].Capture.Width, "recording geometry comes from the encoded video stream")
	require.Equal(t, 32, result.Evidence[0].Capture.Height)
	require.NotNil(t, result.Evidence[0].Capture.EncodedTimeline)
	require.Equal(t, "measured", result.Evidence[0].Capture.EncodedTimeline.Accounting)
	require.Equal(t, "unknown", result.Evidence[0].Capture.DropAccounting)
	require.Nil(t, result.Evidence[0].Capture.SourceFrames)
	require.Nil(t, result.Evidence[0].Capture.DroppedFrames)
	require.Nil(t, result.Evidence[0].Capture.AuxiliarySampler, "unsupported sampler counters stay absent rather than fabricated")
	require.Equal(t, "degraded", string(result.Evidence[0].Disposition))
	require.Contains(t, result.Evidence[0].DispositionReason, "visible content cannot be verified")
	retained, _, err := testArtifact(svc, t.Context(), result.Evidence[0].ID)
	require.NoError(t, err)
	require.Equal(t, video, retained)
	serializedResult := string(mustJSON(t, result))
	require.Contains(t, serializedResult, `"encoded_timeline":{"frame_count":10`)
	require.Contains(t, serializedResult, `"drop_accounting":"unknown"`)
	require.NotContains(t, serializedResult, `"dropped_frames":0`)
}

type flowRecordingFixture struct {
	*fakes.Strategy
	starts     int
	stops      int
	stopErr    error
	cancel     context.CancelFunc
	cleanupErr error
	artifact   strategy.RecordingArtifact
}

type audioRecordingFixture struct {
	*flowRecordingFixture
	audioStarts int
}

func (f *audioRecordingFixture) StartRecordingWithAudio(ctx context.Context, class strategy.ClaimClass) (strategy.RecordingHandle, error) {
	f.audioStarts++
	return f.StartRecording(ctx, class)
}

func TestCaptureRequiredAudioIsNotSilentlyDropped(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for video evidence")
	}
	for _, includeTrack := range []bool{false, true} {
		t.Run(fmt.Sprintf("track-%t", includeTrack), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "recording.mp4")
			args := []string{"-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=10:d=1"}
			if includeTrack {
				args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-c:a", "aac")
			}
			args = append(args, "-c:v", "libx264", "-t", "1", path)
			out, err := exec.Command("ffmpeg", args...).CombinedOutput()
			require.NoError(t, err, string(out))
			video, err := os.ReadFile(path)
			require.NoError(t, err)
			rmsDBFS, peak := -18.5, 8192
			fixture := &audioRecordingFixture{flowRecordingFixture: &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording, strategy.CapRecordingAudio), artifact: strategy.RecordingArtifact{Bytes: video, Method: "native", ClaimClass: strategy.ClaimTransition, AudioMetricsStatus: "measured", AudioRMSDBFS: &rmsDBFS, AudioPeakSample: &peak}}}
			svc := newCaptureService(t, fixture)
			svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
			result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "recording", Seconds: 1, RequireAudio: true})
			require.NoError(t, err)
			require.Equal(t, 1, fixture.audioStarts)
			if includeTrack {
				require.Equal(t, "passed", result.Disposition)
				require.Equal(t, "measured", result.Evidence[0].Capture.AudioMetricsStatus)
				require.Equal(t, -18.5, *result.Evidence[0].Capture.AudioRMSDBFS)
				require.Equal(t, 8192, *result.Evidence[0].Capture.AudioPeakSample)
				require.Greater(t, *result.Evidence[0].Capture.RequestToVerifiedMS, int64(1000), "one-call timing includes the bounded requested-duration stage")
			} else {
				require.Equal(t, "no_evidence", result.Disposition)
				require.Contains(t, result.Evidence[0].DispositionReason, "audio track")
			}
		})
	}
}

func TestCaptureRequiredAudioRejectsVideoOnlyAdapterBeforeRecording(t *testing.T) {
	fixture := &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording)}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "recording", Seconds: 1, RequireAudio: true})
	require.NoError(t, err)
	require.Equal(t, "capability_gap", result.Disposition)
	require.Equal(t, "target", result.Binding.DeviceID)
	require.Equal(t, 0, fixture.stops)
	require.Equal(t, 0, fixture.starts)
}

func TestCaptureRecordingScheduleSupportsRequiredSixtySecondPlaybackClip(t *testing.T) {
	start, wait, stop, flow := captureRecordingSchedule(60, true, true, true)
	require.EqualValues(t, 65_000, start, "audio consent wait remains bounded")
	require.EqualValues(t, 63_000, wait, "wait allows the requested 60 seconds plus settle time")
	require.EqualValues(t, 30_000, stop)
	require.EqualValues(t, 213_000, flow, "the flow deadline must include startup, duration, stop, wake/home, and restoration deadline")

	require.EqualValues(t, 60_000, requestedCaptureDurationMS(60), "the production wait step is tied to the requested duration")
	require.EqualValues(t, 54_000, minimumCapturedDurationMS(60))

	_, _, _, flow = captureRecordingSchedule(60, false, false, false)
	require.EqualValues(t, 133_000, flow, "video-only capture also receives a duration-aware flow deadline")
}

func TestCaptureRejectsRecordingLongerThanBoundBeforeDeviceResolution(t *testing.T) {
	svc := New(strategyregistry.New())
	_, err := svc.Capture(context.Background(), CaptureRequest{Device: "missing", Kind: "recording", Seconds: maxCaptureRecordingSeconds + 1})
	require.ErrorContains(t, err, "between 1 and 60 seconds")
}

func TestFlowRequiredAudioNeedsExecutableAudioRecorder(t *testing.T) {
	fixture := &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording, strategy.CapRecordingAudio)}
	flow := Flow{Steps: []Step{{ID: "record", Kind: "recording-start", Arguments: map[string]any{"require_audio": true}}}}
	report := validateAgainstDeclaration(context.Background(), flow, fixture)
	require.False(t, report.Runnable)
	require.Contains(t, strings.Join(report.Gaps, " "), "requires recording with audio")
	flow.Steps[0].Arguments["require_audio"] = "true"
	report = validateAgainstDeclaration(context.Background(), flow, fixture)
	require.False(t, report.Runnable)
	require.Contains(t, strings.Join(report.Gaps, " "), "boolean require_audio")
}

func (f *flowRecordingFixture) StartRecording(context.Context, strategy.ClaimClass) (strategy.RecordingHandle, error) {
	f.starts++
	if f.cancel != nil {
		f.cancel()
	}
	return strategy.RecordingHandle{ID: "recording-fixture"}, nil
}
func (f *flowRecordingFixture) StopRecording(ctx context.Context, _ strategy.RecordingHandle) (strategy.RecordingArtifact, error) {
	f.stops++
	f.cleanupErr = ctx.Err()
	return f.artifact, f.stopErr
}

func TestCaptureRejectsOneFrameAsRecordingEvidence(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for video evidence")
	}
	path := filepath.Join(t.TempDir(), "one.mp4")
	require.NoError(t, exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=25", "-frames:v", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", path).Run())
	video, err := os.ReadFile(path)
	require.NoError(t, err)
	fixture := &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording), artifact: strategy.RecordingArtifact{Bytes: video, Method: "native", ClaimClass: strategy.ClaimTransition}}
	svc := newCaptureService(t, fixture)
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "physical", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "recording", Seconds: 1})
	require.NoError(t, err)
	require.Equal(t, "no_evidence", result.Disposition)
	require.Len(t, result.Evidence, 1)
	require.Equal(t, "degraded", string(result.Evidence[0].Disposition))
	require.Equal(t, 1, fixture.stops)
}

func TestFlowRecordingCleanupSurvivesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture := &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording), cancel: cancel}
	svc := New(strategyregistry.New(fixture))
	result, err := svc.Run(ctx, Flow{Steps: []Step{{ID: "start", Kind: "recording-start"}, {ID: "wait", Kind: "wait"}}}, fixture.ID(), "test")
	require.NoError(t, err)
	require.Equal(t, "cancelled", result.Disposition)
	require.Equal(t, 1, fixture.stops)
	require.NoError(t, fixture.cleanupErr)
	require.True(t, result.Incomplete)
}

func TestFlowStopsRecordingWhenLaterStepFails(t *testing.T) {
	fixture := &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording)}
	svc := New(strategyregistry.New(fixture))
	result, err := svc.Run(context.Background(), Flow{Steps: []Step{{ID: "start", Kind: "recording-start"}, {ID: "fail", Kind: "wait", Preconditions: []Condition{{Kind: "device-unlocked"}}}}}, fixture.ID(), "test")
	require.NoError(t, err)
	require.Equal(t, "failed", result.Disposition)
	require.Equal(t, 1, fixture.stops)
}

func TestFlowDoesNotRepeatUncertainRecordingStop(t *testing.T) {
	fixture := &flowRecordingFixture{Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording), stopErr: errors.New("stop uncertain")}
	svc := New(strategyregistry.New(fixture))
	result, err := svc.Run(context.Background(), Flow{Steps: []Step{{ID: "start", Kind: "recording-start"}, {ID: "stop", Kind: "recording-stop", Target: "start"}}}, fixture.ID(), "test")
	require.NoError(t, err)
	require.Equal(t, "failed", result.Disposition)
	require.Equal(t, 1, fixture.stops)
	require.True(t, (svc.externalRecordings["recording-fixture"].State == stateUncertain))
	require.True(t, result.Incomplete)
}

func TestCaptureRequiredAudioRetainsArtifactReturnedWithStopError(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for video evidence")
	}
	path := filepath.Join(t.TempDir(), "recording-with-audio.mp4")
	args := []string{"-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=10:d=1", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-c:v", "libx264", "-c:a", "aac", "-t", "1", path}
	out, err := exec.Command("ffmpeg", args...).CombinedOutput()
	require.NoError(t, err, string(out))
	video, err := os.ReadFile(path)
	require.NoError(t, err)
	sourceFrames, droppedFrames := 10, 2

	fixture := &audioRecordingFixture{flowRecordingFixture: &flowRecordingFixture{
		Strategy: fakes.New("recorder", strategy.StatusAvailable, strategy.CapScreenRecording, strategy.CapRecordingAudio),
		stopErr:  errors.New("display-state restoration failed after artifact finalization"),
		artifact: strategy.RecordingArtifact{Bytes: video, Method: "native", ClaimClass: strategy.ClaimTransition, PrimaryDropCounterSource: "fixture-primary-encoder", PrimaryDropCounterScope: "primary_video_encoder", SourceFrames: &sourceFrames, DroppedFrames: &droppedFrames},
	}}
	svc := newCaptureService(t, fixture)
	svc.devices.Upsert(devicedomain.Record{ID: "target", Kind: "fixture", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})

	result, err := svc.Capture(context.Background(), CaptureRequest{Device: "target", Kind: "recording", Seconds: 1, RequireAudio: true})
	require.NoError(t, err)
	require.Equal(t, "failed", result.Disposition, "cleanup failure remains a failed operation after artifact recovery")
	require.True(t, result.Incomplete, "the producer-owned stop state remains uncertain")
	require.Len(t, result.Evidence, 1, "valid bytes returned with a stop error must still be retained")
	ref := result.Evidence[0]
	require.Equal(t, "video", ref.Kind)
	require.NotNil(t, ref.AudioTrackPresent)
	require.True(t, *ref.AudioTrackPresent, "required audio must still be verified on a recovered artifact")
	require.NotNil(t, ref.Capture)
	require.NotNil(t, ref.Capture.EncodedTimeline)
	require.Equal(t, "measured", ref.Capture.EncodedTimeline.Accounting)
	require.Equal(t, "measured", ref.Capture.EncodedTimeline.AudioVideoOffsetAccounting)
	require.NotNil(t, ref.Capture.EncodedTimeline.AudioVideoOffsetMS)
	require.Equal(t, "measured", ref.Capture.DropAccounting)
	require.Equal(t, "fixture-primary-encoder", ref.Capture.DropCounterSource)
	require.Equal(t, "primary_video_encoder", ref.Capture.DropCounterScope)
	require.Equal(t, sourceFrames, *ref.Capture.SourceFrames)
	require.Equal(t, droppedFrames, *ref.Capture.DroppedFrames)
	require.Greater(t, *ref.Capture.RequestToVerifiedMS, int64(1000), "one-second request timing includes duration and evidence persistence")
	require.Equal(t, "adapter_error", result.Chapters[len(result.Chapters)-1].Outcome.DispatchStatus)
	require.Equal(t, "persisted", result.Chapters[len(result.Chapters)-1].Outcome.ObservationStatus)
	require.True(t, (svc.externalRecordings["recording-fixture"].State == stateUncertain), "do not clear producer cleanup uncertainty")
	require.Equal(t, 1, fixture.stops, "never replay stop after uncertain cleanup")
	retained, _, err := testArtifact(svc, t.Context(), ref.ID)
	require.NoError(t, err)
	require.Equal(t, video, retained)
	serializedResult := string(mustJSON(t, result))
	require.Contains(t, serializedResult, `"drop_counter_source":"fixture-primary-encoder"`)
	require.Contains(t, serializedResult, `"audio_video_offset_accounting":"measured"`)
	require.Contains(t, serializedResult, `"source_frames":10`)
	require.Contains(t, serializedResult, `"dropped_frames":2`)
}

func TestFinalizeReviewRecordingRetainsProducerOwnedReviewCopy(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for the recording producer test")
	}
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", 5*time.Minute)
	require.NoError(t, err)
	chapterPath := filepath.Join(t.TempDir(), "chapter.mp4")
	require.NoError(t, exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=5:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", chapterPath).Run())
	chapter, err := os.ReadFile(chapterPath)
	require.NoError(t, err)
	require.NoError(t, svc.persistRecording(context.Background(), "chapter-1", chapter, "fake", session.ID))
	require.NoError(t, svc.persistRecording(context.Background(), "chapter-2", chapter, "fake", session.ID))
	// An old chapter has a valid content digest and binding but no kind.
	path, err := svc.artifactPath(t.Context(), "chapter-2")
	require.NoError(t, err)
	raw, err := os.ReadFile(path + ".provenance")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path+".provenance", bytes.Replace(raw, []byte(`"kind":"video",`), nil, 1), 0600))

	result, err := svc.FinalizeReviewRecording(context.Background(), "fake", "operator", session.LeaseToken, []string{"chapter-1", "chapter-2"})
	require.NoError(t, err)
	require.NotEmpty(t, result.Reference.ID)
	require.False(t, result.Reference.RedactionVerified)
	require.Contains(t, result.Reference.AppliedRules, "redaction_not_requested")
	require.True(t, result.Reference.ContentVerified)
	require.Equal(t, "chapter-concat", result.Reference.RecordingMethod)
	require.Equal(t, "no_chapters", result.Reference.AudioTrackCoverage)
	require.NotNil(t, result.Reference.AudioTrackPresent)
	require.False(t, *result.Reference.AudioTrackPresent)
	require.True(t, filepath.IsAbs(result.Path))
	_, err = os.Stat(result.Path)
	require.NoError(t, err)
	retained, kind, err := testArtifact(svc, t.Context(), result.Reference.ID)
	require.NoError(t, err)
	require.Equal(t, "video", kind)
	require.NotEmpty(t, retained)
}

func TestFinalizeReviewRecordingPreservesAudioAndLabelsMissingChapters(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	for _, secondHasAudio := range []bool{true, false} {
		t.Run(fmt.Sprintf("second-audio-%t", secondHasAudio), func(t *testing.T) {
			svc, _ := testService(t)
			session, err := svc.Acquire("fake", "operator", 5*time.Minute)
			require.NoError(t, err)
			for index, withAudio := range []bool{true, secondHasAudio} {
				path := filepath.Join(t.TempDir(), "chapter.mp4")
				args := []string{"-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=10:d=1"}
				if withAudio {
					args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-c:a", "aac")
				}
				args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-t", "1", path)
				out, err := exec.Command("ffmpeg", args...).CombinedOutput()
				require.NoError(t, err, string(out))
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				require.NoError(t, svc.persistRecording(context.Background(), fmt.Sprintf("chapter-%d", index), data, "fake", session.ID))
			}
			result, err := svc.FinalizeReviewRecording(context.Background(), "fake", "operator", session.LeaseToken, []string{"chapter-0", "chapter-1"})
			require.NoError(t, err)
			require.NotNil(t, result.Reference.AudioTrackPresent)
			require.True(t, *result.Reference.AudioTrackPresent)
			coverage := "some_chapters"
			if secondHasAudio {
				coverage = "all_chapters"
			}
			require.Equal(t, coverage, result.Reference.AudioTrackCoverage)
			pcm, err := exec.Command("ffmpeg", "-v", "error", "-i", result.Path, "-map", "0:a:0", "-f", "s16le", "-ac", "1", "-ar", "16000", "-").Output()
			require.NoError(t, err)
			energy := func(start, end int) int64 {
				var sum int64
				for i := start * 2; i+1 < end*2 && i+1 < len(pcm); i += 2 {
					sample := int64(int16(binary.LittleEndian.Uint16(pcm[i : i+2])))
					sum += sample * sample
				}
				return sum
			}
			require.Greater(t, energy(3200, 12800), int64(1000000), "first chapter retains sound")
			if secondHasAudio {
				require.Greater(t, energy(19200, 28800), int64(1000000), "second chapter retains sound")
			} else {
				require.Less(t, energy(19200, 28800), int64(1000000), "missing audio is represented as silence")
			}
		})
	}
}

func TestReviewRecordingPreservesDelayedAudioStart(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", 5*time.Minute)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "delayed.mp4")
	out, err := exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=10:d=1", "-itsoffset", "0.4", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-t", "1", path).CombinedOutput()
	require.NoError(t, err, string(out))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, svc.persistRecording(context.Background(), "delayed", data, "fake", session.ID))
	result, err := svc.FinalizeReviewRecording(context.Background(), "fake", "operator", session.LeaseToken, []string{"delayed"})
	require.NoError(t, err)
	pcm, err := exec.Command("ffmpeg", "-v", "error", "-i", result.Path, "-map", "0:a:0", "-f", "s16le", "-ac", "1", "-ar", "16000", "-").Output()
	require.NoError(t, err)
	energy := func(start, end int) int64 {
		var sum int64
		for i := start * 2; i+1 < end*2 && i+1 < len(pcm); i += 2 {
			sample := int64(int16(binary.LittleEndian.Uint16(pcm[i : i+2])))
			sum += sample * sample
		}
		return sum
	}
	require.Less(t, energy(1600, 4800), int64(1000000), "audio must not start before its original timestamp")
	require.Greater(t, energy(9600, 12800), int64(1000000), "audio should be present after its delayed start")
}

func TestFinalizeReviewRecordingRejectsEmptyChapterSet(t *testing.T) {
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", 5*time.Minute)
	require.NoError(t, err)
	_, err = svc.FinalizeReviewRecording(context.Background(), "fake", "operator", session.LeaseToken, nil)
	require.ErrorContains(t, err, "at least one chapter")
}

func TestFinalizeReviewRecordingRejectsUnverifiedProvenance(t *testing.T) {
	for _, tc := range []struct {
		name        string
		ownerDevice string
		otherLease  bool
		legacy      bool
		tamper      bool
	}{
		{name: "other device", ownerDevice: "other"},
		{name: "other lease", ownerDevice: "fake", otherLease: true},
		{name: "legacy recording", legacy: true},
		{name: "modified recording", ownerDevice: "fake", tamper: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := testService(t)
			session, err := svc.Acquire("fake", "operator", time.Minute)
			require.NoError(t, err)
			if tc.legacy {
				require.NoError(t, svc.persistArtifact(context.Background(), "chapter", []byte("video"), "video"))
			} else {
				leaseID := session.ID
				if tc.otherLease {
					leaseID = "other-lease"
				}
				require.NoError(t, svc.persistRecording(context.Background(), "chapter", []byte("video"), tc.ownerDevice, leaseID))
				if tc.tamper {
					path, err := svc.artifactPath(t.Context(), "chapter")
					require.NoError(t, err)
					require.NoError(t, os.WriteFile(path, []byte("changed"), 0o600))
				}
			}
			_, err = svc.FinalizeReviewRecording(context.Background(), "fake", "operator", session.LeaseToken, []string{"chapter"})
			require.Error(t, err)
			require.Contains(t, err.Error(), "recording \"chapter\"")
		})
	}
}

func TestStopRecordingAllowsSuccessorLeaseToCleanUp(t *testing.T) {
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	recorder := &failingExternalRecorder{}
	svc.externalRecordings["handle"] = externalRecording{DeviceID: "fake", LeaseID: "previous-lease", Recorder: recorder, Handle: strategy.RecordingHandle{ID: "handle"}}
	_, err = svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "handle")
	require.ErrorContains(t, err, "destination stop outcome unknown")
	require.EqualValues(t, 1, recorder.stops.Load())
	require.Contains(t, svc.externalRecordings, "handle")
}

func TestStopRecordingWrongDevicePreservesOwnerHandle(t *testing.T) {
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	svc.externalRecordings["other-handle"] = externalRecording{DeviceID: "other"}
	_, err = svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "other-handle")
	require.ErrorContains(t, err, "not active for device")
	require.Contains(t, svc.externalRecordings, "other-handle", "a mismatched caller must not erase another device's recording")
}

type failingExternalRecorder struct{ stops atomic.Int32 }

func (*failingExternalRecorder) StartRecording(context.Context, strategy.ClaimClass) (strategy.RecordingHandle, error) {
	return strategy.RecordingHandle{}, nil
}
func (r *failingExternalRecorder) StopRecording(context.Context, strategy.RecordingHandle) (strategy.RecordingArtifact, error) {
	r.stops.Add(1)
	return strategy.RecordingArtifact{}, errors.New("destination stop outcome unknown")
}

func (r *failingExternalRecorder) InspectRecording(context.Context, strategy.RecordingHandle) (strategy.RecordingInspection, error) {
	return strategy.RecordingInspection{State: "process_stopped_artifact_available", ArtifactAvailable: true, ObservedAt: time.Now().UTC(), Reason: "read-only fixture"}, nil
}

func TestStopRecordingFailurePreservesUncertainOutcomeWithoutReplay(t *testing.T) {
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	recorder := &failingExternalRecorder{}
	svc.externalRecordings["handle"] = externalRecording{DeviceID: "fake", LeaseID: session.ID, Recorder: recorder, Handle: strategy.RecordingHandle{ID: "handle"}}
	_, err = svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "handle")
	require.ErrorContains(t, err, "destination stop outcome unknown")
	require.Contains(t, svc.externalRecordings, "handle")
	_, err = svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "handle")
	require.ErrorContains(t, err, "outcome uncertain")
	require.EqualValues(t, 1, recorder.stops.Load(), "the owner must not replay a possibly consumed stop")
}

func TestInspectUncertainRecordingIsReadOnlyAndKeepsLifecycleBlocker(t *testing.T) {
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	recorder := &failingExternalRecorder{}
	svc.externalRecordings["handle"] = externalRecording{DeviceID: "fake", LeaseID: session.ID, Recorder: recorder, Handle: strategy.RecordingHandle{ID: "handle"}, State: stateUncertain}

	beforeWork, beforeBlockers, beforeComplete := svc.LifecycleInventory(context.Background())
	inspection, err := svc.InspectExternalRecording(context.Background(), "fake", session.LeaseToken, "handle")
	require.NoError(t, err)
	require.Equal(t, "uncertain", inspection.OwnerState)
	require.Equal(t, "process_stopped_artifact_available", inspection.ProcessState)
	require.True(t, inspection.ArtifactAvailable)
	require.True(t, beforeComplete)

	afterWork, afterBlockers, afterComplete := svc.LifecycleInventory(context.Background())
	require.Equal(t, beforeComplete, afterComplete)
	require.Equal(t, beforeWork, afterWork)
	require.Equal(t, beforeBlockers, afterBlockers)
	require.True(t, (svc.externalRecordings["handle"].State == stateUncertain), "native readback must not clear the uncertain owner")
	require.Zero(t, recorder.stops.Load(), "inspection must not replay the native stop")
}

type partialExternalRecorder struct {
	data  []byte
	stops atomic.Int32
}

func (*partialExternalRecorder) StartRecording(context.Context, strategy.ClaimClass) (strategy.RecordingHandle, error) {
	return strategy.RecordingHandle{}, nil
}
func (r *partialExternalRecorder) StopRecording(context.Context, strategy.RecordingHandle) (strategy.RecordingArtifact, error) {
	r.stops.Add(1)
	return strategy.RecordingArtifact{Bytes: r.data, Method: "native", ClaimClass: strategy.ClaimTransition}, errors.New("restore failed")
}

func TestStopRecordingPreservesRedactedArtifactWhenRestorationFails(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required")
	}
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "partial.mp4")
	require.NoError(t, exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=5:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", path).Run())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	recorder := &partialExternalRecorder{data: data}
	svc.externalRecordings["handle"] = externalRecording{DeviceID: "fake", LeaseID: session.ID, Actor: "operator", Recorder: recorder, Handle: strategy.RecordingHandle{ID: "handle", StartedAt: time.Now()}}
	recovered, err := svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "handle")
	require.ErrorContains(t, err, "restore failed")
	require.NotEmpty(t, recovered.Reference.ID)
	require.False(t, recovered.Reference.RedactionVerified)
	require.Contains(t, recovered.Reference.AppliedRules, "redaction_not_requested")
	require.NotNil(t, recovered.Reference.Capture, "external recordings need the same typed capture provenance as flow recordings")
	require.Equal(t, "unknown", recovered.Reference.Capture.DropAccounting)
	require.NotEmpty(t, recovered.Reference.Capture.DropReason)
	require.Equal(t, "evidence_persisted", recovered.Reference.Capture.VerificationStage)
	bytes, kind, err := testArtifact(svc, t.Context(), recovered.Reference.ID)
	require.NoError(t, err)
	require.NotEmpty(t, bytes)
	require.Equal(t, "video", kind)
	require.True(t, (svc.externalRecordings["handle"].State == stateUncertain))
	repeated, err := svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "handle")
	require.ErrorContains(t, err, "outcome uncertain")
	require.Equal(t, recovered.Reference.ID, repeated.Reference.ID)
	require.EqualValues(t, 1, recorder.stops.Load())
}

func TestSuccessorLeaseRetainsOriginalRecordingProvenance(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required")
	}
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "partial.mp4")
	require.NoError(t, exec.Command("ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=blue:s=32x32:r=5:d=1", "-c:v", "libx264", "-pix_fmt", "yuv420p", path).Run())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	recorder := &partialExternalRecorder{data: data}
	svc.externalRecordings["handle"] = externalRecording{DeviceID: "fake", LeaseID: "original-lease", Recorder: recorder, Handle: strategy.RecordingHandle{ID: "handle", StartedAt: time.Now()}}
	recovered, err := svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "handle")
	require.ErrorContains(t, err, "restore failed")
	_, err = svc.readChapter(t.Context(), recovered.Reference.ID, "fake", "original-lease")
	require.NoError(t, err)
	_, err = svc.readChapter(t.Context(), recovered.Reference.ID, "fake", session.ID)
	require.Error(t, err)
}

func TestStopRecordingPreservesRestorationErrorWhenArtifactProcessingFails(t *testing.T) {
	svc, _ := testService(t)
	session, err := svc.Acquire("fake", "operator", time.Minute)
	require.NoError(t, err)
	recorder := &partialExternalRecorder{data: []byte("invalid video")}
	svc.externalRecordings["handle"] = externalRecording{DeviceID: "fake", LeaseID: session.ID, Recorder: recorder, Handle: strategy.RecordingHandle{ID: "handle"}}
	result, err := svc.StopExternalRecording(context.Background(), "fake", "operator", session.LeaseToken, "handle")
	require.ErrorContains(t, err, "restore failed")
	require.ErrorContains(t, err, "external recording")
	require.Empty(t, result.Reference.ID)
	require.True(t, (svc.externalRecordings["handle"].State == stateUncertain))
	require.EqualValues(t, 1, recorder.stops.Load())
}
