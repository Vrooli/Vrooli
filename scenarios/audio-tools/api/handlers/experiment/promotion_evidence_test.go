//go:build audio_lab

package experiment

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	evalhandler "audio-tools/handlers/eval"
	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/blobbytes"
	inteval "audio-tools/internal/eval"
	intexp "audio-tools/internal/experiment"
	"audio-tools/internal/logx"
	trustfloor "audio-tools/internal/qualification"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage/storagetest"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	expv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	expconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment/experiment_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

// [REQ:ATD-P0-002] Persisted evidence may accumulate only full realtime rungs.
func TestPromotionVerdictsForMeasurements_AccumulatesPersistedRealtimeRungs(t *testing.T) {
	verdicts := promotionVerdictsForMeasurements(replayMeasurements(&evalv1.EvalReport{QualityMeasured: true, PerStrategy: []*evalv1.StrategyReport{
		{EngineId: "kyutai", Strategy: "passthrough", Wer: 0.12, ReplayLane: "realtime", PerClip: []*evalv1.ClipReport{{AudioDurationMs: 30_000}}},
		{EngineId: "kyutai", Strategy: "passthrough", Wer: 0.08, ReplayLane: "realtime", PerClip: []*evalv1.ClipReport{{AudioDurationMs: 60_000}}},
		{EngineId: "kyutai", Strategy: "passthrough", Wer: 0.01, ReplayLane: "deterministic", PerClip: []*evalv1.ClipReport{{AudioDurationMs: 60 * 60 * 1000}}},
	}}), nil)
	require.Len(t, verdicts, 1)
	require.NotContains(t, verdicts[0].GetReasons(), "missing duration profile: 30_seconds")
	require.NotContains(t, verdicts[0].GetReasons(), "missing duration profile: 1_minute")
	require.Contains(t, verdicts[0].GetReasons(), "missing duration profile: 60_minutes")
}

// [REQ:ATD-P0-002] A persisted quality failure must remain visible after the
// report is reduced to promotion measurements; duration evidence cannot mask
// a threshold-sized dropped span.
func TestPromotionVerdictsForMeasurements_RejectsObservedSafetyFailure(t *testing.T) {
	verdicts := promotionVerdictsForMeasurements([]trustfloor.ReplayMeasurement{{
		EngineID:        "whisper-local",
		WER:             0.01,
		ReplayLane:      "realtime",
		ClipDurationsMS: []int64{60 * 60 * 1000},
		SafetyObserved:  true,
		SafetyPassed:    false,
	}}, nil)
	require.Len(t, verdicts, 1)
	require.Contains(t, verdicts[0].GetReasons(), "dropped-span rate exceeds trust threshold")
}

func TestPromotionVerdictsForMeasurements_SeparatesStrategiesAndRejectsLegacyRows(t *testing.T) {
	verdicts := promotionVerdictsForMeasurements(replayMeasurements(&evalv1.EvalReport{QualityMeasured: true, PerStrategy: []*evalv1.StrategyReport{
		{EngineId: "whisper-local", Strategy: "batch", Wer: 0.01, ReplayLane: "realtime", Safety: &evalv1.SafetyGateReport{Passed: false}},
		{EngineId: "whisper-local", Strategy: "vad_segment", Wer: 0.01, ReplayLane: "realtime", Safety: &evalv1.SafetyGateReport{Passed: true}},
		{EngineId: "whisper-local", Wer: 0.01, ReplayLane: "realtime", Safety: &evalv1.SafetyGateReport{Passed: false}},
	}}), nil)
	require.Len(t, verdicts, 2)
	byStrategy := map[string]*evalv1.PromotionVerdict{}
	for _, verdict := range verdicts {
		byStrategy[verdict.GetStrategy()] = verdict
	}
	require.Contains(t, byStrategy["batch"].GetReasons(), "dropped-span rate exceeds trust threshold")
	require.NotContains(t, byStrategy["vad_segment"].GetReasons(), "dropped-span rate exceeds trust threshold")
}

