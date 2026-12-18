package stt

import (
	"context"
	"errors"
	"strings"
	"time"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/modelcatalog"
	"audio-tools/internal/protomap"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/recordinguploads"
	sttpipeline "audio-tools/internal/stt/pipeline"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type recordingJobHandler struct {
	runtime *recordingjobs.Runtime
	chain   *sttchain.Chain
}

func (h recordingJobHandler) SubmitRecordingJob(ctx context.Context, req *connect.Request[sttv1.SubmitRecordingJobRequest]) (*connect.Response[sttv1.RecordingJob], error) {
	owner, err := h.owner(ctx, req.Header().Get(recordinguploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	input := req.Msg.GetTranscription()
	key, keyErr := uuid.Parse(req.Msg.GetRequestKey())
	if keyErr != nil || key == uuid.Nil || protomap.AudioFormatFromProto(input.GetFormat()) == "" ||
		len(input.GetInitialPrompt()) > 4096 || len(input.GetLanguage()) > 40 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("recording requires a request UUID and supported audio format"))
	}
	uploadID := req.Msg.GetSealedUploadId()
	if err := validateRecordingSource(input.GetAudio(), uploadID); err != nil {
		return nil, err
	}
	// Speaker-attributed words require the local Whisper path with timestamps.
	// A diarization request therefore opts into checkpointing even for a small
	// inline recording; otherwise the transcript and speaker turns cannot be
	// joined at word level.
	checkpointed := recordingNeedsCheckpointing(input, req.Msg.GetCheckpointed(), uploadID)
	requestedModelID := req.Msg.GetLocalModelId()
	if len(requestedModelID) > 200 || strings.ContainsRune(requestedModelID, '\x00') {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid local model ID"))
	}
	modelID := requestedModelID
	if modelID == "" {
		modelID = h.chain.DefaultLocalBatchModel()
	}
	if !h.chain.SupportsLocalBatchModel(modelID) {
		modelID = ""
	}
	if checkpointed && modelID != "" {
		model, ok := modelcatalog.Default().ByID(modelID)
		if !ok || model.Runtime != "whisper.cpp" {
			modelID = ""
		}
	}
	stored, err := proto.Marshal(&sttv1.TranscribeRequest{Audio: input.Audio, Format: input.Format,
		Language: input.Language, InitialPrompt: input.InitialPrompt,
		SkipSpeakerVerification: skipSpeakerVerification(input), DiarizeSpeakers: input.GetDiarizeSpeakers(),
		DenoiseEnabled: input.GetDenoiseEnabled()})
	if err != nil {
		return nil, recordingJobError(err)
	}
	job, err := h.runtime.Repository.Submit(ctx, recordingjobs.Submission{
		ID: uuid.NewString(), Owner: owner, RequestKey: key.String(), ModelID: modelID,
		RequestedModelID: requestedModelID, Checkpointed: checkpointed, UploadID: uploadID, Request: stored}, time.Now())
	if checkpointed && errors.Is(err, recordingjobs.ErrModel) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("checkpointed transcription requires a local Whisper model with word timings"))
	}
	h.runtime.Notify()
	return recordingJobResponse(job, err)
}

