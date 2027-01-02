package stt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	audiov1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio"
	audioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio/audio_v1connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/proto"
)

func TestOrdinaryStreamCommandSendsExactCanonicalSamples(t *testing.T) {
	pcm := bytes.Repeat([]byte{1, 2, 3, 4}, 23720)
	canonical := wavFixture(pcm, 16000)
	require.Equal(t, 78, len(canonical)-len(pcm))
	otherRate := wavFixture([]byte{1, 2, 3, 4}, 48000)
	for _, tc := range []struct {
		name, format string
		input        []byte
		transcode    bool
	}{
		{"sound.wav", "", canonical, false},
		{"sound.pcm", "", pcm, false},
		{"sound.bin", "pcm_s16le", pcm, false},
		{"sound-48khz.wav", "", otherRate, true},
		{"sound.m4a", "", []byte("\x00\x00\x00\x18ftypM4A fixture"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSvc{transcribeStream: func(_ context.Context, stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent]) error {
				msg, err := stream.Receive()
				if err != nil {
					return err
				}
				start := msg.GetStart()
				if start.GetInputFormat() != commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE ||
					start.GetInputSampleRateHz() != 16000 || start.GetConfig().GetEngineId() != "whisper-local" || start.GetSegmentSeparation() {
					return fmt.Errorf("unexpected stream start: %s", start)
				}
				for offset := 0; offset < len(pcm); offset += 3200 {
					end := min(offset+3200, len(pcm))
					msg, err := stream.Receive()
					if err != nil {
						return err
					}
					chunk := msg.GetAudioChunk()
					digest := sha256.Sum256(pcm[offset:end])
					if !bytes.Equal(chunk.GetAudio(), pcm[offset:end]) || !bytes.Equal(chunk.GetSha256(), digest[:]) ||
						chunk.GetSequence() != uint64(offset/3200) ||
						chunk.GetStartSample() != int64(offset/2) || chunk.GetEndSample() != int64(end/2) {
						return fmt.Errorf("incorrect PCM coverage at byte %d", offset)
					}
				}
				msg, err = stream.Receive()
				if err != nil {
					return err
				}
				if msg.GetEnd() == nil {
					return fmt.Errorf("expected stream end after final PCM chunk")
				}
				return stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{
					Done: &sttv1.StreamDone{ProcessedEndSample: 47440, TerminalReason: "completed"},
				}})
			}}
			app := mountSTTH2C(t, fake, func(mux *http.ServeMux) {
				mux.Handle(audioconnect.NewAudioProcessingServiceHandler(streamAudioFixture{
					transcode: func(_ context.Context, req *connect.Request[audiov1.TranscodeRequest]) (*connect.Response[audiov1.TranscodeResponse], error) {
						data := req.Msg
						if !tc.transcode || !bytes.Equal(data.GetAudio(), tc.input) ||
							data.GetInputFormat() != commonv1.AudioFormat_AUDIO_FORMAT_UNSPECIFIED ||
							data.GetOutputFormat() != commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE ||
							data.GetSampleRate() != 16000 || data.GetChannels() != 1 {
							return nil, fmt.Errorf("unexpected audio normalization request")
						}
						return connect.NewResponse(&audiov1.TranscodeResponse{Audio: pcm}), nil
					},
				}))
			})
			group, err := Register(app, cliapptest.ReadManifest(t))
			require.NoError(t, err)
			command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "transcribe-stream")
			file := filepath.Join(t.TempDir(), tc.name)
			require.NoError(t, os.WriteFile(file, tc.input, 0o600))
			args := []string{"--file", file, "--chunk-bytes", "3201", "--engine", "whisper-local", "--json"}
			if tc.format != "" {
				args = append(args, "--format", tc.format)
			}
			result, err := cliapptest.RunCommand(t, command, app, args...)
			require.NoError(t, err)
			require.Contains(t, result, "47440")
		})
	}
}

func TestStreamSampleAlignmentPreflight(t *testing.T) {
	defaultChunk, err := streamChunkBytes("")
	require.NoError(t, err)
	require.Equal(t, 32_000, defaultChunk)
	_, err = streamChunkBytes("1")
	require.ErrorContains(t, err, "one 2-byte sample")
	chunk, err := streamChunkBytes("5")
	require.NoError(t, err)
	require.Equal(t, 4, chunk)
	file := filepath.Join(t.TempDir(), "partial.pcm")
	require.NoError(t, os.WriteFile(file, []byte{1, 2, 3}, 0o600))
	_, err = (&handlers{}).readStreamPCM(context.Background(), file, "")
	require.ErrorContains(t, err, "complete 16-bit PCM samples")
}