func TestReplayMeasurementsIgnoresUnmeasuredQualityRows(t *testing.T) {
	got := replayMeasurements(&evalv1.EvalReport{PerStrategy: []*evalv1.StrategyReport{{
		EngineId: "kyutai", Strategy: "passthrough", ReplayLane: "realtime",
	}}})
	require.Empty(t, got, "quality-disabled or legacy reports must not contribute zero-value WER")
}

func TestSameQualificationMachine_RequiresStableHostAndArchitecture(t *testing.T) {
	require.True(t, sameQualificationMachine([]byte(`{"host":"runner","goos":"linux","goarch":"amd64"}`), []byte(`{"host":"runner","goos":"linux","goarch":"amd64"}`)))
	require.False(t, sameQualificationMachine([]byte(`{"host":"runner-a","goos":"linux","goarch":"amd64"}`), []byte(`{"host":"runner-b","goos":"linux","goarch":"amd64"}`)))
	require.False(t, sameQualificationMachine([]byte(`{}`), []byte(`{}`)))
}

// [REQ:ATD-P0-002] Dedicated artifacts are the only way browser, recovery,
// interval, device, and fault gates may become promotable for a provider cell.
func TestPromotionVerdictsForMeasurements_UsesDedicatedQualificationArtifactsForExactCell(t *testing.T) {
	measurements := []trustfloor.ReplayMeasurement{{
		EngineID: "kyutai", Strategy: "passthrough", PolicyProfile: "dictation",
		WER: 0.01, ReplayLane: "realtime", SafetyObserved: true, SafetyPassed: true,
		ClipDurationsMS: []int64{60 * 60 * 1000},
	}}
	qualification := []trustfloor.QualificationMeasurement{
		{EngineID: "kyutai", Strategy: "passthrough", PolicyProfile: "dictation", Kind: trustfloor.QualificationIntervalAccounting, Passed: true, AllIntervalsAccounted: true},
		{EngineID: "kyutai", Strategy: "passthrough", PolicyProfile: "dictation", Kind: trustfloor.QualificationBoundedRecovery, Passed: true},
		{EngineID: "kyutai", Strategy: "passthrough", PolicyProfile: "dictation", Kind: trustfloor.QualificationBrowserProductPath, Passed: true, ArtifactRef: "run-1"},
		{EngineID: "kyutai", Strategy: "passthrough", PolicyProfile: "dictation", Kind: trustfloor.QualificationDevice, Passed: true},
	}
	for _, fault := range trustfloor.RequiredFaults {
		qualification = append(qualification, trustfloor.QualificationMeasurement{
			EngineID: "kyutai", Strategy: "passthrough", PolicyProfile: "dictation",
			Kind: trustfloor.QualificationFault, FaultProfile: fault, Passed: true, ArtifactRef: "run-1",
		})
	}
	// A passing artifact for another strategy must not qualify this cell.
	qualification = append(qualification, trustfloor.QualificationMeasurement{
		EngineID: "kyutai", Strategy: "vad_segment", PolicyProfile: "dictation",
		Kind: trustfloor.QualificationFault, FaultProfile: "provider_busy", Passed: true, ArtifactRef: "different-run",
	})

	verdicts := promotionVerdictsForMeasurements(measurements, qualification)
	require.Len(t, verdicts, 1)
	require.True(t, verdicts[0].GetStable(), verdicts[0].GetReasons())
}

func TestPromotionVerdictsForMeasurements_IntervalAccountingCannotImplicitlyClearDeliveryFailures(t *testing.T) {
	measurements := []trustfloor.ReplayMeasurement{{
		EngineID: "kyutai", Strategy: "passthrough", WER: 0.01,
	}}
	qualification := []trustfloor.QualificationMeasurement{{
		EngineID: "kyutai", Strategy: "passthrough", Kind: trustfloor.QualificationIntervalAccounting,
		Passed: true, AllIntervalsAccounted: true, DuplicateCommittedSegments: 1, SilentTerminalOutcomes: 1,
	}}
	verdicts := promotionVerdictsForMeasurements(measurements, qualification)
	require.Len(t, verdicts, 1)
	require.Contains(t, verdicts[0].GetReasons(), "duplicate committed segments were observed")
	require.Contains(t, verdicts[0].GetReasons(), "silent terminal outcomes were observed")
}

