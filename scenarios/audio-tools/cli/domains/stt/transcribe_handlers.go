package stt

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"audio-tools/cli/domains/internal/providerlabels"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/encoding/protojson"
)

func (h *handlers) transcribePrimitive() cliapp.PrimitiveHandler {
	return cliapp.ProtoCustom(
		func(ctx cliapp.OperationContext) (*sttv1.TranscribeResponse, error) {
			path := ctx.Flag("file")
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("read %s: %w", path, err)
			}
			request := connect.NewRequest(&sttv1.TranscribeRequest{
				Audio: data, Format: audioFormatFromFlag(ctx.Flag("format")), Language: ctx.Flag("language"),
				InitialPrompt:           ctx.Flag("initial-prompt"),
				SkipSpeakerVerification: ctx.BoolFlag("skip-speaker-verification"),
				DiarizeSpeakers:         ctx.BoolFlag("diarize-speakers"),
				DenoiseEnabled:          ctx.BoolFlag("denoise-enabled"),
			})
			if modelID := strings.TrimSpace(ctx.Flag("model")); modelID != "" {
				request.Header().Set("X-Audio-Model-ID", modelID)
			}
			resp, err := h.client.Transcribe(context.Background(), request)
			if err != nil {
				return nil, cliapp.WrapAPIError("transcribe", err, nil)
			}
			if resp == nil || resp.Msg == nil {
				return nil, fmt.Errorf("server returned no transcription")
			}
			if withholdSpeakerTranscript(resp.Msg) {
				resp.Msg.Text = ""
				resp.Msg.WordTimestamps = nil
				resp.Msg.Filtered = true
				if resp.Msg.FilterReason == "" {
					resp.Msg.FilterReason = "speaker policy withheld the transcript"
				}
			}
			return resp.Msg, nil
		},
		func(ctx cliapp.RunContext, resp *sttv1.TranscribeResponse) error {
			disposition := resp.GetPolicyDetails()["speaker_extraction_disposition"]
			if withholdSpeakerTranscript(resp) {
				return cliapp.RenderMutationReport(ctx.Stdout(), cliapp.MutationReport{
					Result: []string{"Speaker policy withheld the transcript."},
				})
			}
			result := []string{
				fmt.Sprintf("Transcribed via %s/%s (%.0fms): %s",
					providerlabels.TierLabel(resp.GetProviderTier()), resp.GetProviderId(), resp.GetLatencyMs(), resp.GetText()),
			}
			switch disposition {
			case "original":
				result = append(result, "The transcript used the original speaker mix.")
			case "separated":
				result = append(result, "The transcript used separated speech from the target speaker.")
			}
			return cliapp.RenderMutationReport(ctx.Stdout(), cliapp.MutationReport{Result: result})
		},
	)
}

// The CLI has no approval step. Fallback can preserve a draft in Pan, but
// direct text output requires positive proof once speaker filtering is known.
func directSpeakerText(policy string, expected bool) bool {
	return policy == "applied" || (policy == "" && !expected)
}

func withholdSpeakerTranscript(resp *sttv1.TranscribeResponse) bool {
	details := resp.GetPolicyDetails()
	_, expected := details["speaker_verification_applied"]
	return details["speaker_extraction_disposition"] == "rejected" ||
		details["speaker_fallback_used"] == "true" ||
		!directSpeakerText(details["speaker_policy"], expected)
}

// Compatibility wrappers keep direct handler-level callers on the same
// primitive path as manifest dispatch.
func (h *handlers) transcribe(ctx cliapp.RunContext) error { return h.transcribePrimitive().Run(ctx) }

