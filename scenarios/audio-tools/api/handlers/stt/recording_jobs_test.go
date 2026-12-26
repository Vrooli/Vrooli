package stt

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"audio-tools/internal/audioformat"
	afmocks "audio-tools/testsupport/audioformat/mocks"
	"audio-tools/internal/logx"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/recordinguploads"
	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
	"audio-tools/internal/stt/diarization"
	sttpipeline "audio-tools/internal/stt/pipeline"
	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

func TestRecordingJobsOwnerControlsRetryAndReadsPersistedResult(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "audio.db"), MaxOpenConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(recordingjobs.Schema), database.SchemaProviderFunc(recordinguploads.Schema)))
	repository, err := recordingjobs.NewSQLite(db, make([]byte, 32))
	require.NoError(t, err)
	runtime := recordingjobs.NewRuntime(ctx, repository)
	t.Cleanup(runtime.Close)
	p := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	seen := make(chan sttchain.Request, 2)
	p.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		seen <- req
		if p.CallCount() == 1 {
			return nil, &sttpipeline.STTBackendError{State: sttpipeline.STTBackendStateDegraded, Transient: true, Message: "fixture provider slow"}
		}
		return &sttchain.Result{Text: "durable local transcript", ModelID: "small", Tier: sttchain.TierLocal}, nil
	}
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"small": p}})
	router := mux.NewRouter()
	Module(Deps{Chain: chain, Logger: logx.Std{}, Clock: schedule.System(), RecordingJobs: runtime}).Mount(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		name := r.Header.Get("X-Fixture-Owner")
		if name != "" {
			ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: name})
		}
		if name == "leased-test-owner" {
			ctx = database.WithTestMode(ctx)
		}
		router.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(server.Close)
	api := sttconnect.NewRecordingJobsServiceClient(server.Client(), server.URL)
	_, err = api.ListRecordingJobs(ctx, recordingTestRequest("", &sttv1.ListRecordingJobsRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = api.ListRecordingJobs(ctx, recordingTestRequest("leased-test-owner", &sttv1.ListRecordingJobsRequest{}))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = api.SubmitRecordingJob(ctx, recordingTestRequest("buyer", &sttv1.SubmitRecordingJobRequest{}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	input := &sttv1.SubmitRecordingJobRequest{RequestKey: "237f73a7-ab95-4ec4-9dd2-cb1c0eff048b", LocalModelId: "missing",
		Transcription: &sttv1.TranscribeRequest{Audio: []byte{1, 0, 2, 0}, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE}}
	_, err = api.SubmitRecordingJob(ctx, recordingTestRequest("buyer", input))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	input.LocalModelId = "small"
	submitted, err := api.SubmitRecordingJob(ctx, recordingTestRequest("buyer", input))
	require.NoError(t, err)
	id := submitted.Msg.GetJobId()
	require.NotEmpty(t, id)
	change := proto.CloneOf(input)
	change.Transcription.Audio = []byte{0, 0}
	_, err = api.SubmitRecordingJob(ctx, recordingTestRequest("buyer", change))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	_, err = api.GetRecordingJob(ctx, recordingTestRequest("alternate", &sttv1.GetRecordingJobRequest{JobId: id}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = api.CancelRecordingJob(ctx, recordingTestRequest("alternate", &sttv1.CancelRecordingJobRequest{JobId: id}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	waitStatus := func(want sttv1.RecordingJobStatus) *sttv1.RecordingJob {
		t.Helper()
		var job *sttv1.RecordingJob
		require.Eventually(t, func() bool {
			result, err := api.GetRecordingJob(ctx, recordingTestRequest("buyer", &sttv1.GetRecordingJobRequest{JobId: id}))
			if err == nil {
				job = result.Msg
			}
			return err == nil && result.Msg.GetStatus() == want
		}, 2*time.Second, 10*time.Millisecond)
		return job
	}
	failed := waitStatus(sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_FAILED)
	require.Equal(t, "local_backend_degraded", failed.GetFailureCode())
	_, err = api.RetryRecordingJob(ctx, recordingTestRequest("buyer", &sttv1.RetryRecordingJobRequest{JobId: id}))
	require.NoError(t, err)
	final := waitStatus(sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED)
	require.EqualValues(t, 2, final.GetAttempt())
	require.Equal(t, "durable local transcript", final.GetResult().GetText())
	require.Empty(t, final.GetResult().GetPolicyDetails()["recording_speaker_attribution"], "a transcript without requested diarization should not report it unavailable")
	require.Equal(t, input.Transcription.Audio, (<-seen).Audio)
	secondAttempt := <-seen
	require.Empty(t, secondAttempt.BYOKKey)
	require.Empty(t, secondAttempt.LPBSToken)
	same, err := api.SubmitRecordingJob(ctx, recordingTestRequest("buyer", input))
	require.NoError(t, err)
	require.Equal(t, id, same.Msg.GetJobId())
	listed, err := api.ListRecordingJobs(ctx, recordingTestRequest("buyer", &sttv1.ListRecordingJobsRequest{}))
	require.NoError(t, err)
	require.Equal(t, "no-store", listed.Header().Get("Cache-Control"))
	require.Len(t, listed.Msg.GetJobs(), 1)
	require.Nil(t, listed.Msg.GetJobs()[0].GetResult())
}

func TestDurableRecordingJobPreservesRequestedDiarization(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "audio.db"), MaxOpenConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(recordingjobs.Schema), database.SchemaProviderFunc(recordinguploads.Schema)))
	repository, err := recordingjobs.NewSQLite(db, make([]byte, 32))
	require.NoError(t, err)
	runtime := recordingjobs.NewRuntime(ctx, repository)
	t.Cleanup(runtime.Close)

	runner := &afmocks.FakeProcessRunner{}
	engine := audioformat.New(audioformat.WithProcessRunner(runner), audioformat.WithFfmpegProbe(func() bool { return true }))
	var transcribed []byte
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{Batch: true})
	provider.TranscribeFn = func(_ context.Context, request sttchain.Request) (*sttchain.Result, error) {
		transcribed = bytes.Clone(request.Audio)
		require.Equal(t, audioformat.CodecPCMS16LE.String(), request.Format)
		return &sttchain.Result{Text: "hello from the durable route", Tier: sttchain.TierLocal, ProviderID: "fake-local", ModelID: "whisper-small",
			DurationSeconds: 1, Words: []sttchain.TimedWord{{Word: "hello", Start: 0.1, End: 0.4}}}, nil
	}
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"whisper-small": provider}})
	diarizer := &diarizationFixture{turns: []diarization.Turn{{Start: 0, End: 1, Speaker: 1}}}
	handler := NewConnectHandler(Deps{Chain: chain, Engine: engine, Diarization: diarizer, Logger: logx.Std{}, Clock: schedule.System(), RecordingJobs: runtime})
	jobs := recordingJobHandler{runtime: runtime, chain: chain}
	ownerCtx := identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "buyer"})
	request := connect.NewRequest(&sttv1.SubmitRecordingJobRequest{RequestKey: "f4c13d0d-07f7-4f71-85b8-b60c1226d738", LocalModelId: "whisper-small",
		Transcription: &sttv1.TranscribeRequest{Audio: make([]byte, audioformat.CanonicalSampleRate*2), Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE, DiarizeSpeakers: true, DenoiseEnabled: true}})
	submitted, err := jobs.SubmitRecordingJob(ownerCtx, request)
	require.NoError(t, err)
	require.True(t, recordingNeedsCheckpointing(request.Msg.GetTranscription(), false, ""), "diarization needs timed checkpointed inference")

	work, err := repository.Claim(ctx, time.Now(), time.Minute)
	require.NoError(t, err)
	encoded, failure := handler.transcribeRecordingJob(ctx, work)
	require.Empty(t, failure)
	require.NotEmpty(t, runner.Calls, "the stored request must retain its denoise opt-in through worker processing")
	require.NoError(t, repository.Finish(ctx, work, encoded, failure, time.Now()))

	completed, err := jobs.GetRecordingJob(ownerCtx, connect.NewRequest(&sttv1.GetRecordingJobRequest{JobId: submitted.Msg.GetJobId()}))
	require.NoError(t, err)
	require.Equal(t, sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED, completed.Msg.GetStatus())
	require.Equal(t, "hello from the durable route", completed.Msg.GetResult().GetText())
	require.Len(t, completed.Msg.GetResult().GetDiarizationTurns(), 1)
	require.Equal(t, "speaker_1", completed.Msg.GetResult().GetDiarizationTurns()[0].GetSpeakerId())
	require.Equal(t, diarizationAvailable, completed.Msg.GetResult().GetPolicyDetails()[diarizationOutcomeKey])
	require.Equal(t, audioformat.WAVFromCanonicalPCM(transcribed), diarizer.payload, "diarization must receive the same enhanced canonical source used by checkpoint ASR")
}