func TestPromotionVerdictsForMeasurements_ShowsFailedQualificationArtifact(t *testing.T) {
	verdicts := promotionVerdictsForMeasurements([]trustfloor.ReplayMeasurement{{
		EngineID: "kyutai", Strategy: "passthrough", WER: 0.01,
	}}, []trustfloor.QualificationMeasurement{{
		EngineID: "kyutai", Strategy: "passthrough", Kind: trustfloor.QualificationFault,
		FaultProfile: "provider_busy", Passed: false,
	}})
	require.Len(t, verdicts, 1)
	require.Contains(t, verdicts[0].GetReasons(), "qualification evidence failed: fault:provider_busy")
}

func TestPromotionVerdictsForMeasurements_SeparatesModelVersions(t *testing.T) {
	measurements := []trustfloor.ReplayMeasurement{
		{EngineID: "kyutai", ModelID: "kyutai/stt-1b-en_fr@0.2.0", Strategy: "passthrough", WER: 0.01},
		{EngineID: "kyutai", ModelID: "kyutai/stt-2b@0.3.0", Strategy: "passthrough", WER: 0.01},
	}
	qualification := []trustfloor.QualificationMeasurement{{
		EngineID: "kyutai", ModelID: "kyutai/stt-1b-en_fr@0.2.0", Strategy: "passthrough",
		Kind: trustfloor.QualificationFault, FaultProfile: "provider_busy", Passed: true, ArtifactRef: "run-1",
	}, {
		EngineID: "kyutai", ModelID: "kyutai/stt-1b-en_fr@0.2.0", Strategy: "passthrough",
		Kind: trustfloor.QualificationBrowserProductPath, Passed: true, ArtifactRef: "run-1",
	}}
	verdicts := promotionVerdictsForMeasurements(measurements, qualification)
	require.Len(t, verdicts, 2)
	byModel := map[string]*evalv1.PromotionVerdict{}
	for _, verdict := range verdicts {
		byModel[verdict.GetModelId()] = verdict
	}
	require.NotContains(t, byModel["kyutai/stt-1b-en_fr@0.2.0"].GetReasons(), "missing fault profile: provider_busy")
	require.Contains(t, byModel["kyutai/stt-2b@0.3.0"].GetReasons(), "missing fault profile: provider_busy")
}

func TestQualificationMeasurements_RejectsDifferentMachine(t *testing.T) {
	items := []intexp.QualificationEvidence{
		{EngineID: "kyutai", Strategy: "passthrough", Kind: trustfloor.QualificationFault, FaultProfile: "provider_busy", Passed: true, MachineJSON: []byte(`{"host":"runner-a","goos":"linux","goarch":"amd64"}`)},
		{EngineID: "kyutai", Strategy: "passthrough", Kind: trustfloor.QualificationFault, FaultProfile: "delayed_ready", Passed: true, MachineJSON: []byte(`{"host":"runner-b","goos":"linux","goarch":"amd64"}`)},
	}
	got := qualificationMeasurements([]byte(`{"host":"runner-a","goos":"linux","goarch":"amd64"}`), items)
	require.Len(t, got, 1)
	require.Equal(t, "provider_busy", got[0].FaultProfile)
}

func TestReplayMeasurementsRejectsHistoricalPrivateClipErrors(t *testing.T) {
	const private = "private provider payload"
	report := &evalv1.EvalReport{QualityMeasured: true, PerStrategy: []*evalv1.StrategyReport{{
		EngineId: "whisper-local", Strategy: "passthrough", ReplayLane: "realtime",
		PerClip: []*evalv1.ClipReport{{AudioDurationMs: 3_600_000, Error: private}},
	}}}
	verdicts := promotionVerdictsForMeasurements(replayMeasurements(report), nil)
	require.Len(t, verdicts, 1)
	require.False(t, verdicts[0].GetStable())
	require.Contains(t, verdicts[0].GetReasons(), trustfloor.ReplayIncompleteReason(1, 1))
	require.Contains(t, verdicts[0].GetReasons(), "missing WER evidence")
	require.Contains(t, verdicts[0].GetReasons(), "missing duration profile: 60_minutes")
	require.NotContains(t, verdicts[0].String(), private)
}