// transcribeStream feeds the audio file chunk-by-chunk through the
// bidi-streaming TranscribeStream RPC and prints one line per emitted event.
// With --json, each line is the canonical proto JSON event (JSON Lines).
// Exits non-zero on a chain error.
func (h *handlers) transcribeStream(ctx cliapp.RunContext) error {
	chunkBytes, err := streamChunkBytes(ctx.Flag("chunk-bytes"))
	if err != nil {
		return err
	}
	start, err := transcribeStreamStart(ctx.Flag("language"), ctx.Flag("engine"), ctx.Flag("initial-prompt"), ctx.BoolFlag("segment-separation"))
	if err != nil {
		return err
	}
	// Encoded files need a transcode RPC. When separation is required,
	// even that upload must wait for the server's acknowledgement.
	var data []byte
	if !start.GetStart().GetSegmentSeparation() {
		data, err = h.readStreamPCM(context.Background(), ctx.Flag("file"), ctx.Flag("format"))
		if err != nil {
			return err
		}
	}
	// Match the browser's five reconnects. Each server admission already
	// waited five seconds. Reopen only on explicit proof of non-acceptance.
	const maxReopens = 5
	for attempt := 0; attempt <= maxReopens; attempt++ {
		var retry bool
		retry, err = h.streamAttempt(ctx, start, data, chunkBytes, attempt > 0)
		if !retry {
			break
		}
	}
	return err
}

func (h *handlers) streamAttempt(ctx cliapp.RunContext, start *sttv1.TranscribeStreamRequest, data []byte, chunkBytes int, reopening bool) (bool, error) {
	streamCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	streamClient := h.stream
	if streamClient == nil {
		streamClient = h.client
	}
	stream := streamClient.TranscribeStream(streamCtx)
	if err := stream.Send(start); err != nil {
		return false, cliapp.WrapAPIError("transcribe-stream start", err, nil)
	}

	separate := start.GetStart().GetSegmentSeparation()
	// Legacy servers may require PCM before replying. An explicit admission
	// timeout proves support for the handshake, so wait before resending.
	received := separate || reopening
	if received {
		retry, err := confirmStreamAdmission(ctx, stream, cancel, separate, 10*time.Second)
		if err != nil {
			return retry, closeTranscribeRequest(stream, err)
		}
	}
	if separate {
		var err error
		data, err = h.readStreamPCM(streamCtx, ctx.Flag("file"), ctx.Flag("format"))
		if err != nil {
			return false, closeTranscribeRequest(stream, err)
		}
	}

	// Push chunks then end. Errors break out and let the receive loop
	// drain whatever events the server has already emitted before
	// returning.
	sendErrCh := make(chan error, 1)
	go func() {
		sendErrCh <- sendTranscribeAudio(stream, data, chunkBytes, ctx.BoolFlag("realtime"))
	}()

	var lastErr error
	speaker := streamSpeakerDelivery{expected: separate}
	for {
		ev, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			cancel()
			sendErr := <-sendErrCh
			retry := !received && unopenedAdmissionTimeout(err)
			return retry, errors.Join(cliapp.WrapAPIError("transcribe-stream receive", err, nil), sendErr)
		}
		received = true
		if speaker.filter(ev) && !ctx.JSON() {
			fmt.Fprintln(ctx.Stdout(), "Speaker policy withheld the transcript.")
		}
		if err := writeTranscribeStreamEvent(ctx, ev); err != nil {
			return false, err
		}
		if eventErr := renderTranscribeStreamEvent(ctx, ev); eventErr != nil {
			lastErr = eventErr
		}
	}
	if err := <-sendErrCh; err != nil {
		return false, err
	}
	return false, lastErr
}

func confirmStreamAdmission(ctx cliapp.RunContext, stream *connect.BidiStreamForClient[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent], cancel context.CancelFunc, separate bool, timeout time.Duration) (bool, error) {
	// Leave room for the server's five-second admission timeout and
	// bound the wait on older servers that wait for PCM before replying.
	timer := time.AfterFunc(timeout, cancel)
	ev, err := stream.Receive()
	if !timer.Stop() {
		return false, errors.New("timed out waiting for stream admission")
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return unopenedAdmissionTimeout(err), cliapp.WrapAPIError("transcribe-stream admission", err, nil)
	}
	status := ev.GetSessionStatus()
	if status.GetState() != "accepted" || status.GetSegmentSeparation() != separate {
		return false, errors.New("server did not acknowledge the requested stream policy, no audio sent on this attempt")
	}
	return false, writeTranscribeStreamEvent(ctx, ev)
}

