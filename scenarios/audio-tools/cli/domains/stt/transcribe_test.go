package stt

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

func transcribeSchema() cliapp.ArgSchema {
	return cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "file"}, {Name: "language"}, {Name: "format"}, {Name: "model"}, {Name: "skip-speaker-verification", Bool: true}, {Name: "diarize-speakers", Bool: true}, {Name: "denoise-enabled", Bool: true}, {Name: "initial-prompt"}}}
}

func streamSchema() cliapp.ArgSchema {
	return cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "file"}, {Name: "language"}, {Name: "engine"}, {Name: "initial-prompt"}, {Name: "realtime", Bool: true}, {Name: "segment-separation", Bool: true}, {Name: "format"}, {Name: "chunk-bytes"}}}
}

func TestTranscribeHappyPath(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "in.wav")
	require.NoError(t, os.WriteFile(file, []byte("PCMDATA"), 0o600))

	fake := &fakeSvc{
		transcribe: func(req *sttv1.TranscribeRequest) (*sttv1.TranscribeResponse, error) {
			require.Equal(t, []byte("PCMDATA"), req.GetAudio())
			require.Equal(t, commonv1.AudioFormat_AUDIO_FORMAT_WAV, req.GetFormat())
			require.True(t, req.GetSkipSpeakerVerification())
			require.True(t, req.GetDiarizeSpeakers())
			require.True(t, req.GetDenoiseEnabled())
			return &sttv1.TranscribeResponse{
				Text: "hello", ProviderTier: commonv1.ProviderTier_PROVIDER_TIER_LOCAL, ProviderId: "whisper", LatencyMs: 99,
			}, nil
		},
	}
	app := mountSTT(t, fake)
	h := newHandlers(app)
	schema := transcribeSchema()
	ctx, buf := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"file": file, "skip-speaker-verification": "true", "diarize-speakers": "true", "denoise-enabled": "true"},
	})
	require.NoError(t, h.transcribe(ctx))
	out := buf.String()
	require.Contains(t, out, "Transcribed via local/whisper")
	require.Contains(t, out, "hello")
	require.Empty(t, fake.transcribeModelID)
}

func TestTranscribeModelFlagSelectsModelHeader(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "in.wav")
	require.NoError(t, os.WriteFile(file, []byte("PCMDATA"), 0o600))
	fake := &fakeSvc{transcribe: func(_ *sttv1.TranscribeRequest) (*sttv1.TranscribeResponse, error) {
		return &sttv1.TranscribeResponse{Text: "hello"}, nil
	}}
	app := mountSTT(t, fake)
	h := newHandlers(app)
	schema := transcribeSchema()
	ctx, _ := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{Flags: map[string]string{"file": file, "model": "  rumble-2-flash  "}})
	require.NoError(t, h.transcribe(ctx))
	require.Equal(t, "rumble-2-flash", fake.transcribeModelID)
}

func TestTranscribeReportsSpeakerExtractionDisposition(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clip.wav")
	require.NoError(t, os.WriteFile(file, []byte("pcm"), 0o600))
	for _, tt := range []struct {
		disposition string
		message     string
	}{
		{"original", "The transcript used the original speaker mix."},
		{"separated", "The transcript used separated speech from the target speaker."},
		{"rejected", "Speaker policy withheld the transcript."},
	} {
		t.Run(tt.disposition, func(t *testing.T) {
			fake := &fakeSvc{transcribe: func(*sttv1.TranscribeRequest) (*sttv1.TranscribeResponse, error) {
				return &sttv1.TranscribeResponse{
					Text:          "hello",
					PolicyDetails: map[string]string{"speaker_extraction_disposition": tt.disposition},
				}, nil
			}}
			app := mountSTT(t, fake)
			h := newHandlers(app)
			schema := transcribeSchema()
			ctx, buf := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{
				Flags: map[string]string{"file": file},
			})
			require.NoError(t, h.transcribe(ctx))
			require.Contains(t, buf.String(), tt.message)
			if tt.disposition == "rejected" {
				require.NotContains(t, buf.String(), "Transcribed via")
				require.NotContains(t, buf.String(), "hello")
			}
		})
	}
}

