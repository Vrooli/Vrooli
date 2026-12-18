package androidadb

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/stretchr/testify/require"
)

func TestAudioCaptureStatusRequiresState(t *testing.T) {
	status, err := decodeAudioCaptureStatus([]byte(`{"state":"recording","first_sample_elapsed_nanos":123}`))
	require.NoError(t, err)
	require.Equal(t, "recording", status.State)
	require.EqualValues(t, 123, status.FirstSampleElapsedNanos)
	_, err = decodeAudioCaptureStatus([]byte(`{"detail":"missing state"}`))
	require.ErrorContains(t, err, "no state")
	_, err = decodeAudioCaptureStatus([]byte(`{`))
	require.Error(t, err)
}

func TestProjectedVideoStatusRequiresPrimaryProducerCounterConsistency(t *testing.T) {
	status, err := decodeAudioCaptureStatus([]byte(`{"state":"stopped","first_video_elapsed_nanos":900,"video_width":1080,"video_height":1920,"primary_drop_counter_source":"android-mediaprojection-image-reader-to-mediacodec","primary_drop_counter_scope":"primary_video_encoder","source_frames":90,"submitted_frames":89,"encoded_frames":87,"dropped_frames":3}`))
	require.NoError(t, err)
	require.NoError(t, validateProjectedVideoCounters(status))

	status.DroppedFrames = 2
	require.ErrorContains(t, validateProjectedVideoCounters(status), "internally consistent")
	status.DroppedFrames = 3
	status.PrimaryCounterSource = "encoded-pts"
	require.ErrorContains(t, validateProjectedVideoCounters(status), "internally consistent")

	unknown, err := decodeAudioCaptureStatus([]byte(`{"state":"stopped","first_video_elapsed_nanos":900,"video_width":1080,"video_height":1920,"primary_drop_counter_source":"android-mediaprojection-image-reader-to-mediacodec","primary_drop_counter_scope":"primary_video_encoder","source_frames":90,"submitted_frames":89,"encoded_frames":87}`))
	require.NoError(t, err)
	require.False(t, unknown.PrimaryCountersAvailable, "a missing dropped counter must remain unknown rather than zero")
	require.ErrorContains(t, validateProjectedVideoCounters(unknown), "internally consistent")
}

func TestStopProjectionCaptureCarriesPrimaryVideoAndAudioArtifacts(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(runner, "phone")
	sessionID := "android-recording-123"
	status := `{"state":"stopped","capture_start_elapsed_nanos":100,"first_sample_elapsed_nanos":110,"first_video_elapsed_nanos":120,"video_width":1080,"video_height":1920,"primary_drop_counter_source":"android-mediaprojection-image-reader-to-mediacodec","primary_drop_counter_scope":"primary_video_encoder","source_frames":90,"submitted_frames":89,"encoded_frames":87,"dropped_frames":3,"peak":1,"rms_dbfs":-60}`
	runner.responses[commandKey(adapter.args("exec-out", "cat", audioCaptureDirectory(sessionID)+"/status.json"))] = []byte(status)
	wave := append([]byte("RIFF"), make([]byte, 40)...)
	copy(wave[8:12], []byte("WAVE"))
	runner.responses[commandKey(adapter.args("exec-out", "cat", audioCaptureDirectory(sessionID)+"/playback.wav"))] = wave
	runner.responses[commandKey(adapter.args("exec-out", "cat", audioCaptureDirectory(sessionID)+"/recording.mp4"))] = []byte("measured projected video artifact")

	capture, err := adapter.stopProjectionCapture(context.Background(), sessionID)
	require.NoError(t, err)
	require.Equal(t, wave, capture.Audio)
	require.Equal(t, []byte("measured projected video artifact"), capture.Video)
	require.Equal(t, 90, capture.Status.SourceFrames)
	require.Equal(t, 87, capture.Status.EncodedFrames)
	require.Equal(t, 3, capture.Status.DroppedFrames)
	require.Equal(t, "android-mediaprojection-image-reader-to-mediacodec", capture.Status.PrimaryCounterSource)
}

