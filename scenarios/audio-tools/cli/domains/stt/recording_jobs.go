package stt

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

const maxInlineRecordingBytes = 10 << 20

func (h *handlers) recordingSubmitPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoMutation(func(ctx cliapp.OperationContext) (*sttv1.RecordingJob, error) {
		format := audioFormatFromFlag(ctx.Flag("format"))
		if format == commonv1.AudioFormat_AUDIO_FORMAT_UNSPECIFIED {
			return nil, fmt.Errorf("unsupported recording audio format %q", ctx.Flag("format"))
		}
		path := ctx.Flag("file")
		file, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open recording: %w", err)
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return nil, fmt.Errorf("inspect recording: %w", err)
		}
		key := strings.TrimSpace(ctx.Flag("request-key"))
		request := &sttv1.SubmitRecordingJobRequest{
			RequestKey: key, LocalModelId: strings.TrimSpace(ctx.Flag("model")),
			Transcription: &sttv1.TranscribeRequest{
				Format: format, Language: ctx.Flag("language"), DiarizeSpeakers: ctx.BoolFlag("diarize-speakers"),
				DenoiseEnabled: ctx.BoolFlag("denoise-enabled"),
			},
		}
		callCtx := context.Background()
		if info.Mode().IsRegular() && info.Size() > maxInlineRecordingBytes {
			request.SealedUploadId, err = h.stageRecording(callCtx, file, info, key)
			if err != nil {
				return nil, err
			}
			if err := checkRecordingFile(file, info); err != nil {
				return nil, err
			}
		} else {
			audio, err := io.ReadAll(io.LimitReader(file, maxInlineRecordingBytes+1))
			if err != nil {
				return nil, fmt.Errorf("read recording: %w", err)
			}
			if len(audio) == 0 {
				return nil, fmt.Errorf("recording must contain audio")
			}
			if len(audio) > maxInlineRecordingBytes {
				return nil, fmt.Errorf("recordings over 10 MiB require a regular file with a stable size")
			}
			request.Transcription.Audio = audio
		}
		resp, err := h.jobs.SubmitRecordingJob(callCtx, connect.NewRequest(request))
		if err != nil && request.SealedUploadId != "" {
			return nil, recordingStageError("submit sealed recording", key, info.Size(), info.Size(), cliapp.WrapAPIError("recording-submit", err, nil))
		}
		return recordingResponse("recording-submit", resp, err)
	}, recordingMutationReport)
}

func (h *handlers) recordingGetPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoCustom(recordingByID("recording-get", h.jobs.GetRecordingJob,
		func(id string) *sttv1.GetRecordingJobRequest { return &sttv1.GetRecordingJobRequest{JobId: id} }),
		func(ctx cliapp.RunContext, job *sttv1.RecordingJob) error {
			if _, err := fmt.Fprintln(ctx.Stdout(), recordingJobLine(job)); err != nil {
				return err
			}
			if result := job.GetResult(); result != nil {
				_, err := fmt.Fprintln(ctx.Stdout(), recordingTranscriptText(result))
				return err
			}
			return nil
		})
}

func recordingTranscriptText(result *sttv1.TranscribeResponse) string {
	text := result.GetText()
	if result.GetPolicyDetails()["speaker_diarization"] != "available" || len(result.GetWordTimestamps()) == 0 {
		return text
	}
	var aligned strings.Builder
	for _, word := range result.GetWordTimestamps() {
		if word != nil {
			aligned.WriteString(word.GetWord())
		}
	}
	if strings.TrimSpace(aligned.String()) != strings.TrimSpace(text) {
		return text
	}
	var labeled strings.Builder
	previous := ""
	for _, word := range result.GetWordTimestamps() {
		if word == nil {
			continue
		}
		speaker := word.GetSpeakerId()
		speakerChanged := speaker != previous
		if speakerChanged {
			if labeled.Len() > 0 {
				labeled.WriteByte('\n')
			}
			suffix := strings.TrimPrefix(speaker, "speaker_")
			if suffix == speaker || suffix == "" {
				labeled.WriteString("Speaker unclear: ")
			} else {
				labeled.WriteString("Speaker " + suffix + ": ")
			}
			previous = speaker
		}
		wordText := word.GetWord()
		if speakerChanged {
			wordText = strings.TrimLeftFunc(wordText, unicode.IsSpace)
		}
		labeled.WriteString(wordText)
	}
	return labeled.String()
}

func (h *handlers) recordingListPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoList(func(cliapp.OperationContext) (*sttv1.ListRecordingJobsResponse, error) {
		resp, err := h.jobs.ListRecordingJobs(context.Background(), connect.NewRequest(&sttv1.ListRecordingJobsRequest{}))
		if err != nil {
			return nil, cliapp.WrapAPIError("recording-list", err, nil)
		}
		return resp.Msg, nil
	}, func(_ cliapp.OperationContext, resp *sttv1.ListRecordingJobsResponse) cliapp.ListReport {
		jobs := resp.GetJobs()
		lines := make([]string, 0, len(jobs))
		for _, job := range jobs {
			lines = append(lines, recordingJobLine(job))
		}
		return cliapp.ListReport{ListShaped: true, ResultCount: len(jobs), Results: lines,
			Summary: []string{fmt.Sprintf("%d recording jobs", len(jobs))}}
	})
}

func recordingByID[Request any](operation string, call func(context.Context, *connect.Request[Request]) (*connect.Response[sttv1.RecordingJob], error), request func(string) *Request) func(cliapp.OperationContext) (*sttv1.RecordingJob, error) {
	return func(ctx cliapp.OperationContext) (*sttv1.RecordingJob, error) {
		resp, err := call(context.Background(), connect.NewRequest(request(ctx.Positional("job-id"))))
		return recordingResponse(operation, resp, err)
	}
}

func recordingResponse(operation string, resp *connect.Response[sttv1.RecordingJob], err error) (*sttv1.RecordingJob, error) {
	if err != nil {
		return nil, cliapp.WrapAPIError(operation, err, nil)
	}
	return resp.Msg, nil
}

func recordingMutationReport(_ cliapp.OperationContext, job *sttv1.RecordingJob) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{recordingJobLine(job)}}
}

func recordingJobLine(job *sttv1.RecordingJob) string {
	status := strings.ToLower(strings.TrimPrefix(job.GetStatus().String(), "RECORDING_JOB_STATUS_"))
	if failure := job.GetFailureCode(); failure != "" {
		status += " (" + failure + ")"
	}
	return fmt.Sprintf("%s  %s  %s  attempt %d", job.GetJobId(), status, job.GetLocalModelId(), job.GetAttempt())
}