func TestPersistedIncompleteReasonAcceptsOnlyCountDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		stored, want string
	}{
		{stored: "Completed 1/2 quality passes and 1/3 latency repeats. " + trustfloor.ReplayIncompleteMessage,
			want: "Completed 1/2 quality passes and 1/3 latency repeats. " + trustfloor.ReplayIncompleteMessage},
		{stored: "Completed 1/2 deterministic repeats for this provider cell. " + trustfloor.ReplayIncompleteMessage,
			want: "Completed 1/2 deterministic repeats for this provider cell. " + trustfloor.ReplayIncompleteMessage},
		{stored: trustfloor.ReplayIncompleteReason(1, 2), want: trustfloor.ReplayIncompleteReason(1, 2)},
		{stored: "private provider text. " + trustfloor.ReplayIncompleteMessage, want: trustfloor.ReplayIncompleteMessage},
		{stored: trustfloor.ReplayIncompleteMessage + "\nprivate provider text", want: trustfloor.ReplayIncompleteMessage},
	} {
		t.Run(tc.stored, func(t *testing.T) {
			row := &evalv1.StrategyReport{Warnings: []*evalv1.ReportWarning{{
				Code: trustfloor.ReplayIncompleteWarningCode, Message: tc.stored,
			}}}
			require.Equal(t, tc.want, persistedIncompleteReason(row))
		})
	}
}