func TestProjectedRecordingStopReturnsCountedVideoProducerArtifact(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	require.NoError(t, err)
	dir := t.TempDir()
	videoPath, audioPath := filepath.Join(dir, "video.mp4"), filepath.Join(dir, "audio.wav")
	for _, args := range [][]string{
		{"-v", "error", "-f", "lavfi", "-i", "color=c=blue:s=64x64:r=10:d=1", "-c:v", "libx264", "-y", videoPath},
		{"-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=1", "-ac", "2", "-c:a", "pcm_s16le", "-y", audioPath},
	} {
		output, runErr := exec.Command(ffmpeg, args...).CombinedOutput()
		require.NoError(t, runErr, string(output))
	}
	video, err := os.ReadFile(videoPath)
	require.NoError(t, err)
	wave, err := os.ReadFile(audioPath)
	require.NoError(t, err)

	const sessionID = "android-recording-456"
	runner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(runner, "phone")
	status := `{"state":"stopped","first_sample_elapsed_nanos":1000000000,"first_video_elapsed_nanos":1020000000,"video_width":64,"video_height":64,"primary_drop_counter_source":"android-mediaprojection-image-reader-to-mediacodec","primary_drop_counter_scope":"primary_video_encoder","source_frames":10,"submitted_frames":10,"encoded_frames":9,"dropped_frames":1,"peak":1200,"rms_dbfs":-31.0}`
	runner.responses[commandKey(adapter.args("exec-out", "cat", audioCaptureDirectory(sessionID)+"/status.json"))] = []byte(status)
	runner.responses[commandKey(adapter.args("exec-out", "cat", audioCaptureDirectory(sessionID)+"/playback.wav"))] = wave
	runner.responses[commandKey(adapter.args("exec-out", "cat", audioCaptureDirectory(sessionID)+"/recording.mp4"))] = video

	keepAliveDone, screenshotDone := make(chan struct{}), make(chan struct{})
	close(keepAliveDone)
	close(screenshotDone)
	handle := strategy.RecordingHandle{ID: sessionID, StartedAt: time.Now().Add(-time.Second), ClaimClass: strategy.ClaimTransition}
	adapter.recordings[sessionID] = activeRecording{
		handle: handle, path: audioCaptureDirectory(sessionID) + "/recording.mp4", projectedVideo: true,
		audioSessionID: sessionID, priorStayAwake: "1", priorTimeout: "null",
		keepAliveStop: make(chan struct{}), keepAliveDone: keepAliveDone,
		screenshotStop: make(chan struct{}), screenshotDone: screenshotDone,
		screenshots: &recordingScreenshots{windowStartedAt: time.Now().Add(-time.Second)},
	}

	artifact, err := adapter.StopRecording(context.Background(), handle)
	require.NoError(t, err)
	require.Equal(t, "media-projection", artifact.Method)
	require.Equal(t, "android-mediaprojection-image-reader-to-mediacodec", artifact.PrimaryDropCounterSource)
	require.Equal(t, "primary_video_encoder", artifact.PrimaryDropCounterScope)
	require.NotNil(t, artifact.SourceFrames)
	require.Equal(t, 10, *artifact.SourceFrames)
	require.NotNil(t, artifact.DroppedFrames)
	require.Equal(t, 1, *artifact.DroppedFrames)
	require.NotEmpty(t, artifact.Bytes)
	require.Zero(t, countCalls(runner, "adb -s phone shell screenrecord --bit-rate 1000000 /data/local/tmp/"+sessionID+".mp4"), "the uncounted screenrecord producer must not run for this path")
}

func commandKey(args []string) string {
	return strings.Join(append([]string{"adb"}, args...), " ")
}

func TestAudioCaptureLevelMetricsPreserveMeasuredAndUnknownValues(t *testing.T) {
	status, err := decodeAudioCaptureStatus([]byte(`{"state":"stopped","first_sample_elapsed_nanos":123,"peak":8192,"rms_dbfs":-18.5}`))
	require.NoError(t, err)
	state, reason, rms, peak := audioLevelMetrics(status)
	require.Equal(t, "measured", state)
	require.Empty(t, reason)
	require.NotNil(t, rms)
	require.Equal(t, -18.5, *rms)
	require.NotNil(t, peak)
	require.Equal(t, 8192, *peak)

	status, err = decodeAudioCaptureStatus([]byte(`{"state":"stopped","first_sample_elapsed_nanos":123}`))
	require.NoError(t, err)
	state, reason, rms, peak = audioLevelMetrics(status)
	require.Equal(t, "unknown", state)
	require.NotEmpty(t, reason)
	require.Nil(t, rms)
	require.Nil(t, peak)

	status, err = decodeAudioCaptureStatus([]byte(`{"state":"stopped","peak":null,"rms_dbfs":-18.5}`))
	require.NoError(t, err)
	state, reason, rms, peak = audioLevelMetrics(status)
	require.Equal(t, "unknown", state)
	require.NotEmpty(t, reason)
	require.Nil(t, rms)
	require.Nil(t, peak)

	status, err = decodeAudioCaptureStatus([]byte(`{"state":"stopped","peak":32769,"rms_dbfs":-18.5}`))
	require.NoError(t, err)
	state, reason, rms, peak = audioLevelMetrics(status)
	require.Equal(t, "unknown", state)
	require.NotEmpty(t, reason)
	require.Nil(t, rms)
	require.Nil(t, peak)
}