func (h recordingJobHandler) GetRecordingJob(ctx context.Context, req *connect.Request[sttv1.GetRecordingJobRequest]) (*connect.Response[sttv1.RecordingJob], error) {
	owner, err := h.owner(ctx, req.Header().Get(recordinguploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	return recordingJobResponse(h.runtime.Repository.Get(ctx, owner, req.Msg.GetJobId()))
}

func (h recordingJobHandler) ListRecordingJobs(ctx context.Context, req *connect.Request[sttv1.ListRecordingJobsRequest]) (*connect.Response[sttv1.ListRecordingJobsResponse], error) {
	owner, err := h.owner(ctx, req.Header().Get(recordinguploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	jobs, err := h.runtime.Repository.List(ctx, owner)
	if err != nil {
		return nil, recordingJobError(err)
	}
	response := &sttv1.ListRecordingJobsResponse{}
	for _, job := range jobs {
		status, err := recordingJobResponse(job, nil)
		if err != nil {
			return nil, err
		}
		response.Jobs = append(response.Jobs, status.Msg)
	}
	reply := recordingNoStore(response)
	reply.Header().Set(recordinguploads.OwnerScopeHeader, h.runtime.Repository.OwnerScope(owner))
	return reply, nil
}

func (h recordingJobHandler) CancelRecordingJob(ctx context.Context, req *connect.Request[sttv1.CancelRecordingJobRequest]) (*connect.Response[sttv1.RecordingJob], error) {
	owner, err := h.owner(ctx, req.Header().Get(recordinguploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	return recordingJobResponse(h.runtime.Repository.Cancel(ctx, owner, req.Msg.GetJobId(), time.Now()))
}

func (h recordingJobHandler) RetryRecordingJob(ctx context.Context, req *connect.Request[sttv1.RetryRecordingJobRequest]) (*connect.Response[sttv1.RecordingJob], error) {
	owner, err := h.owner(ctx, req.Header().Get(recordinguploads.OwnerScopeHeader))
	if err != nil {
		return nil, err
	}
	job, err := h.runtime.Repository.Retry(ctx, owner, req.Msg.GetJobId(), time.Now())
	h.runtime.Notify()
	return recordingJobResponse(job, err)
}

func (h recordingJobHandler) owner(ctx context.Context, expectedScope string) (string, error) {
	owner, ok := recordinguploads.OwnerKey(ctx)
	if !ok {
		return "", connect.NewError(connect.CodeUnauthenticated, errors.New("sign in to manage recordings"))
	}
	if database.IsTestMode(ctx) {
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.New("recording jobs require an isolated API instance for testing"))
	}
	if h.runtime == nil {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("recording job service is not configured"))
	}
	if expectedScope != "" && !recordinguploads.MatchesOwnerScope(expectedScope, h.runtime.Repository.OwnerScope(owner)) {
		return "", connect.NewError(connect.CodePermissionDenied, errors.New("recording owner changed"))
	}
	return owner, nil
}

func recordingJobResponse(job recordingjobs.Job, err error) (*connect.Response[sttv1.RecordingJob], error) {
	if err != nil {
		return nil, recordingJobError(err)
	}
	statuses := map[recordingjobs.Status]sttv1.RecordingJobStatus{
		recordingjobs.Queued: sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_QUEUED, recordingjobs.Running: sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_RUNNING,
		recordingjobs.Completed: sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED, recordingjobs.Failed: sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_FAILED,
		recordingjobs.Canceled: sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_CANCELED,
	}
	response := &sttv1.RecordingJob{JobId: job.ID, LocalModelId: job.ModelID, Status: statuses[job.Status], Attempt: job.Attempt,
		FailureCode: job.FailureCode, SubmittedAt: timestamppb.New(job.CreatedAt), UpdatedAt: timestamppb.New(job.UpdatedAt)}
	if job.Result != nil {
		response.Result = &sttv1.TranscribeResponse{}
		if err := proto.Unmarshal(job.Result, response.Result); err != nil {
			return nil, recordingJobError(err)
		}
		markRecordingSpeakerAttributionUnavailable(response.Result)
	}
	if job.Checkpoint != nil {
		response.Checkpointed = true
		response.CommittedSamples = job.Checkpoint.Samples
		if job.Checkpoint.Result != nil {
			response.PartialResult = &sttv1.TranscribeResponse{}
			if err := proto.Unmarshal(job.Checkpoint.Result, response.PartialResult); err != nil {
				return nil, recordingJobError(err)
			}
			markRecordingSpeakerAttributionUnavailable(response.PartialResult)
		}
	}
	return recordingNoStore(response), nil
}

func markRecordingSpeakerAttributionUnavailable(result *sttv1.TranscribeResponse) {
	if result.GetPolicyDetails()[diarizationOutcomeKey] != diarizationUnavailable {
		return
	}
	setRecordingPolicyDetail(result, "recording_speaker_attribution", diarizationUnavailable)
}

func recordingNoStore[T any](message *T) *connect.Response[T] {
	response := connect.NewResponse(message)
	response.Header().Set("Cache-Control", "no-store")
	return response
}

func recordingJobError(err error) error {
	switch {
	case errors.Is(err, recordingjobs.ErrNotFound), errors.Is(err, recordinguploads.ErrNotFound):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.Is(err, recordingjobs.ErrConflict):
		return connect.NewError(connect.CodeAlreadyExists, err)
	case errors.Is(err, recordingjobs.ErrCapacity):
		return connect.NewError(connect.CodeResourceExhausted, err)
	case errors.Is(err, recordingjobs.ErrModel), errors.Is(err, recordingjobs.ErrUploadUnavailable),
		errors.Is(err, recordinguploads.ErrUnsealed), errors.Is(err, recordinguploads.ErrHeldByJob):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		return connect.NewError(connect.CodeInternal, errors.New("recording job storage is unavailable"))
	}
}

func (h *connectHandler) transcribeRecordingJob(ctx context.Context, work recordingjobs.Work) ([]byte, string) {
	message := &sttv1.TranscribeRequest{}
	if len(work.Request) == 0 || proto.Unmarshal(work.Request, message) != nil {
		return nil, "invalid_recording"
	}
	if work.UploadID != "" {
		return h.transcribeStagedRecording(ctx, work, message)
	}
	if len(message.GetAudio()) == 0 {
		return nil, "invalid_recording"
	}
	if work.Checkpoint != nil {
		return h.transcribeCheckpointedRecording(ctx, work, message)
	}
	response, err := h.transcribeRecordingPart(sttpipeline.WithOrdinaryRecording(ctx), message, work.ModelID, work.ID)
	if err != nil {
		return nil, recordingTranscriptionFailure(err)
	}
	result, err := proto.Marshal(response)
	if err != nil {
		return nil, "invalid_transcript"
	}
	return result, ""
}

func recordingTranscriptionFailure(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || connect.CodeOf(err) == connect.CodeDeadlineExceeded {
		return "transcription_timeout"
	}
	if errors.Is(err, sttchain.ErrUnaryModelUnavailable) || errors.Is(err, sttchain.ErrLocalModelDisabled) {
		return "local_backend_unavailable"
	}
	var backend *sttpipeline.STTBackendError
	if errors.As(err, &backend) {
		switch backend.EffectiveState() {
		case sttpipeline.STTBackendStateStarting:
			return "local_backend_starting"
		case sttpipeline.STTBackendStateDegraded:
			return "local_backend_degraded"
		case sttpipeline.STTBackendStateUnavailable:
			return "local_backend_unavailable"
		}
	}
	return "local_transcription_failed"
}

func (h *connectHandler) transcribeRecordingPart(ctx context.Context, message *sttv1.TranscribeRequest, modelID, id string) (*sttv1.TranscribeResponse, error) {
	req := connect.NewRequest(message)
	req.Header().Set("X-Audio-Model-ID", modelID)
	req.Header().Set("X-Audio-Operation-ID", id)
	response, err := h.Transcribe(ctx, req)
	if err != nil {
		return nil, err
	}
	return response.Msg, nil
}
