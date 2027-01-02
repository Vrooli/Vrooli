package stt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestRecordingCommandsUseAuthenticatedGeneratedRPCs(t *testing.T) {
	const (
		key = "123e4567-e89b-42d3-a456-426614174000"
		id  = "job-1"
	)
	t.Setenv("SCENARIO_TEST_API_TOKEN", "fixture-human-session")
	intercept := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if req.Header().Get("Authorization") != "Bearer fixture-human-session" {
				return nil, connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("missing configured user token"))
			}
			job := &sttv1.RecordingJob{JobId: id, LocalModelId: "local-model", Attempt: 1}
			switch msg := req.Any().(type) {
			case *sttv1.SubmitRecordingJobRequest:
				if msg.GetRequestKey() != key || msg.GetLocalModelId() != "local-model" ||
					string(msg.GetTranscription().GetAudio()) != "audio-fixture" || msg.GetTranscription().GetLanguage() != "en" ||
					msg.GetTranscription().GetFormat() != commonv1.AudioFormat_AUDIO_FORMAT_FLAC || !msg.GetTranscription().GetDiarizeSpeakers() || !msg.GetTranscription().GetDenoiseEnabled() {
					return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unexpected submission"))
				}
				job.Status = sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_QUEUED
			case *sttv1.GetRecordingJobRequest:
				if msg.GetJobId() != id {
					return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("wrong job ID"))
				}
				job.Status = sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED
				job.Result = &sttv1.TranscribeResponse{Text: "recording transcript"}
			case *sttv1.ListRecordingJobsRequest:
				job.Status = sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_RUNNING
				return connect.NewResponse(&sttv1.ListRecordingJobsResponse{Jobs: []*sttv1.RecordingJob{job}}), nil
			case *sttv1.CancelRecordingJobRequest:
				if msg.GetJobId() != id {
					return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("wrong job ID"))
				}
				job.Status = sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_CANCELED
			case *sttv1.RetryRecordingJobRequest:
				if msg.GetJobId() != id {
					return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("wrong job ID"))
				}
				job.Status, job.Attempt = sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_QUEUED, 2
			default:
				return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("unexpected recording request type %T", msg))
			}
			return connect.NewResponse(job), nil
		}
	})
	mux := http.NewServeMux()
	mux.Handle(sttconnect.NewRecordingJobsServiceHandler(sttconnect.UnimplementedRecordingJobsServiceHandler{}, connect.WithInterceptors(intercept)))
	server := cliapptest.NewAPIServer(t, mux)
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "scenario-test", Version: "0.0.0-test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	require.NoError(t, err)
	require.Equal(t, server.URL, core.APIRootBase())
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	find := func(name string) cliapp.Command {
		return cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, name)
	}
	file := filepath.Join(t.TempDir(), "audio.flac")
	require.NoError(t, os.WriteFile(file, []byte("audio-fixture"), 0o600))
	for _, tc := range []struct {
		command string
		args    []string
		want    string
	}{
		{"recording-submit", []string{"--file", file, "--request-key", key, "--format", "flac", "--language", "en", "--model", "local-model", "--diarize-speakers", "--denoise-enabled"}, "job-1  queued"},
		{"recording-get", []string{id}, "recording transcript"},
		{"recording-list", nil, "job-1  running"},
		{"recording-cancel", []string{id}, "job-1  canceled"},
		{"recording-retry", []string{id}, "attempt 2"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			out, err := cliapptest.RunCommand(t, find(tc.command), core, tc.args...)
			require.NoError(t, err)
			require.Contains(t, out, tc.want)
		})
	}
	get := find("recording-get")
	ctx, jsonOutput := cliapptest.NewCapturedRunContext(core, get.Args, cliapptest.TestRunContextOptions{
		JSON: true, Positionals: map[string]string{"job-id": id},
	})
	require.NoError(t, get.RunCtx(ctx))
	var job sttv1.RecordingJob
	require.NoError(t, protojson.Unmarshal(jsonOutput.Bytes(), &job))
	require.Equal(t, "recording transcript", job.GetResult().GetText())

	_, err = cliapptest.RunCommand(t, find("recording-submit"), core, "--file", file)
	require.ErrorContains(t, err, "request-key")
	require.NoError(t, os.Truncate(file, maxStagedBytes+1))
	_, err = cliapptest.RunCommand(t, find("recording-submit"), core, "--file", file, "--request-key", key)
	require.ErrorContains(t, err, "256 MiB")
}

func TestRecordingTranscriptTextRendersOnlyCompleteDiarizedWordAlignment(t *testing.T) {
	response := &sttv1.TranscribeResponse{
		Text:          "Hello there.",
		PolicyDetails: map[string]string{"speaker_diarization": "available"},
		WordTimestamps: []*sttv1.WordTimestamp{
			{Word: "Hello", SpeakerId: "speaker_1"},
			{Word: " there.", SpeakerId: "speaker_2"},
		},
	}
	require.Equal(t, "Speaker 1: Hello\nSpeaker 2: there.", recordingTranscriptText(response))
	response.WordTimestamps = response.WordTimestamps[:1]
	require.Equal(t, "Hello there.", recordingTranscriptText(response))
	response.PolicyDetails["speaker_diarization"] = "unavailable"
	require.Equal(t, "Hello there.", recordingTranscriptText(response))
}

