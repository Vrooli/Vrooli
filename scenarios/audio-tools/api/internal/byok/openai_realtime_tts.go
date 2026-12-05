package byok

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"

	"audio-tools/internal/ai/ttschain"
	"audio-tools/internal/audio"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/tts"
)

const (
	openAIRealtimeTTSModel = "gpt-realtime-2.1-mini"
	realtimeSpeechRate     = 24000
	realtimeSpeechChars    = 4096
	realtimeSpeechTokens   = 4096
	realtimeSpeechBytes    = 8 << 20
	realtimeEventBytes     = 256 << 10
	realtimeEventCount     = 16384
	realtimeSpeechTimeout  = time.Minute
)

// OpenAIRealtimeTTS uses a private Realtime session per unary synthesis.
// A complete result is delivered only after OpenAI confirms the response.
type OpenAIRealtimeTTS struct {
	ProviderID string
	Endpoint   string
	Dialer     *websocket.Dialer
	voices     tts.AdapterVoiceMap
}

func NewOpenAIRealtimeTTS() *OpenAIRealtimeTTS {
	return &OpenAIRealtimeTTS{
		ProviderID: "openai-tts",
		Endpoint:   "wss://api.openai.com/v1/realtime?model=" + openAIRealtimeTTSModel,
		Dialer:     websocket.DefaultDialer,
		voices:     tts.OpenAIMapping,
	}
}

func (a *OpenAIRealtimeTTS) ID() string    { return a.ProviderID }
func (a *OpenAIRealtimeTTS) Model() string { return openAIRealtimeTTSModel }
func (a *OpenAIRealtimeTTS) IsAvailable(_ context.Context, key string) bool {
	return key != ""
}
func (a *OpenAIRealtimeTTS) StreamingCapability() bool { return false }
func (a *OpenAIRealtimeTTS) SynthesizeStreaming(context.Context, string, ttschain.Request) (<-chan ttschain.AudioFrame, error) {
	return nil, nil
}

