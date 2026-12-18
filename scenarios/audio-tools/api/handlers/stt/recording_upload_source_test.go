package stt

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	uploadhandler "audio-tools/handlers/recordinguploads"
	"audio-tools/internal/ai/sttchain"
	sttmocks "audio-tools/internal/ai/sttchain/mocks"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/logx"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/recordinguploads"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	"google.golang.org/protobuf/proto"
)

func TestRecordingScopeFencesStaleBrowserBeforeWriting(t *testing.T) {
	ctx := t.Context()
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	_, jobs, uploads, _ := mountStagedRecordingFixture(t, ctx, filepath.Join(t.TempDir(), "scope.db"), provider)
	list := func(owner string) *connect.Response[sttv1.ListRecordingJobsResponse] {
		t.Helper()
		reply, err := jobs.ListRecordingJobs(ctx, recordingTestRequest(owner, &sttv1.ListRecordingJobsRequest{}))
		require.NoError(t, err)
		return reply
	}
	first := list("owner-a").Header().Get(recordinguploads.OwnerScopeHeader)
	second := list("owner-b").Header().Get(recordinguploads.OwnerScopeHeader)
	require.Regexp(t, `^[a-f0-9]{64}$`, first)
	require.Regexp(t, `^[a-f0-9]{64}$`, second)
	require.NotEqual(t, first, second)
	require.Equal(t, first, list("owner-a").Header().Get(recordinguploads.OwnerScopeHeader))

	key := uuid.NewString()
	input := &sttv1.SubmitRecordingJobRequest{RequestKey: key, Transcription: &sttv1.TranscribeRequest{
		Audio: []byte("recording"), Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV,
	}}
	stale := recordingTestRequest("owner-b", input)
	stale.Header().Set(recordinguploads.OwnerScopeHeader, first)
	_, err := jobs.SubmitRecordingJob(ctx, stale)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Empty(t, list("owner-b").Msg.GetJobs())

	digest := sha256.Sum256([]byte("recording"))
	begin := recordingTestRequest("owner-b", &sttv1.BeginRecordingUploadRequest{
		RequestKey: key, TotalBytes: 9, Sha256: digest[:],
	})
	begin.Header().Set(recordinguploads.OwnerScopeHeader, first)
	_, err = uploads.BeginRecordingUpload(ctx, begin)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	begin.Header().Set(recordinguploads.OwnerScopeHeader, second)
	// A different input under the same key proves the rejected Begin wrote no row.
	begin.Msg.TotalBytes++
	owned, err := uploads.BeginRecordingUpload(ctx, begin)
	require.NoError(t, err)
	require.NotEmpty(t, owned.Msg.GetUploadId())
}