func unopenedAdmissionTimeout(err error) bool {
	var rpc *connect.Error
	return errors.As(err, &rpc) && rpc.Code() == connect.CodeDeadlineExceeded &&
		rpc.Meta().Get("Audio-Stream-Admission") == "timed-out"
}

type streamSpeakerDelivery struct {
	expected bool
	verified bool
	withheld bool
}

// Keep policy markers and sample coverage in JSON. A terminal transcript
// can repeat any earlier span, including a withheld one.
func (s *streamSpeakerDelivery) filter(ev *sttv1.TranscribeStreamEvent) bool {
	switch e := ev.GetEvent().(type) {
	case *sttv1.TranscribeStreamEvent_SpeakerRejection:
		s.expected = true
		s.withheld = true
	case *sttv1.TranscribeStreamEvent_Segment:
		policy := e.Segment.GetSpeakerPolicy()
		s.expected = s.expected || policy != ""
		if !directSpeakerText(policy, s.expected) {
			e.Segment.Text = ""
			notify := !s.withheld
			s.withheld = true
			return notify
		}
		s.verified = s.verified || policy == "applied"
	case *sttv1.TranscribeStreamEvent_Partial:
		if s.expected {
			e.Partial.Text = ""
		}
	case *sttv1.TranscribeStreamEvent_Done:
		if s.withheld || (s.expected && !s.verified) {
			e.Done.FinalText = ""
			e.Done.ReviewText = ""
		}
	}
	return false
}

func streamChunkBytes(raw string) (int, error) {
	if raw == "" {
		// The native route accepts at most one second of 16 kHz mono PCM16.
		return 16_000 * streamSampleBytes, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < streamSampleBytes {
		return 0, fmt.Errorf("--chunk-bytes must allow at least one %d-byte sample: %q", streamSampleBytes, raw)
	}
	return value - value%streamSampleBytes, nil
}

func transcribeStreamStart(language, engineID, initialPrompt string, separate bool) (*sttv1.TranscribeStreamRequest, error) {
	engineID = strings.TrimSpace(engineID)
	if separate && engineID != "whisper-local" {
		return nil, errors.New("--segment-separation requires --engine whisper-local")
	}
	sessionID, err := streamSessionIdentity()
	if err != nil {
		return nil, err
	}
	resumeToken, err := streamSessionIdentity()
	if err != nil {
		return nil, err
	}
	start := &sttv1.StreamStart{
		Language: language, ProtocolVersion: 2, SessionId: sessionID, ResumeToken: resumeToken,
		InitialPrompt: initialPrompt, SegmentSeparation: separate,
		InputFormat: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE, InputSampleRateHz: streamSampleRate,
	}
	if engineID != "" {
		start.Config = &sttv1.StreamConfig{EngineId: engineID}
	}
	request := &sttv1.TranscribeStreamRequest{
		Payload: &sttv1.TranscribeStreamRequest_Start{
			Start: start,
		},
	}
	return request, nil
}

func sendTranscribeAudio(stream *connect.BidiStreamForClient[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent], data []byte, chunkBytes int, realtime bool) error {
	var sequence uint64
	for offset := 0; offset < len(data); offset += chunkBytes {
		end := min(offset+chunkBytes, len(data))
		chunk := data[offset:end]
		digest := sha256.Sum256(chunk)
		request := &sttv1.TranscribeStreamRequest{
			Payload: &sttv1.TranscribeStreamRequest_AudioChunk{AudioChunk: &sttv1.StreamAudioChunk{
				Audio: chunk, Sequence: sequence, StartSample: int64(offset / streamSampleBytes), EndSample: int64(end / streamSampleBytes), Sha256: digest[:],
			}},
		}
		if err := stream.Send(request); err != nil {
			return closeTranscribeRequest(stream, fmt.Errorf("transcribe-stream send audio chunk %d: %w", sequence, err))
		}
		if realtime && end < len(data) {
			// 16 kHz mono PCM16 is 32000 bytes per second of audio.
			time.Sleep(time.Duration(float64(end-offset) / float64(streamSampleRate*streamSampleBytes) * float64(time.Second)))
		}
		sequence++
	}
	if err := stream.Send(&sttv1.TranscribeStreamRequest{
		Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}},
	}); err != nil {
		return closeTranscribeRequest(stream, fmt.Errorf("transcribe-stream send end: %w", err))
	}
	return closeTranscribeRequest(stream, nil)
}