func TestIncompleteReplaySurvivesDurableReportRead(t *testing.T) {
	ctx := context.Background()
	const private = "private provider payload"
	const engine, model, strategy = "whisper-local", "whisper-small", "passthrough"
	const machine = `{"host":"runner","goos":"linux","goarch":"amd64"}`
	storagetest.IsolateStorage(t)
	data := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, data,
		database.SchemaProviderFunc(intexp.Schema), database.SchemaProviderFunc(trustfloor.Schema)))
	clock := schedule.System()
	repo := intexp.NewSQLiteRepository(data, clock)
	blobs, err := blobbytes.NewFilesystem("reports", t.TempDir(), "audio-tools")
	require.NoError(t, err)
	service := intexp.NewService(repo, blobs)
	manager := intexp.NewManager(intexp.Config{Service: service, Clock: clock})
	_, handler := expconnect.NewExperimentServiceHandler(NewConnectHandler(Deps{
		Manager: manager, Service: service, Logger: logx.Std{},
	}))
	server := httptest.NewServer(handler)
	defer server.Close()
	client := expconnect.NewExperimentServiceClient(server.Client(), server.URL)

	store := func(report *evalv1.EvalReport) string {
		t.Helper()
		item, err := repo.CreateExperiment(ctx, intexp.Experiment{
			Name: "fixture", Status: intexp.StatusSucceeded, MachineJSON: []byte(machine),
		})
		require.NoError(t, err)
		encoded, err := protojson.Marshal(report)
		require.NoError(t, err)
		written, err := service.StoreReport(ctx, item, encoded, "application/json", clock.Now())
		require.NoError(t, err)
		require.NotEmpty(t, written.ResultRef)
		return item.ID
	}
	read := func(id string) *evalv1.EvalReport {
		t.Helper()
		response, err := client.GetExperimentReport(ctx, connect.NewRequest(&expv1.GetExperimentReportRequest{Id: id}))
		require.NoError(t, err)
		return response.Msg.GetReport()
	}
	for _, kind := range []string{
		trustfloor.QualificationIntervalAccounting, trustfloor.QualificationBoundedRecovery,
		trustfloor.QualificationBrowserProductPath, trustfloor.QualificationDevice,
	} {
		_, err := service.RecordQualificationEvidence(ctx, intexp.QualificationEvidence{
			EngineID: engine, ModelID: model, Strategy: strategy, Kind: kind, Passed: true,
			ArtifactRef: "owned-fixture", MachineJSON: []byte(`{"host":"runner","goos":"linux","goarch":"amd64","all_intervals_accounted":true,"duplicate_committed_segments":0,"silent_terminal_outcomes":0}`),
		})
		require.NoError(t, err)
	}
	for _, fault := range trustfloor.RequiredFaults {
		_, err := service.RecordQualificationEvidence(ctx, intexp.QualificationEvidence{
			EngineID: engine, ModelID: model, Strategy: strategy, Kind: trustfloor.QualificationFault, FaultProfile: fault,
			Passed: true, ArtifactRef: "owned-fixture", MachineJSON: []byte(machine),
		})
		require.NoError(t, err)
	}
	legacy := store(&evalv1.EvalReport{QualityMeasured: true, PerStrategy: []*evalv1.StrategyReport{{
		EngineId: engine, ModelId: model, Strategy: strategy, ReplayLane: "realtime", Wer: 0.03,
		PerClip: []*evalv1.ClipReport{{AudioDurationMs: 3_600_000}},
		Safety:  &evalv1.SafetyGateReport{Passed: true},
	}}})
	legacyVerdict := read(legacy).GetPromotionVerdicts()[0]
	require.True(t, legacyVerdict.GetStable(), legacyVerdict.GetReasons())

	options := inteval.DefaultEvalOptions()
	report := inteval.RunReport(ctx, []inteval.Clip{{ID: "private-clip", PCM: []byte{0, 0}, SampleRate: 16_000, Reference: "private reference"}}, []inteval.StrategySpec{{
		Kind: strategy, EngineID: engine, ModelID: model, ReplayLane: "realtime", CellID: engine + "/" + strategy + "/realtime",
		BuildSession: func(inteval.Clip) (inteval.Session, *inteval.MeteredProvider) {
			return func(_ context.Context, chunks <-chan sttchain.AudioChunk, events chan<- sttchain.StreamEvent) error {
				defer close(events)
				for range chunks {
				}
				return errors.New(private)
			}, nil
		},
	}}, options)
	reason := report.PerStrategy[0].IncompleteReason()
	require.NotEmpty(t, reason)
	require.NotContains(t, reason, private)
	direct := inteval.PromotionVerdicts(report)
	require.Len(t, direct, 1)
	require.Equal(t, strategy, direct[0].Strategy)
	require.False(t, direct[0].Stable)
	require.Contains(t, direct[0].Reasons, reason)
	require.Contains(t, direct[0].Reasons, "missing WER evidence")

	for _, projection := range []struct {
		name            string
		convert         func(inteval.EvalReport) *evalv1.EvalReport
		privateRetained bool
	}{
		{name: "metrics_only", convert: evalhandler.MetricsOnlyReportToProto},
		{name: "private", convert: evalhandler.ReportToProto, privateRetained: true},
	} {
		t.Run(projection.name, func(t *testing.T) {
			id := store(projection.convert(report))
			stored := read(id)
			row := stored.GetPerStrategy()[0]
			require.Equal(t, trustfloor.ReplayIncompleteVerdict, row.GetVerdict())
			require.Condition(t, func() bool { return projection.privateRetained == (row.GetPerClip()[0].GetError() == private) })
			require.NotEmpty(t, row.GetWarnings())
			require.Contains(t, promotionVerdictReasons(stored), reason)
			require.NotContains(t, stored.GetPromotionVerdicts()[0].String(), private)
			require.False(t, stored.GetPromotionVerdicts()[0].GetStable())
			require.Contains(t, promotionVerdictReasons(read(legacy)), reason,
				"reading a previously valid complete report must retain an observed same-cell failure")
			comparison, err := client.CompareExperiments(ctx, connect.NewRequest(&expv1.CompareExperimentsRequest{Ids: []string{legacy, id}}))
			require.NoError(t, err)
			require.Len(t, comparison.Msg.GetExperiments(), 2)
			for _, item := range comparison.Msg.GetExperiments() {
				require.Contains(t, promotionVerdictReasons(item.GetReport()), reason)
			}
		})
	}
}

func promotionVerdictReasons(report *evalv1.EvalReport) []string {
	return report.GetPromotionVerdicts()[0].GetReasons()
}
