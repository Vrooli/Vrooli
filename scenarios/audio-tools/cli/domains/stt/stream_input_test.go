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
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	audiov1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio"
	audioconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/audio/audio_v1connect"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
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
					start.GetInputSampleRateHz() != 16000 || start.GetConfig().GetEngineId() != "whisper-local" {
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