func TestAudioCaptureConsentTimeoutExplainsTheDeviceAction(t *testing.T) {
	err := audioCaptureConsentTimeoutError()
	require.Contains(t, err.Error(), "approve the on-device audio and screen-capture prompts")
	require.Contains(t, err.NextAction, "Keep the phone awake and unlocked")
	require.Contains(t, err.NextAction, "per-session screen-capture prompt")
}

func TestWaitForAudioCaptureConsentTimeoutReturnsActionableAvailabilityError(t *testing.T) {
	adapter := NewWithRunner(&scriptedRunner{}, "phone")
	err := adapter.waitForAudioCaptureReady(context.Background(), "session-1", 10*time.Millisecond)

	var unavailable *strategy.AvailabilityError
	require.ErrorAs(t, err, &unavailable)
	require.Contains(t, unavailable.Reason, "did not become ready")
	require.Contains(t, unavailable.NextAction, "Approve the companion's audio permission prompt")
}

func TestAudioCaptureCapabilityRequiresAndroidTen(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{"adb -s phone shell getprop ro.build.version.sdk": []byte("28\n")}}
	capability := NewWithRunner(runner, "phone").probeAudioCapture(context.Background())
	require.Equal(t, strategy.StatusUnsupported, capability.Status)
	require.Contains(t, capability.Reason, "Android 10")
	require.Equal(t, []string{"adb -s phone shell getprop ro.build.version.sdk"}, runner.calls)
}

func TestMuxPlaybackAudioProducesVerifiableTrack(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe unavailable")
	}
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "video.mp4")
	wavePath := filepath.Join(dir, "audio.wav")
	makeFixture := func(args ...string) {
		cmd := exec.Command(ffmpeg, append([]string{"-y", "-v", "error"}, args...)...)
		output, runErr := cmd.CombinedOutput()
		require.NoError(t, runErr, string(output))
	}
	makeFixture("-f", "lavfi", "-i", "color=c=black:s=320x240:r=10:d=1", "-an", "-c:v", "mpeg4", videoPath)
	makeFixture("-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=1", "-ac", "2", "-c:a", "pcm_s16le", wavePath)
	video, err := os.ReadFile(videoPath)
	require.NoError(t, err)
	wave, err := os.ReadFile(wavePath)
	require.NoError(t, err)
	result, err := muxPlaybackAudio(context.Background(), video, wave, 100*time.Millisecond)
	require.NoError(t, err)
	outputPath := filepath.Join(dir, "muxed.mp4")
	require.NoError(t, os.WriteFile(outputPath, result, 0o600))
	probe := exec.Command(ffprobe, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=codec_name,sample_rate,channels", "-of", "default=noprint_wrappers=1", outputPath)
	output, err := probe.CombinedOutput()
	require.NoError(t, err, string(output))
	require.Contains(t, string(output), "codec_name=aac")
	require.Contains(t, string(output), "sample_rate=48000")
	require.Contains(t, string(output), "channels=2")
}

func TestAudioVideoAlignmentRejectsUnsafeOffsets(t *testing.T) {
	const base = int64(50_000_000_000)
	offset, err := audioTrimOffset(base, base+250_000_000)
	require.NoError(t, err)
	require.Equal(t, 250*time.Millisecond, offset)
	_, err = audioTrimOffset(base, base-1)
	require.ErrorContains(t, err, "video started before audio")
	_, err = audioTrimOffset(base, base+41_000_000_000)
	require.ErrorContains(t, err, "capture bound")
	_, err = audioTrimOffset(0, base)
	require.ErrorContains(t, err, "timestamps are missing")
}

func TestAudioHelpersRejectInvalidInputs(t *testing.T) {
	for _, id := range []string{"", "../escape", "has space", string(make([]byte, 81))} {
		require.False(t, safeAudioSessionID(id), "session ID %q should be rejected", id)
	}
	require.True(t, safeAudioSessionID("android-recording-123"))
	got, err := parseDeviceUptime([]byte("123.500 45.0\n"))
	require.NoError(t, err)
	require.Equal(t, int64(123500*time.Millisecond), got)
	for _, value := range []string{"", "0 1", "NaN 1", "bad"} {
		_, err := parseDeviceUptime([]byte(value))
		require.Error(t, err)
	}
	_, err = parseDeviceUptime([]byte(json.Number("+Inf").String()))
	require.Error(t, err)
	_, err = muxPlaybackAudio(context.Background(), []byte("not video"), make([]byte, 44), 0)
	require.Error(t, err)
	_, err = muxPlaybackAudio(context.Background(), []byte("video"), []byte("not audio"), time.Duration(math.MaxInt64))
	require.Error(t, err)
}