func TestTranscribeStreamUsesH2CGRPCTransport(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "in.pcm")
	require.NoError(t, os.WriteFile(file, []byte("PCMDATA!"), 0o600))

	app := mountSTTH2C(t, &fakeSvc{
		transcribeStream: func(_ context.Context, stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent]) error {
			var sawStart, sawChunk, sawEnd bool
			for {
				msg, err := stream.Receive()
				if errors.Is(err, io.EOF) {
					break
				}
				require.NoError(t, err)
				switch p := msg.GetPayload().(type) {
				case *sttv1.TranscribeStreamRequest_Start:
					sawStart = true
					require.Equal(t, int32(2), p.Start.ProtocolVersion)
					require.NotEmpty(t, p.Start.SessionId)
					require.NotEmpty(t, p.Start.ResumeToken)
					require.Equal(t, "kyutai", p.Start.GetConfig().GetEngineId())
				case *sttv1.TranscribeStreamRequest_AudioChunk:
					sawChunk = true
					require.Equal(t, []byte("PCMDATA!"), p.AudioChunk.Audio)
					require.Equal(t, uint64(0), p.AudioChunk.Sequence)
					require.Len(t, p.AudioChunk.Sha256, 32)
				case *sttv1.TranscribeStreamRequest_End:
					sawEnd = true
					require.True(t, sawStart)
					require.True(t, sawChunk)
					err := stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Segment{
						Segment: &sttv1.StreamSegment{
							Text:         "hello stream",
							ProviderTier: commonv1.ProviderTier_PROVIDER_TIER_LOCAL,
							ModelId:      "fake-model",
							LatencyMs:    7,
						},
					}})
					require.NoError(t, err)
					err = stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{
						Done: &sttv1.StreamDone{
							FinalText:    "hello stream",
							ProviderTier: commonv1.ProviderTier_PROVIDER_TIER_LOCAL,
							ModelId:      "fake-model",
							LatencyMs:    7,
						},
					}})
					require.NoError(t, err)
				}
			}
			require.True(t, sawEnd)
			return nil
		},
	})
	h := newHandlers(app)
	schema := streamSchema()
	ctx, buf := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"file": file, "engine": "kyutai", "chunk-bytes": "999"}, JSON: true,
	})
	require.NoError(t, h.transcribeStream(ctx))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 2)
	var segment, done sttv1.TranscribeStreamEvent
	require.NoError(t, protojson.Unmarshal([]byte(lines[0]), &segment))
	require.NoError(t, protojson.Unmarshal([]byte(lines[1]), &done))
	require.Equal(t, "hello stream", segment.GetSegment().GetText())
	require.Equal(t, "fake-model", segment.GetSegment().GetModelId())
	require.Equal(t, "hello stream", done.GetDone().GetFinalText())

	humanCtx, humanBuf := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"file": file, "engine": "kyutai", "chunk-bytes": "999"},
	})
	require.NoError(t, h.transcribeStream(humanCtx))
	require.Contains(t, humanBuf.String(), "segment [local/fake-model 7ms]: hello stream")
	require.Contains(t, humanBuf.String(), "done [local/fake-model 7ms]: hello stream")
}

func TestSendTranscribeAudioReportsCanceledSend(t *testing.T) {
	app := mountSTTH2C(t, &fakeSvc{})
	h := newHandlers(app)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stream := h.stream.TranscribeStream(ctx)

	const payloadMarker = "private-audio-payload"
	err := sendTranscribeAudio(stream, []byte(payloadMarker), 2, false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "transcribe-stream send audio chunk 0")
	require.NotContains(t, err.Error(), payloadMarker)
}

// Happy path: stream-config get prints the resolved levers using the
// documented defaults when fields are zero.

func TestTranscribeServerError(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "in.wav")
	require.NoError(t, os.WriteFile(file, []byte("X"), 0o600))

	app := mountSTT(t, &fakeSvc{
		transcribe: func(_ *sttv1.TranscribeRequest) (*sttv1.TranscribeResponse, error) {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("whisper down"))
		},
	})
	h := newHandlers(app)
	schema := transcribeSchema()
	ctx, _ := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"file": file},
	})
	err := h.transcribe(ctx)
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "transcribe"), "want operation tag, got %q", err.Error())
}

func TestTranscribeStreamReturnsErrorForFailedTerminal(t *testing.T) {
	app := mountSTT(t, &fakeSvc{})
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{}}
	ctx, _ := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{JSON: true})
	err := renderTranscribeStreamEvent(ctx, &sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{
		Done: &sttv1.StreamDone{TerminalReason: "input_failed"},
	}})
	require.EqualError(t, err, "transcribe-stream terminated: input_failed")
}

func TestTranscribeStreamAcceptsCompletedTerminal(t *testing.T) {
	app := mountSTT(t, &fakeSvc{})
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{}}
	ctx, _ := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{JSON: true})
	err := renderTranscribeStreamEvent(ctx, &sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{
		Done: &sttv1.StreamDone{TerminalReason: "completed"},
	}})
	require.NoError(t, err)
}