func TestRecordingFailuresPreserveCheckpointBackendStatus(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{err: &sttpipeline.STTBackendError{State: sttpipeline.STTBackendStateStarting, Transient: true}, code: "local_backend_starting"},
		{err: &sttpipeline.STTBackendError{State: sttpipeline.STTBackendStateUnavailable}, code: "local_backend_unavailable"},
		{err: sttchain.ErrUnaryModelUnavailable, code: "local_backend_unavailable"},
		{err: context.DeadlineExceeded, code: "transcription_timeout"},
		{err: errors.New("private provider detail"), code: "local_transcription_failed"},
	} {
		require.Equal(t, tc.code, checkpointFailure(errors.Join(errCheckpointSTT, mapChainError(tc.err))))
	}
}

func recordingTestRequest[T any](owner string, msg *T) *connect.Request[T] {
	request := connect.NewRequest(msg)
	request.Header().Set("X-Fixture-Owner", owner)
	return request
}

func TestRecordingCheckpointSkipsCommittedSamplesOnReclaim(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "audio.db"), MaxOpenConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(recordingjobs.Schema), database.SchemaProviderFunc(recordinguploads.Schema)))
	repo, err := recordingjobs.NewSQLite(db, make([]byte, 32))
	require.NoError(t, err)
	runtime := recordingjobs.NewRuntime(ctx, repo)
	t.Cleanup(runtime.Close)
	input := &sttv1.TranscribeRequest{Audio: make([]byte, 82*audioformat.CanonicalSampleRate*2), Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE}
	encodedInput, err := proto.Marshal(input)
	require.NoError(t, err)
	now := time.Now()
	_, err = repo.Submit(ctx, recordingjobs.Submission{ID: "stable", Owner: "buyer", RequestKey: "same", ModelID: "whisper-small",
		Request: encodedInput, Checkpointed: true}, now)
	require.NoError(t, err)
	old, err := repo.Claim(ctx, now.Add(-time.Minute), 30*time.Second)
	require.NoError(t, err)
	prefix := &sttv1.TranscribeResponse{Text: "first phrase", DurationSeconds: 60, ProviderId: "local", ModelId: "whisper-small",
		PolicyDetails:  map[string]string{speakerExtractionDispositionKey: "original"},
		WordTimestamps: []*sttv1.WordTimestamp{{Word: "first", StartSeconds: 1, EndSeconds: 2}, {Word: " phrase", StartSeconds: 2, EndSeconds: 3}}}
	encodedPrefix, err := proto.Marshal(prefix)
	require.NoError(t, err)
	prefixSample := int64(60 * audioformat.CanonicalSampleRate)
	require.NoError(t, repo.SaveCheckpoint(ctx, old, recordingjobs.Checkpoint{Samples: prefixSample, Result: encodedPrefix}, now.Add(-time.Minute)))
	work, err := repo.Claim(ctx, now, time.Minute)
	require.NoError(t, err)
	require.EqualValues(t, 2, work.Attempt)
	require.ErrorIs(t, repo.SaveCheckpoint(ctx, old, recordingjobs.Checkpoint{Samples: prefixSample + 1, Result: encodedPrefix}, now), recordingjobs.ErrLeaseLost)
	partial, err := recordingJobResponse(work.Job, nil)
	require.NoError(t, err)
	require.Equal(t, "first phrase", partial.Msg.GetPartialResult().GetText())
	require.Equal(t, "original", partial.Msg.GetPartialResult().GetPolicyDetails()[speakerExtractionDispositionKey])
	require.Empty(t, partial.Msg.GetPartialResult().GetPolicyDetails()["recording_speaker_attribution"], "partial transcripts without requested diarization should not report it unavailable")
	require.Equal(t, prefixSample, partial.Msg.GetCommittedSamples())
	p := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	p.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		require.Len(t, req.Audio, 22*audioformat.CanonicalSampleRate*2)
		return &sttchain.Result{Text: "second phrase", ProviderID: "local", ModelID: "whisper-small", Tier: sttchain.TierLocal,
			Words: []sttchain.TimedWord{{Word: "second", Start: 1, End: 2}, {Word: " phrase", Start: 2, End: 3}}}, nil
	}
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"whisper-small": p}})
	h := NewConnectHandler(Deps{Chain: chain, RecordingJobs: runtime, Logger: logx.Std{}, Clock: schedule.System()})
	result, failure := h.transcribeRecordingJob(ctx, work)
	require.Empty(t, failure)
	require.Equal(t, 1, p.CallCount(), "committed inference must not run twice")
	require.NoError(t, repo.Finish(ctx, work, result, failure, time.Now()))
	finished, err := recordingJobResponse(repo.Get(ctx, "buyer", work.ID))
	require.NoError(t, err)
	require.Nil(t, finished.Msg.GetPartialResult())
	require.EqualValues(t, 82*audioformat.CanonicalSampleRate, finished.Msg.GetCommittedSamples())
	require.Equal(t, "first phrase\nsecond phrase", finished.Msg.GetResult().GetText())
	require.Equal(t, "incomplete", finished.Msg.GetResult().GetPolicyDetails()[speakerExtractionDispositionKey])
	require.Equal(t, "\nsecond", finished.Msg.GetResult().GetWordTimestamps()[2].GetWord())
	require.Equal(t, 61.0, finished.Msg.GetResult().GetWordTimestamps()[2].GetStartSeconds())
	list, err := repo.List(ctx, "buyer")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Nil(t, list[0].Checkpoint.Result)
}