func closeTranscribeRequest(stream *connect.BidiStreamForClient[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent], sendErr error) error {
	if err := stream.CloseRequest(); err != nil {
		sendErr = errors.Join(sendErr, fmt.Errorf("transcribe-stream close request: %w", err))
	}
	return sendErr
}

func writeTranscribeStreamEvent(ctx cliapp.RunContext, event *sttv1.TranscribeStreamEvent) error {
	if !ctx.JSON() {
		return nil
	}
	body, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal transcribe-stream event: %w", err)
	}
	_, err = ctx.Stdout().Write(append(body, '\n'))
	return err
}

func renderTranscribeStreamEvent(ctx cliapp.RunContext, event *sttv1.TranscribeStreamEvent) error {
	switch e := event.GetEvent().(type) {
	case *sttv1.TranscribeStreamEvent_Partial:
		if !ctx.JSON() {
			fmt.Fprintf(ctx.Stdout(), "partial: %s\n", e.Partial.Text)
		}
	case *sttv1.TranscribeStreamEvent_Segment:
		if !ctx.JSON() {
			fmt.Fprintf(ctx.Stdout(), "segment [%s/%s %.0fms]: %s\n",
				providerlabels.TierLabel(e.Segment.ProviderTier), e.Segment.ModelId, e.Segment.LatencyMs, e.Segment.Text)
		}
	case *sttv1.TranscribeStreamEvent_WakeWord:
		if !ctx.JSON() {
			fmt.Fprintf(ctx.Stdout(), "wake-word: score=%.3f sample=%s\n", e.WakeWord.Score, e.WakeWord.SampleId)
		}
	case *sttv1.TranscribeStreamEvent_SpeakerRejection:
		if !ctx.JSON() {
			fmt.Fprintf(ctx.Stdout(), "speaker-rejection: %s (fallback=%v)\n", e.SpeakerRejection.Reason, e.SpeakerRejection.FallbackUsed)
		}
	case *sttv1.TranscribeStreamEvent_Error:
		if !ctx.JSON() {
			fmt.Fprintf(ctx.Stderr(), "error: %s — %s\n", e.Error.Code, e.Error.Message)
		}
		return fmt.Errorf("%s: %s", e.Error.Code, e.Error.Message)
	case *sttv1.TranscribeStreamEvent_Done:
		if !ctx.JSON() {
			fallback := ""
			if e.Done.FellBackToUnary {
				fallback = " (streaming degraded: buffered mode)"
			}
			fmt.Fprintf(ctx.Stdout(), "done [%s/%s %.0fms%s]: %s\n",
				providerlabels.TierLabel(e.Done.ProviderTier), e.Done.ModelId, e.Done.LatencyMs, fallback, e.Done.FinalText)
		}
		if reason := strings.TrimSpace(e.Done.GetTerminalReason()); reason != "" && reason != "none" && reason != "completed" {
			return fmt.Errorf("transcribe-stream terminated: %s", reason)
		}
	}
	return nil
}

func streamSessionIdentity() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate stream identity: %w", err)
	}
	return hex.EncodeToString(value[:]), nil
}

// formats prints the STT ingress capability matrix: the input codecs the
// API accepts, whether the local ffmpeg decode backend is present, and the
// fixed canonical PCM target. Human-friendly output per
// feedback_cli_default_human_output.