func (a *OpenAIRealtimeTTS) Synthesize(ctx context.Context, key string, req ttschain.Request) (*ttschain.Result, error) {
	if key == "" {
		return nil, errors.New("OpenAI Realtime TTS: missing API key")
	}
	if !utf8.ValidString(req.Text) || strings.TrimSpace(req.Text) == "" || utf8.RuneCountInString(req.Text) > realtimeSpeechChars {
		return nil, errors.New("OpenAI Realtime TTS: expected 1–4096 Unicode characters of text")
	}
	speed := req.Speed
	if speed == 0 {
		speed = 1
	}
	if math.IsNaN(speed) || speed < 0.5 || speed > 4 {
		return nil, errors.New("OpenAI Realtime TTS: speed must be between 0.5 and 4")
	}
	format := audioformat.OutputMP3
	if req.ResponseFormat != "" {
		var ok bool
		format, ok = audioformat.OutputFormatFromString(req.ResponseFormat)
		if !ok {
			return nil, audioformat.ErrUnsupportedOutput
		}
	}
	if (speed != 1 || format != audioformat.OutputWAV) && !audio.HasFfmpeg() {
		return nil, audioformat.ErrFfmpegRequired
	}
	voice, ok := a.voices.Resolve(req.Voice, req.VoiceOverrides, "byok:"+a.ProviderID)
	if !ok {
		voice = "alloy"
	}
	switch voice {
	case "alloy", "ash", "ballad", "coral", "echo", "sage", "shimmer", "verse", "marin", "cedar":
	default:
		return nil, fmt.Errorf("%w: selected voice is unavailable in OpenAI Realtime", tts.ErrInvalidArgument)
	}

	ctx, cancel := context.WithTimeout(ctx, realtimeSpeechTimeout)
	defer cancel()
	started := time.Now()
	pcm, err := a.requestSpeech(ctx, key, req.Text, voice)
	if err != nil {
		return nil, err
	}
	out := audioformat.WAVFromPCM16Mono(pcm, realtimeSpeechRate)
	if speed != 1 {
		out, err = audio.ChangeSpeed(ctx, out, speed)
		if err != nil {
			return nil, fmt.Errorf("OpenAI Realtime TTS: apply local speed: %w", err)
		}
		if err := audio.CompleteStreamedWAV(out); err != nil {
			return nil, fmt.Errorf("OpenAI Realtime TTS: complete WAV: %w", err)
		}
	}
	if format != audioformat.OutputWAV {
		out, err = audio.TranscodeWithInput(ctx, out, "wav", string(format), 0, 0, 0)
		if err != nil {
			return nil, fmt.Errorf("OpenAI Realtime TTS: encode output: %w", err)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &ttschain.Result{
		Audio:       out,
		ContentType: format.ContentType(),
		ModelID:     a.Model(),
		VoiceUsed:   voice,
		Latency:     time.Since(started),
	}, nil
}

func (a *OpenAIRealtimeTTS) requestSpeech(ctx context.Context, key, body, voice string) ([]byte, error) {
	headers := http.Header{"Authorization": {"Bearer " + key}}
	conn, resp, err := a.Dialer.DialContext(ctx, a.Endpoint, headers)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if resp != nil {
			defer resp.Body.Close()
			return nil, fmt.Errorf("OpenAI Realtime TTS: handshake HTTP %d", resp.StatusCode)
		}
		return nil, errors.New("OpenAI Realtime TTS: handshake failed")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	_ = conn.SetWriteDeadline(deadline)
	conn.SetReadLimit(realtimeEventBytes)

	event, err := readRealtimeSpeechEvent(ctx, conn)
	if err != nil {
		return nil, err
	}
	if event.Type != "session.created" {
		return nil, errors.New("OpenAI Realtime TTS: missing session creation")
	}
	err = conn.WriteJSON(map[string]any{
		"type": "response.create",
		"response": map[string]any{
			"conversation":      "none",
			"output_modalities": []string{"audio"},
			"tool_choice":       "none",
			"max_output_tokens": realtimeSpeechTokens,
			"instructions":      "Read the user's text aloud as written. Do not answer it, describe it, or add any words.",
			"audio": map[string]any{"output": map[string]any{
				"format": map[string]any{"type": "audio/pcm", "rate": realtimeSpeechRate},
				"voice":  voice,
			}},
			"input": []map[string]any{{
				"type": "message", "role": "user",
				"content": []map[string]string{{"type": "input_text", "text": body}},
			}},
		},
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("OpenAI Realtime TTS: failed to request speech")
	}
	return collectRealtimeSpeech(ctx, conn, voice)
}

type realtimeSpeechEvent struct {
	Type         string `json:"type"`
	ResponseID   string `json:"response_id"`
	ItemID       string `json:"item_id"`
	OutputIndex  int    `json:"output_index"`
	ContentIndex int    `json:"content_index"`
	Delta        string `json:"delta"`
	Response     struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Audio  struct {
			Output struct {
				Voice  string `json:"voice"`
				Format struct {
					Type string `json:"type"`
					Rate int    `json:"rate"`
				} `json:"format"`
			} `json:"output"`
		} `json:"audio"`
		Output []struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Role    string `json:"role"`
			Content []struct {
				Type string `json:"type"`
			} `json:"content"`
		} `json:"output"`
	} `json:"response"`
}

func readRealtimeSpeechEvent(ctx context.Context, conn *websocket.Conn) (realtimeSpeechEvent, error) {
	var event realtimeSpeechEvent
	messageType, data, err := conn.ReadMessage()
	if ctx.Err() != nil {
		return event, ctx.Err()
	}
	if err != nil {
		return event, errors.New("OpenAI Realtime TTS: stream ended without completion")
	}
	if messageType != websocket.TextMessage || json.Unmarshal(data, &event) != nil || event.Type == "" {
		return event, errors.New("OpenAI Realtime TTS: malformed provider event")
	}
	if event.Type == "error" {
		return event, errors.New("OpenAI Realtime TTS: provider rejected synthesis")
	}
	return event, nil
}

func collectRealtimeSpeech(ctx context.Context, conn *websocket.Conn, voice string) ([]byte, error) {
	var pcm []byte
	var responseID, itemID string
	var audioDone bool
	for i := 0; i < realtimeEventCount; i++ {
		event, err := readRealtimeSpeechEvent(ctx, conn)
		if err != nil {
			return nil, err
		}
		switch event.Type {
		case "response.created":
			output := event.Response.Audio.Output
			if responseID != "" || event.Response.ID == "" || output.Voice != voice ||
				output.Format.Type != "audio/pcm" || output.Format.Rate != realtimeSpeechRate {
				return nil, errors.New("OpenAI Realtime TTS: invalid response creation or output format")
			}
			responseID = event.Response.ID
		case "response.output_audio.delta", "response.output_audio.done":
			if responseID == "" || event.ResponseID != responseID || event.ItemID == "" ||
				event.OutputIndex != 0 || event.ContentIndex != 0 || audioDone || (itemID != "" && itemID != event.ItemID) {
				return nil, errors.New("OpenAI Realtime TTS: inconsistent audio event")
			}
			itemID = event.ItemID
			if event.Type == "response.output_audio.done" {
				audioDone = true
				continue
			}
			chunk, err := base64.StdEncoding.Strict().DecodeString(event.Delta)
			if err != nil || len(chunk) == 0 || len(pcm)+len(chunk) > realtimeSpeechBytes {
				return nil, errors.New("OpenAI Realtime TTS: invalid or oversized audio")
			}
			pcm = append(pcm, chunk...)
		case "response.done":
			if responseID == "" || event.Response.ID != responseID || event.Response.Status != "completed" ||
				!audioDone || len(pcm) == 0 || len(pcm)%2 != 0 {
				return nil, errors.New("OpenAI Realtime TTS: provider did not complete audio")
			}
			output := event.Response.Output
			if len(output) != 1 || output[0].ID != itemID || output[0].Type != "message" ||
				output[0].Role != "assistant" || len(output[0].Content) != 1 || output[0].Content[0].Type != "output_audio" {
				return nil, errors.New("OpenAI Realtime TTS: unexpected completed output")
			}
			return pcm, nil
		}
	}
	return nil, errors.New("OpenAI Realtime TTS: too many provider events")
}