// Error path: transcribe with a missing file path fails before any RPC,
// so the fake panics if called (proving the path-read happens client-side).

func TestTranscribeMissingFile(t *testing.T) {
	app := mountSTT(t, &fakeSvc{
		transcribe: func(_ *sttv1.TranscribeRequest) (*sttv1.TranscribeResponse, error) {
			t.Fatal("transcribe must not reach the server when file read fails")
			return nil, nil
		},
	})
	h := newHandlers(app)
	schema := transcribeSchema()
	ctx, _ := cliapptest.NewCapturedRunContext(app, schema, cliapptest.TestRunContextOptions{
		Flags: map[string]string{"file": "/no/such/path.wav"},
	})
	err := h.transcribe(ctx)
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "read"), "want read error tag, got %q", err.Error())
}

func TestCLIWithholdsUncertainSpeakerUpload(t *testing.T) {
	file := filepath.Join(t.TempDir(), "test.wav")
	require.NoError(t, os.WriteFile(file, []byte("fixture"), 0600))
	for _, policy := range []string{"degraded", "unknown", "rejected", "applied"} {
		t.Run(policy, func(t *testing.T) {
			app := mountSTT(t, &fakeSvc{transcribe: func(*sttv1.TranscribeRequest) (*sttv1.TranscribeResponse, error) {
				return &sttv1.TranscribeResponse{
					Text: "untrusted words", WordTimestamps: []*sttv1.WordTimestamp{{Word: "untrusted"}},
					PolicyDetails: map[string]string{"speaker_policy": policy},
				}, nil
			}})
			for _, machine := range []bool{true, false} {
				ctx, buf := cliapptest.NewCapturedRunContext(app, transcribeSchema(),
					cliapptest.TestRunContextOptions{Flags: map[string]string{"file": file}, JSON: machine})
				require.NoError(t, newHandlers(app).transcribe(ctx))
				if policy == "applied" {
					require.Contains(t, buf.String(), "untrusted words")
					continue
				}
				require.NotContains(t, buf.String(), "untrusted")
				if machine {
					var result sttv1.TranscribeResponse
					require.NoError(t, protojson.Unmarshal(buf.Bytes(), &result))
					require.True(t, result.GetFiltered())
					require.Equal(t, policy, result.GetPolicyDetails()["speaker_policy"])
				} else {
					require.Contains(t, buf.String(), "withheld")
				}
			}
		})
	}
}

func TestCLIWithholdsUncertainSpeakerStream(t *testing.T) {
	file := filepath.Join(t.TempDir(), "test.pcm")
	require.NoError(t, os.WriteFile(file, []byte{1, 2, 3, 4}, 0600))
	for _, policy := range []string{"degraded", "unknown", "", "applied"} {
		t.Run("next-"+policy, func(t *testing.T) {
			app := mountSTTH2C(t, &fakeSvc{transcribeStream: func(_ context.Context, stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent]) error {
				for {
					req, err := stream.Receive()
					if err != nil {
						return err
					}
					if req.GetEnd() != nil {
						break
					}
				}
				for _, s := range []*sttv1.StreamSegment{{Text: "first", SpeakerPolicy: "applied"}, {Text: "candidate", SpeakerPolicy: policy}} {
					if err := stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Segment{Segment: s}}); err != nil {
						return err
					}
				}
				return stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{Done: &sttv1.StreamDone{
					FinalText: "first candidate", ReviewText: "candidate", TerminalReason: "completed", ProcessedEndSample: 2,
				}}})
			}})
			for _, machine := range []bool{true, false} {
				ctx, buf := cliapptest.NewCapturedRunContext(app, streamSchema(),
					cliapptest.TestRunContextOptions{Flags: map[string]string{"file": file}, JSON: machine})
				require.NoError(t, newHandlers(app).transcribeStream(ctx))
				require.Contains(t, buf.String(), "first")
				if policy == "applied" {
					require.Contains(t, buf.String(), "first candidate")
					continue
				}
				require.NotContains(t, buf.String(), "candidate")
				if machine {
					lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
					require.Len(t, lines, 3)
					var segment, done sttv1.TranscribeStreamEvent
					require.NoError(t, protojson.Unmarshal([]byte(lines[1]), &segment))
					require.Equal(t, policy, segment.GetSegment().GetSpeakerPolicy())
					require.NoError(t, protojson.Unmarshal([]byte(lines[2]), &done))
					require.Equal(t, int64(2), done.GetDone().GetProcessedEndSample())
				} else {
					require.Contains(t, buf.String(), "withheld")
				}
			}
		})
	}
}