func TestStagedM4ARecordingRelocatesTailIndexAndFailsClosed(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is required for the staged M4A canary")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	standardPath := filepath.Join(dir, "native.m4a")
	faststartPath := filepath.Join(dir, "faststart.m4a")
	ffmpeg := func(args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-nostdin", "-hide_banner", "-loglevel", "error"}, args...)...)
		result, err := cmd.CombinedOutput()
		require.NoError(t, err, "ffmpeg failed: %s", result)
		return result
	}
	ffmpeg("-f", "lavfi", "-i", `aevalsrc=if(between(t\,59\,61)\,0\,0.2*sin(2*PI*440*t)):s=16000:d=125`, "-c:a", "aac", standardPath)
	ffmpeg("-i", standardPath, "-c", "copy", "-movflags", "+faststart", faststartPath)
	pcm := ffmpeg("-xerror", "-i", standardPath, "-f", "s16le", "-ar", "16000", "-ac", "1", "pipe:1")
	standard, err := os.ReadFile(standardPath)
	require.NoError(t, err)
	faststart, err := os.ReadFile(faststartPath)
	require.NoError(t, err)
	var seenMu sync.Mutex
	var seen []byte
	provider := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	provider.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
		seenMu.Lock()
		seen = append(seen, req.Audio...)
		seenMu.Unlock()
		return &sttchain.Result{Text: "fixture", ModelID: "whisper-small", Tier: sttchain.TierLocal}, nil
	}
	_, jobs, uploads, _ := mountStagedRecordingFixture(t, ctx, filepath.Join(dir, "m4a.db"), provider)
	const owner = "m4a-fixture"
	transcribe := func(data []byte) *sttv1.RecordingJob {
		t.Helper()
		digest := sha256.Sum256(data)
		start, err := uploads.BeginRecordingUpload(ctx, recordingTestRequest(owner, &sttv1.BeginRecordingUploadRequest{
			RequestKey: uuid.NewString(), TotalBytes: int64(len(data)), Sha256: digest[:],
		}))
		require.NoError(t, err)
		id := start.Msg.GetUploadId()
		_, err = uploads.AppendRecordingUploadChunk(ctx, recordingTestRequest(owner, &sttv1.AppendRecordingUploadChunkRequest{
			UploadId: id, Data: data, Sha256: digest[:],
		}))
		require.NoError(t, err)
		_, err = uploads.SealRecordingUpload(ctx, recordingTestRequest(owner, &sttv1.SealRecordingUploadRequest{UploadId: id}))
		require.NoError(t, err)
		submitted, err := jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, &sttv1.SubmitRecordingJobRequest{
			RequestKey: uuid.NewString(), SealedUploadId: id, LocalModelId: "whisper-small",
			Transcription: &sttv1.TranscribeRequest{
				Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV, SkipSpeakerVerification: true,
			},
		}))
		require.NoError(t, err)
		var job *sttv1.RecordingJob
		require.Eventually(t, func() bool {
			current, err := jobs.GetRecordingJob(ctx, recordingTestRequest(owner, &sttv1.GetRecordingJobRequest{JobId: submitted.Msg.GetJobId()}))
			if err != nil {
				return false
			}
			job = current.Msg
			return job.GetStatus() == sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED ||
				job.GetStatus() == sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_FAILED
		}, 12*time.Second, 20*time.Millisecond)
		return job
	}

	for _, input := range [][]byte{standard, faststart} {
		calls := provider.CallCount()
		complete := transcribe(input)
		require.Equal(t, sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED, complete.GetStatus(), complete.GetFailureCode())
		require.EqualValues(t, len(pcm)/audioformat.CanonicalBytesPerSample, complete.GetCommittedSamples())
		require.Equal(t, calls+2, provider.CallCount())
		seenMu.Lock()
		completeDigest := sha256.Sum256(seen)
		seen = nil
		seenMu.Unlock()
		require.Equal(t, sha256.Sum256(pcm), completeDigest)
	}

	partial := transcribe(faststart[:len(faststart)*4/5])
	require.Equal(t, sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_FAILED, partial.GetStatus())
	require.Equal(t, "invalid_recording", partial.GetFailureCode())
	require.EqualValues(t, 60*audioformat.CanonicalSampleRate, partial.GetCommittedSamples())
	require.Nil(t, partial.GetResult())
	require.NotNil(t, partial.GetPartialResult())
	require.Equal(t, 5, provider.CallCount())
	t.Logf("tail-index and faststart delivered %d exact PCM bytes each, truncated input retained %d committed samples", len(pcm), partial.GetCommittedSamples())
}