func TestRecordingSubmitResumesChunkAndConsumedReceipt(t *testing.T) {
	const (
		key      = "123e4567-e89b-42d3-a456-426614174000"
		uploadID = "123e4567-e89b-42d3-a456-426614174001"
		jobID    = "123e4567-e89b-42d3-a456-426614174002"
	)
	t.Setenv("SCENARIO_TEST_API_TOKEN", "fixture-human-session")
	audio := make([]byte, 11<<20+3)
	for i := range audio {
		audio[i] = byte(i*17 + i/recordingChunkBytes*3)
	}
	digest := sha256.Sum256(audio)
	total := int64(len(audio))
	var lock sync.Mutex
	var beginCount, sealCount, submitCount int
	var sequences []int32
	var persisted int64
	var sealed, consumed bool
	sendProgress := func() *connect.Response[sttv1.RecordingUpload] {
		return connect.NewResponse(&sttv1.RecordingUpload{
			UploadId: uploadID, TotalBytes: total, ReceivedBytes: persisted, NextSequence: int32(len(sequences)),
			Sha256: digest[:], Sealed: sealed, Consumed: consumed,
		})
	}
	intercept := connect.UnaryInterceptorFunc(func(_ connect.UnaryFunc) connect.UnaryFunc {
		return func(_ context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			lock.Lock()
			defer lock.Unlock()
			if req.Header().Get("Authorization") != "Bearer fixture-human-session" {
				return nil, connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("missing configured user token"))
			}
			switch msg := req.Any().(type) {
			case *sttv1.BeginRecordingUploadRequest:
				if msg.GetRequestKey() != key || msg.GetTotalBytes() != total || !bytes.Equal(msg.GetSha256(), digest[:]) {
					return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unexpected upload declaration"))
				}
				beginCount++
				return sendProgress(), nil
			case *sttv1.AppendRecordingUploadChunkRequest:
				chunk := audio[persisted:min(total, persisted+recordingChunkBytes)]
				chunkDigest := sha256.Sum256(chunk)
				if msg.GetUploadId() != uploadID || sealed || msg.GetSequence() != int32(len(sequences)) ||
					!bytes.Equal(msg.GetData(), chunk) || !bytes.Equal(msg.GetSha256(), chunkDigest[:]) {
					return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unexpected chunk %d at %d", msg.GetSequence(), persisted))
				}
				sequences = append(sequences, msg.GetSequence())
				persisted += int64(len(chunk))
				if msg.GetSequence() == 1 {
					return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("connection lost after chunk commit"))
				}
				return sendProgress(), nil
			case *sttv1.SealRecordingUploadRequest:
				if msg.GetUploadId() != uploadID || persisted != total {
					return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unexpected seal"))
				}
				sealCount++
				sealed = true
				return sendProgress(), nil
			case *sttv1.SubmitRecordingJobRequest:
				in := msg.GetTranscription()
				if msg.GetRequestKey() != key || msg.GetSealedUploadId() != uploadID || !sealed || len(in.GetAudio()) != 0 ||
					msg.GetLocalModelId() != "whisper-small" || in.GetLanguage() != "en" || in.GetFormat() != commonv1.AudioFormat_AUDIO_FORMAT_WAV {
					return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unexpected staged job submission"))
				}
				submitCount++
				if !consumed {
					consumed = true
					return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("connection lost after job completion"))
				}
				return connect.NewResponse(&sttv1.RecordingJob{JobId: jobID, Status: sttv1.RecordingJobStatus_RECORDING_JOB_STATUS_COMPLETED}), nil
			default:
				return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("unexpected request %T", msg))
			}
		}
	})
	mux := http.NewServeMux()
	mux.Handle(sttconnect.NewRecordingJobsServiceHandler(sttconnect.UnimplementedRecordingJobsServiceHandler{}, connect.WithInterceptors(intercept)))
	mux.Handle(sttconnect.NewRecordingUploadsServiceHandler(sttconnect.UnimplementedRecordingUploadsServiceHandler{}, connect.WithInterceptors(intercept)))
	server := cliapptest.NewAPIServer(t, mux)
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "scenario-test", Version: "0.0.0-test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	require.NoError(t, err)
	require.Equal(t, server.URL, core.APIRootBase())
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "recording-submit")
	file := filepath.Join(t.TempDir(), "large.wav")
	require.NoError(t, os.WriteFile(file, audio, 0o600))
	args := []string{"--file", file, "--request-key", key, "--language", "en", "--model", "whisper-small"}

	_, err = cliapptest.RunCommand(t, command, core, args...)
	require.ErrorContains(t, err, fmt.Sprintf("append recording chunk with %d/%d bytes acknowledged", recordingChunkBytes, total))
	require.ErrorContains(t, err, "--request-key "+key)
	_, err = cliapptest.RunCommand(t, command, core, args...)
	require.ErrorContains(t, err, "submit sealed recording")
	require.ErrorContains(t, err, "--request-key "+key)
	out, err := cliapptest.RunCommand(t, command, core, args...)
	require.NoError(t, err)
	require.Contains(t, out, jobID+"  completed")
	lock.Lock()
	defer lock.Unlock()
	require.Equal(t, []int32{0, 1, 2}, sequences)
	require.Equal(t, 3, beginCount)
	require.Equal(t, 1, sealCount)
	require.Equal(t, 2, submitCount)
}