func TestRecordingWindowTimingUsesCaptionUnicodeEquivalence(t *testing.T) {
	for _, tc := range []struct {
		transcript string
		token      string
		compatible bool
	}{
		{transcript: "Café", token: "CAFE\u0301", compatible: true},
		{transcript: "Width 12", token: "Ｗｉｄｔｈ １２", compatible: true},
		{transcript: "कि", token: "कु", compatible: false},
		{transcript: "क्", token: "क", compatible: false},
		{transcript: "ΟΣ", token: "ος", compatible: true},
	} {
		part := &sttv1.TranscribeResponse{Text: tc.transcript,
			WordTimestamps: []*sttv1.WordTimestamp{{Word: tc.token, StartSeconds: 1, EndSeconds: 2}}}
		_, ok := recordingWindowTimes(part, 0, 3)
		require.Equal(t, tc.compatible, ok, "%q against %q", tc.transcript, tc.token)
	}
}

func TestCheckpointedTranscriptsSurviveMissingTimingsButDoNotOfferBrokenCaptions(t *testing.T) {
	const rate = audioformat.CanonicalSampleRate
	output := &sttv1.TranscribeResponse{Text: "first", ProviderId: "local", ModelId: "small",
		PolicyDetails:  map[string]string{speakerExtractionDispositionKey: "original"},
		WordTimestamps: []*sttv1.WordTimestamp{{Word: "first", StartSeconds: 1, EndSeconds: 2}}}
	part := &sttv1.TranscribeResponse{Text: "second", ProviderId: "local", ModelId: "small",
		PolicyDetails:  map[string]string{speakerExtractionDispositionKey: "separated"},
		WordTimestamps: []*sttv1.WordTimestamp{{Word: "second", StartSeconds: 1, EndSeconds: 12}}}
	window := recordingjobs.Window{StartSample: 60 * rate, EndSample: 70 * rate}
	require.NoError(t, mergeRecordingWindow(output, part, window))
	require.Equal(t, "first\nsecond", output.GetText())
	require.Equal(t, 70.0, output.GetDurationSeconds())
	require.Empty(t, output.GetWordTimestamps())
	require.Equal(t, "unavailable", output.GetPolicyDetails()["recording_word_timing"])
	require.Equal(t, "mixed", output.GetPolicyDetails()[speakerExtractionDispositionKey])
	part.ModelId = "other"
	require.ErrorIs(t, mergeRecordingWindow(output, part, window), errCheckpointTimes)
}