func TestStagedRecordingJobRestartsAndConsumesLargeUpload(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	dsn := filepath.Join(t.TempDir(), "large-recording.db")
	first := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	waiting := make(chan struct{})
	first.TranscribeFn = func(ctx context.Context, req sttchain.Request) (*sttchain.Result, error) {
		if first.CallCount() == 1 {
			if len(req.Audio) != 60*audioformat.CanonicalSampleRate*2 {
				return nil, errors.New("first checkpoint had the wrong PCM window size")
			}
			return stagedWords("first"), nil
		}
		close(waiting)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	db, jobs, uploads, stop := mountStagedRecordingFixture(t, ctx, dsn, first)

	audio := make([]byte, 11<<20+2)
	totalHash := sha256.Sum256(audio)
	const owner = "buyer"
	beginRequest := &sttv1.BeginRecordingUploadRequest{
		RequestKey: uuid.NewString(), TotalBytes: int64(len(audio)), Sha256: totalHash[:],
	}
	begin, err := uploads.BeginRecordingUpload(ctx, recordingTestRequest(owner, beginRequest))
	require.NoError(t, err)
	id := begin.Msg.GetUploadId()
	source := &sttv1.SubmitRecordingJobRequest{
		RequestKey: uuid.NewString(), SealedUploadId: id, LocalModelId: "whisper-small",
		Transcription: &sttv1.TranscribeRequest{Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE},
	}
	_, err = jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, source))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	for sequence, start := 0, 0; start < len(audio); sequence, start = sequence+1, start+recordinguploads.ChunkBytes {
		part := audio[start:min(start+recordinguploads.ChunkBytes, len(audio))]
		hash := sha256.Sum256(part)
		_, err := uploads.AppendRecordingUploadChunk(ctx, recordingTestRequest(owner, &sttv1.AppendRecordingUploadChunkRequest{
			UploadId: id, Sequence: int32(sequence), Data: part, Sha256: hash[:],
		}))
		require.NoError(t, err)
	}
	_, err = uploads.SealRecordingUpload(ctx, recordingTestRequest(owner, &sttv1.SealRecordingUploadRequest{UploadId: id}))
	require.NoError(t, err)
	_, err = jobs.SubmitRecordingJob(ctx, recordingTestRequest("another-owner", source))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	mixed := proto.CloneOf(source)
	mixed.Transcription.Audio = []byte{1, 2}
	_, err = jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, mixed))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	malformed := proto.CloneOf(source)
	malformed.SealedUploadId = "invalid"
	_, err = jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, malformed))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	wrongModel := proto.CloneOf(source)
	wrongModel.LocalModelId = "missing-whisper"
	_, err = jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, wrongModel))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	submitted, err := jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, source))
	require.NoError(t, err)
	require.True(t, submitted.Msg.GetCheckpointed())
	jobID := submitted.Msg.GetJobId()
	getJob := &sttv1.GetRecordingJobRequest{JobId: jobID}
	getUpload := &sttv1.GetRecordingUploadRequest{UploadId: id}
	delUpload := &sttv1.DeleteRecordingUploadRequest{UploadId: id}
	select {
	case <-ctx.Done():
		t.Fatal("first worker did not reach the second window", ctx.Err())
	case <-waiting:
	}
	partial, err := jobs.GetRecordingJob(ctx, recordingTestRequest(owner, getJob))
	require.NoError(t, err)
	require.Equal(t, "first", partial.Msg.GetPartialResult().GetText())
	require.EqualValues(t, 60*audioformat.CanonicalSampleRate, partial.Msg.GetCommittedSamples())

	duplicate := proto.CloneOf(source)
	duplicate.Checkpointed = true
	same, err := jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, duplicate))
	require.NoError(t, err)
	require.Equal(t, jobID, same.Msg.GetJobId())
	duplicate.RequestKey = uuid.NewString()
	_, err = jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, duplicate))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = uploads.DeleteRecordingUpload(ctx, recordingTestRequest("another-owner", delUpload))
	require.NoError(t, err)
	_, err = uploads.DeleteRecordingUpload(ctx, recordingTestRequest(owner, delUpload))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	stop()
	second := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
	second.TranscribeFn = func(_ context.Context, _ sttchain.Request) (*sttchain.Result, error) {
		return stagedWords("later"), nil
	}
	db, jobs, uploads, _ = mountStagedRecordingFixture(t, ctx, dsn, second)
	var complete *sttv1.RecordingJob
	require.Eventually(t, func() bool {
		reply, err := jobs.GetRecordingJob(ctx, recordingTestRequest(owner, getJob))
		if err != nil {
			return false
		}
		complete = reply.Msg
		return complete.GetStatus() == sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED
	}, 10*time.Second, 20*time.Millisecond, "last status: %v", complete)
	require.EqualValues(t, 2, complete.GetAttempt())
	require.EqualValues(t, len(audio)/2, complete.GetCommittedSamples())
	require.Equal(t, "first\nlater\nlater\nlater\nlater\nlater", complete.GetResult().GetText())
	require.Equal(t, 5, second.CallCount(), "resumed worker must only invoke uncommitted windows")
	require.Equal(t, 61.0, complete.GetResult().GetWordTimestamps()[1].GetStartSeconds())
	_, err = uploads.GetRecordingUpload(ctx, recordingTestRequest("another-owner", getUpload))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	receipt, err := uploads.GetRecordingUpload(ctx, recordingTestRequest(owner, getUpload))
	require.NoError(t, err)
	require.True(t, receipt.Msg.GetConsumed())
	require.True(t, receipt.Msg.GetSealed())
	require.EqualValues(t, len(audio), receipt.Msg.GetReceivedBytes())
	resumed, err := uploads.BeginRecordingUpload(ctx, recordingTestRequest(owner, beginRequest))
	require.NoError(t, err)
	require.True(t, resumed.Msg.GetConsumed())
	require.Equal(t, id, resumed.Msg.GetUploadId())
	conflict := proto.CloneOf(beginRequest)
	conflict.Sha256 = make([]byte, 32)
	_, err = uploads.BeginRecordingUpload(ctx, recordingTestRequest(owner, conflict))
	require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	var storedChunks int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM stt_recording_upload_chunks WHERE upload_id = ?`, id).Scan(&storedChunks))
	require.Zero(t, storedChunks)
	same, err = jobs.SubmitRecordingJob(ctx, recordingTestRequest(owner, source))
	require.NoError(t, err)
	require.Equal(t, jobID, same.Msg.GetJobId())
	require.Equal(t, sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED, same.Msg.GetStatus())
}

func stagedWords(word string) *sttchain.Result {
	return &sttchain.Result{Text: word, ProviderID: "local", ModelID: "whisper-small", Tier: sttchain.TierLocal,
		Words: []sttchain.TimedWord{{Word: word, Start: 1, End: 2}}}
}

func mountStagedRecordingFixture(t *testing.T, ctx context.Context, dsn string, provider sttchain.Provider) (*database.RoutedDB, sttconnect.RecordingJobsServiceClient, sttconnect.RecordingUploadsServiceClient, func()) {
	t.Helper()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, database.EnsureSchemas(ctx, db.Primary(), database.SchemaProviderFunc(recordingjobs.Schema), database.SchemaProviderFunc(recordinguploads.Schema)))
	jobRepo, err := recordingjobs.NewSQLite(db, make([]byte, 32))
	require.NoError(t, err)
	uploadRepo, err := recordinguploads.NewSQLite(db, make([]byte, 32))
	require.NoError(t, err)
	service := recordinguploads.New(uploadRepo, schedule.System())
	runtime := recordingjobs.NewRuntime(ctx, jobRepo)
	t.Cleanup(runtime.Close)
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, BatchModels: map[string]sttchain.Provider{"whisper-small": provider}})
	router := mux.NewRouter()
	Module(Deps{Chain: chain, RecordingJobs: runtime, RecordingUploads: service, Logger: logx.Std{}, Clock: schedule.System()}).Mount(router)
	uploadhandler.Module(service).Mount(router)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: r.Header.Get("X-Fixture-Owner")}
		router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), p)))
	}))
	var once sync.Once
	stop := func() {
		once.Do(func() {
			host.Close()
			runtime.Close()
			_ = db.Close()
		})
	}
	t.Cleanup(stop)
	return db, sttconnect.NewRecordingJobsServiceClient(host.Client(), host.URL), sttconnect.NewRecordingUploadsServiceClient(host.Client(), host.URL), stop
}
