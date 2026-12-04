package evidence

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestEvidenceSinkRefusesUnverifiedCapture(t *testing.T) {
	sink := NewEvidenceSink(DefaultPolicy)
	_, err := sink.Put("capture-1", []byte("private"), Result{Requested: true, Policy: DefaultPolicy})
	require.ErrorContains(t, err, "not been verified")
}

func TestCaptureReportValidatesAudioLevelFidelityOrExplicitUnknown(t *testing.T) {
	rms, peak := -18.5, 8192
	measured := CaptureReport{TargetClass: "physical_device", Source: "android-adb", DropAccounting: "unknown", DropReason: "primary encoder source counters unavailable", AudioMetricsStatus: "measured", AudioRMSDBFS: &rms, AudioPeakSample: &peak}
	require.NoError(t, ValidateCaptureReport(measured))
	encoded, err := json.Marshal(measured)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"audio_rms_dbfs":-18.5`)
	require.Contains(t, string(encoded), `"audio_peak_sample":8192`)

	unknown := measured
	unknown.AudioMetricsStatus = "unknown"
	unknown.AudioMetricsReason = "status omitted audio levels"
	unknown.AudioRMSDBFS, unknown.AudioPeakSample = nil, nil
	require.NoError(t, ValidateCaptureReport(unknown))

	invalid := measured
	invalid.AudioPeakSample = nil
	require.ErrorContains(t, ValidateCaptureReport(invalid), "require both")
	invalid = measured
	nan := math.NaN()
	invalid.AudioRMSDBFS = &nan
	require.ErrorContains(t, ValidateCaptureReport(invalid), "PCM bounds")
	invalid = measured
	invalid.AudioMetricsStatus = ""
	require.ErrorContains(t, ValidateCaptureReport(invalid), "explicit measured status")
}

func TestCaptureReportKeepsUnknownDropCountersExplicit(t *testing.T) {
	frames, dropped := 12, 1
	valid := CaptureReport{TargetClass: "physical_device", Source: "android-adb", Width: 1920, Height: 1080, DropAccounting: "measured", DropCounterSource: "fixture-primary-encoder", DropCounterScope: "primary_video_encoder", SourceFrames: &frames, DroppedFrames: &dropped}
	require.NoError(t, ValidateCaptureReport(valid))
	measuredJSON, err := json.Marshal(valid)
	require.NoError(t, err)
	require.Contains(t, string(measuredJSON), `"drop_counter_source":"fixture-primary-encoder"`)
	require.Contains(t, string(measuredJSON), `"source_frames":12`)
	require.Contains(t, string(measuredJSON), `"dropped_frames":1`)
	invalid := valid
	invalid.DroppedFrames = nil
	require.ErrorContains(t, ValidateCaptureReport(invalid), "requires a primary video encoder")
	invalid = valid
	invalid.DropCounterScope = "encoded_pts"
	require.ErrorContains(t, ValidateCaptureReport(invalid), "requires a primary video encoder")
	invalid = valid
	invalid.DropCounterSource = ""
	require.ErrorContains(t, ValidateCaptureReport(invalid), "requires a primary video encoder")
	invalid = valid
	invalid.DropReason = "PTS gap found"
	require.ErrorContains(t, ValidateCaptureReport(invalid), "requires a primary video encoder")

	unknown := CaptureReport{TargetClass: "simulator", Source: "android-adb", DropAccounting: "unknown", DropReason: "source counter unavailable"}
	require.NoError(t, ValidateCaptureReport(unknown))
	encoded, err := json.Marshal(unknown)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), `"dropped_frames":0`)
	require.Contains(t, string(encoded), `"drop_accounting":"unknown"`)
	require.Contains(t, string(encoded), `"drop_reason":"source counter unavailable"`)
	partial := unknown
	partial.SourceFrames = &frames
	require.ErrorContains(t, ValidateCaptureReport(partial), "unknown drop accounting requires a reason")
}

func TestCaptureReportRejectsNegativeTimingAndPartialDimensions(t *testing.T) {
	negative := int64(-1)
	require.ErrorContains(t, ValidateCaptureReport(CaptureReport{TargetClass: "host", Source: "desktop", RequestToVerifiedMS: &negative, VerificationStage: "evidence_persisted", DropAccounting: "not_applicable"}), "cannot be negative")
	require.ErrorContains(t, ValidateCaptureReport(CaptureReport{TargetClass: "host", Source: "desktop", Width: 1920, DropAccounting: "not_applicable"}), "dimensions")
	zero := int64(0)
	require.NoError(t, ValidateCaptureReport(CaptureReport{TargetClass: "fixture", Source: "fake", CaptureAt: ptrTime(time.Now()), FreshnessMS: &zero, DropAccounting: "not_applicable"}))
}

func TestCaptureReportValidatesEncodedAudioVideoOffsetAccounting(t *testing.T) {
	offset := -24.5
	base := CaptureReport{TargetClass: "fixture", Source: "fixture-recorder", DropAccounting: "not_applicable"}
	t.Run("measured signed offset", func(t *testing.T) {
		report := base
		report.EncodedTimeline = &VideoTimeline{AudioVideoOffsetMS: &offset, AudioVideoOffsetAccounting: "measured"}
		require.NoError(t, ValidateCaptureReport(report))
	})
	t.Run("unknown requires reason", func(t *testing.T) {
		report := base
		report.EncodedTimeline = &VideoTimeline{AudioVideoOffsetAccounting: "unknown"}
		require.ErrorContains(t, ValidateCaptureReport(report), "unknown encoded A/V offset requires a reason")
	})
	t.Run("not applicable forbids value", func(t *testing.T) {
		report := base
		report.EncodedTimeline = &VideoTimeline{AudioVideoOffsetMS: &offset, AudioVideoOffsetAccounting: "not_applicable"}
		require.ErrorContains(t, ValidateCaptureReport(report), "not-applicable encoded A/V offset cannot carry")
	})
}

func TestCaptureReportValidatesSupplementalSamplerAccounting(t *testing.T) {
	accepted, thinned, retained := 3, 1, 2
	started := time.Now().UTC()
	counters := &SamplerCounters{Source: "android-adb-exec-out-screencap-png", Scope: "auxiliary_recording_sampler", WindowStartedAt: started, WindowEndedAt: started.Add(time.Second), Attempts: 5, CommandFailures: 1, RejectedFrames: 1, AcceptedFrames: accepted, ThinnedFrames: thinned, RetainedFrames: retained}
	report := CaptureReport{TargetClass: "simulator", Source: "android-adb", DropAccounting: "unknown", DropReason: "primary encoder source counters unavailable", AuxiliarySampler: counters}
	require.NoError(t, ValidateCaptureReport(report))

	counters.RetainedFrames++
	require.ErrorContains(t, ValidateCaptureReport(report), "accepted frames")
	counters.RetainedFrames--
	counters.Attempts++
	require.ErrorContains(t, ValidateCaptureReport(report), "attempts must equal")
	counters.Attempts--

	unsupported := CaptureReport{TargetClass: "simulator", Source: "android-adb", DropAccounting: "unknown", DropReason: "primary encoder source counters unavailable"}
	require.NoError(t, ValidateCaptureReport(unsupported))
	require.Nil(t, unsupported.AuxiliarySampler)
}

func ptrTime(value time.Time) *time.Time { return &value }

func TestInspectImageDimensionsUsesEncodedFrameBounds(t *testing.T) {
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 17, 9))))
	w, h, err := InspectImageDimensions(encoded.Bytes())
	require.NoError(t, err)
	require.Equal(t, 17, w)
	require.Equal(t, 9, h)
	w, h, err = VerifyImageDimensions(encoded.Bytes(), 17, 9)
	require.NoError(t, err)
	require.Equal(t, 17, w)
	require.Equal(t, 9, h)
	_, _, err = VerifyImageDimensions(encoded.Bytes(), 99, 9)
	require.ErrorContains(t, err, "does not match")
	_, _, err = InspectImageDimensions([]byte("not an image"))
	require.ErrorContains(t, err, "inspect captured image dimensions")
}

func TestEvidenceSinkRefusesCaptureVerifiedUnderDifferentPolicy(t *testing.T) {
	sink := NewEvidenceSink(DefaultPolicy)
	_, err := sink.Put("capture-1", []byte("private"), Result{Verified: true, Policy: Policy{}})
	require.ErrorContains(t, err, "policy does not match")
}

func TestRequestedRedactionRejectsEmptyPolicy(t *testing.T) {
	_, err := RedactCapture([]byte("capture"), "text/plain", Policy{}, false, "operator")
	require.ErrorContains(t, err, "requested redaction must name protected regions")
}