type streamAudioFixture struct {
	audioconnect.UnimplementedAudioProcessingServiceHandler
	transcode func(context.Context, *connect.Request[audiov1.TranscodeRequest]) (*connect.Response[audiov1.TranscodeResponse], error)
}

func (f streamAudioFixture) Transcode(ctx context.Context, req *connect.Request[audiov1.TranscodeRequest]) (*connect.Response[audiov1.TranscodeResponse], error) {
	return f.transcode(ctx, req)
}

func wavFixture(pcm []byte, rate uint32) []byte {
	out := make([]byte, 78+len(pcm))
	copy(out, "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1)
	binary.LittleEndian.PutUint16(out[22:], 1)
	binary.LittleEndian.PutUint32(out[24:], rate)
	binary.LittleEndian.PutUint32(out[28:], rate*2)
	binary.LittleEndian.PutUint16(out[32:], 2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "JUNK")
	binary.LittleEndian.PutUint32(out[40:], 25)
	copy(out[70:], "data")
	binary.LittleEndian.PutUint32(out[74:], uint32(len(pcm)))
	copy(out[78:], pcm)
	return out
}

func TestStreamCommandRetriesOnlyUnopenedAdmission(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		mark, event, separate bool
		cold, want            int32
	}{
		{"cold then ready", true, false, false, 1, 2},
		{"ordinary timeout", false, false, false, 1, 1},
		{"already streaming", true, true, false, 1, 1},
		{"still cold", true, false, false, 7, 6},
		{"four deadlines then ready", true, false, false, 4, 5},
		{"separate after warmup", true, false, true, 4, 5},
		{"separation already accepted", true, true, true, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			var first atomic.Pointer[sttv1.StreamStart]
			pcm := []byte{1, 2, 3, 4}
			fake := &fakeSvc{transcribeStream: func(_ context.Context, stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent]) error {
				msg, err := stream.Receive()
				if err != nil {
					return err
				}
				start := msg.GetStart()
				if start.GetSegmentSeparation() != tc.separate {
					return fmt.Errorf("wrong separation request")
				}
				if attempts.Add(1) == 1 {
					first.Store(start)
				} else if start.GetSessionId() == "" || start.GetResumeToken() == "" || !proto.Equal(first.Load(), start) {
					return fmt.Errorf("stream start changed")
				}
				if (tc.separate && tc.event) || attempts.Load() > tc.cold {
					if err := stream.Send(separationStatus("accepted", tc.separate)); err != nil {
						return err
					}
				}
				if attempts.Load() <= tc.cold {
					if tc.event && !tc.separate {
						if err := stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Partial{Partial: &sttv1.StreamPartial{Text: "partial"}}}); err != nil {
							return err
						}
					}
					timeout := connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
					if tc.mark {
						timeout.Meta().Set("Audio-Stream-Admission", "timed-out")
					}
					return timeout
				}
				msg, err = stream.Receive()
				if err != nil {
					return err
				}
				if c := msg.GetAudioChunk(); c.GetSequence() != 0 || !bytes.Equal(c.GetAudio(), pcm) {
					return fmt.Errorf("lost original audio")
				}
				if msg, err = stream.Receive(); err != nil || msg.GetEnd() == nil {
					return fmt.Errorf("missing end")
				}
				if tc.separate {
					for _, segment := range []*sttv1.StreamSegment{{Text: "unverified"}, {Text: "verified", SpeakerPolicy: "applied"}} {
						if err := stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Segment{Segment: segment}}); err != nil {
							return err
						}
					}
				}
				return stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{Done: &sttv1.StreamDone{ProcessedEndSample: 2, TerminalReason: "completed", FinalText: "unverified"}}})
			}}
			app := mountSTTH2C(t, fake)
			group, err := Register(app, cliapptest.ReadManifest(t))
			require.NoError(t, err)
			command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "transcribe-stream")
			file := filepath.Join(t.TempDir(), "turn.pcm")
			require.NoError(t, os.WriteFile(file, pcm, 0600))
			args := []string{"--file", file, "--engine", "whisper-local", "--json"}
			if tc.separate {
				args = append(args, "--segment-separation")
			}
			out, err := cliapptest.RunCommand(t, command, app, args...)
			require.Equal(t, tc.want, attempts.Load())
			if tc.want > tc.cold {
				require.NoError(t, err)
				require.Equal(t, 1, strings.Count(out, "\"done\""))
				if tc.separate {
					require.Contains(t, out, "\"segment_separation\":true")
					require.Contains(t, out, "\"verified\"")
					require.NotContains(t, out, "unverified")
				}
			} else {
				require.Error(t, err)
			}
		})
	}
}