func TestCheckpointedTranscriptsRetainValidatedPartialTimings(t *testing.T) {
	const rate = audioformat.CanonicalSampleRate
	output := &sttv1.TranscribeResponse{ProviderId: "local", ModelId: "small"}
	part := &sttv1.TranscribeResponse{
		Text: "I have more", ProviderId: "local", ModelId: "small",
		PolicyDetails: map[string]string{"word_timing": "partial"},
		WordTimestamps: []*sttv1.WordTimestamp{
			{Word: " have", StartSeconds: 4, EndSeconds: 4.2},
			{Word: " more", StartSeconds: 4.2, EndSeconds: 4.5},
		},
	}
	window := recordingjobs.Window{StartSample: 60 * rate, EndSample: 70 * rate}
	require.NoError(t, mergeRecordingWindow(output, part, window))
	require.Equal(t, "I have more", output.GetText())
	require.Len(t, output.GetWordTimestamps(), 2)
	require.InDelta(t, 64.0, output.GetWordTimestamps()[0].GetStartSeconds(), 1e-9)
	require.Equal(t, "partial", output.GetPolicyDetails()["recording_word_timing"])
}

func TestCheckpointedSpeakerExtractionDescribesAllCommittedWindows(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		windows    []string
	}{
		{"disabled", "", []string{"", ""}},
		{"original", "original", []string{"original", "original"}},
		{"rejected", "rejected", []string{"rejected", "rejected"}},
		{"mixed", "mixed", []string{"separated", "rejected", "separated"}},
		{"legacy prefix", "incomplete", []string{"", "separated", "separated"}},
		{"disabled continuation", "incomplete", []string{"separated", "", "original"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := &sttv1.TranscribeResponse{}
			for i, disposition := range tc.windows {
				part := &sttv1.TranscribeResponse{}
				if disposition != "" {
					part.PolicyDetails = map[string]string{speakerExtractionDispositionKey: disposition}
				}
				if disposition == "rejected" {
					part.Filtered, part.FilterReason = true, "speaker not matched"
				}
				window := recordingjobs.Window{
					StartSample: int64(i * audioformat.CanonicalSampleRate),
					EndSample:   int64((i + 1) * audioformat.CanonicalSampleRate),
				}
				require.NoError(t, mergeRecordingWindow(out, part, window))
				encoded, err := proto.Marshal(out)
				require.NoError(t, err)
				out = &sttv1.TranscribeResponse{}
				require.NoError(t, proto.Unmarshal(encoded, out))
			}
			require.Equal(t, tc.want, out.GetPolicyDetails()[speakerExtractionDispositionKey])
			require.Equal(t, tc.want == "rejected", out.GetFiltered())
		})
	}
}