func separationStatus(state string, enabled bool) *sttv1.TranscribeStreamEvent {
	return &sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_SessionStatus{
		SessionStatus: &sttv1.StreamSessionStatus{State: state, SegmentSeparation: enabled},
	}}
}

func TestSegmentSeparationRequiresExplicitLocalWhisper(t *testing.T) {
	for _, engine := range []string{"", "other"} {
		_, err := transcribeStreamStart("", engine, "", true)
		require.ErrorContains(t, err, "--engine whisper-local")
	}
}

func TestUnconfirmedSeparationAllowsNoAudio(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply *sttv1.TranscribeStreamEvent
	}{
		{"legacy.pcm", separationStatus("accepted", false)},
		{"legacy.m4a", separationStatus("accepted", false)},
		{"unaccepted.pcm", separationStatus("rejected", true)},
		{"closed.pcm", nil},
		{"premature.pcm", &sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{Done: &sttv1.StreamDone{FinalText: "unverified"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var uploaded atomic.Bool
			done := make(chan struct{})
			fake := &fakeSvc{transcribeStream: func(_ context.Context, stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent]) error {
				defer close(done)
				req, err := stream.Receive()
				if err != nil || !req.GetStart().GetSegmentSeparation() {
					return fmt.Errorf("missing separation request")
				}
				if tc.reply == nil {
					return nil
				}
				if err := stream.Send(tc.reply); err != nil {
					return err
				}
				if _, err := stream.Receive(); err == nil {
					uploaded.Store(true)
				}
				return nil
			}}
			app := mountSTTH2C(t, fake, func(mux *http.ServeMux) {
				mux.Handle(audioconnect.NewAudioProcessingServiceHandler(streamAudioFixture{
					transcode: func(context.Context, *connect.Request[audiov1.TranscodeRequest]) (*connect.Response[audiov1.TranscodeResponse], error) {
						uploaded.Store(true)
						return nil, fmt.Errorf("unexpected transcode")
					},
				}))
			})
			group, err := Register(app, cliapptest.ReadManifest(t))
			require.NoError(t, err)
			command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "transcribe-stream")
			file := filepath.Join(t.TempDir(), tc.name)
			require.NoError(t, os.WriteFile(file, []byte{1, 2, 3, 4}, 0600))
			out, err := cliapptest.RunCommand(t, command, app, "--file", file, "--engine", "whisper-local", "--segment-separation", "--json")
			require.ErrorContains(t, err, "did not acknowledge")
			require.NotContains(t, out, "unverified")
			select {
			case <-done:
				require.False(t, uploaded.Load())
			case <-time.After(2 * time.Second):
				t.Fatal("unconfirmed stream was left open")
			}
		})
	}
}

func TestSilentSeparationAdmissionExpiresWithoutRetry(t *testing.T) {
	app := mountSTTH2C(t, &fakeSvc{transcribeStream: func(_ context.Context, stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent]) error {
		if _, err := stream.Receive(); err != nil {
			return err
		}
		// Legacy servers may wait for audio before sending any event.
		_, err := stream.Receive()
		return err
	}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := newHandlers(app).stream.TranscribeStream(ctx)
	defer stream.CloseRequest()
	start, err := transcribeStreamStart("", "whisper-local", "", true)
	require.NoError(t, err)
	require.NoError(t, stream.Send(start))
	run, _ := cliapptest.NewCapturedRunContext(app, streamSchema(), cliapptest.TestRunContextOptions{})
	retry, err := confirmStreamAdmission(run, stream, cancel, true, 100*time.Millisecond)
	require.ErrorContains(t, err, "timed out")
	require.False(t, retry)
}
