package byok

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/httpc"

	"github.com/vrooli/api-core/schedule"
)

const (
	maxOpenAIWhisperResponseBytes = 16 << 20
	openAIWhisperModel            = "whisper-1"
	openAITranscribeModel         = "gpt-transcribe"
)

// OpenAIFileSTT calls OpenAI's file transcription endpoint. The catalog's
// protocol selects the model and its metadata contract.
type OpenAIFileSTT struct {
	model      string
	ProviderID string
	Endpoint   string
	Doer       httpc.Doer
	Clock      schedule.Clock
}

func NewOpenAIWhisperSTT() *OpenAIFileSTT {
	return newOpenAIFileSTT(openAIWhisperModel)
}

func NewOpenAITranscribeSTT() *OpenAIFileSTT {
	return newOpenAIFileSTT(openAITranscribeModel)
}

func newOpenAIFileSTT(model string) *OpenAIFileSTT {
	return &OpenAIFileSTT{
		model:    model,
		Endpoint: "https://api.openai.com/v1/audio/transcriptions",
		Doer:     httpc.DefaultDoer(),
		Clock:    schedule.System(),
	}
}

func (a *OpenAIFileSTT) ID() string {
	if a.ProviderID != "" {
		return a.ProviderID
	}
	return "openai-whisper"
}
func (a *OpenAIFileSTT) Model() string { return a.model }

func (a *OpenAIFileSTT) IsAvailable(ctx context.Context, key string) bool {
	return key != ""
}

// StreamingCapability declines live microphone streams. File transcription
// and live Realtime STT use different request protocols.
func (a *OpenAIFileSTT) StreamingCapability() bool { return false }

func (a *OpenAIFileSTT) TranscribeStreaming(_ context.Context, _ string, _ sttchain.StreamStart, _ <-chan sttchain.AudioChunk) (<-chan sttchain.StreamEvent, error) {
	return nil, nil
}

func (a *OpenAIFileSTT) Transcribe(ctx context.Context, key string, req sttchain.Request) (*sttchain.Result, error) {
	if key == "" {
		return nil, fmt.Errorf("openai-whisper: missing API key")
	}
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)

	audio, filename, err := openAIFileUpload(req.Format, req.Audio)
	if err != nil {
		return nil, fmt.Errorf("openai-whisper: %w", err)
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(audio); err != nil {
		return nil, err
	}
	if err := mw.WriteField("model", a.Model()); err != nil {
		return nil, err
	}
	if err := mw.WriteField("response_format", "json"); err != nil {
		return nil, err
	}
	if hint := strings.TrimSpace(req.Language); hint != "" && !strings.EqualFold(hint, "auto") {
		field := "language"
		if a.Model() == openAITranscribeModel {
			field = "languages[]"
		}
		if err := mw.WriteField(field, hint); err != nil {
			return nil, err
		}
	}
	if req.InitialPrompt != "" {
		if err := mw.WriteField("prompt", req.InitialPrompt); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint, body)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+key)
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())

	clk := a.Clock
	if clk == nil {
		clk = schedule.System()
	}
	start := clk.Now()
	resp, err := a.Doer.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("openai-whisper: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("openai-whisper: HTTP %d", resp.StatusCode)
	}
	data, err := readProviderResponse(resp.Body, maxOpenAIWhisperResponseBytes)
	if err != nil {
		return nil, fmt.Errorf("openai-whisper: read response: %w", err)
	}

	var out struct {
		Text      *string `json:"text"`
		Languages []struct {
			Code string `json:"code"`
		} `json:"languages"`
		// Provider billing usage is deliberately excluded. A billed duration
		// (possibly rounded) or token count is not a media duration.
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("openai-whisper: decode response: %w", err)
	}
	if out.Text == nil {
		return nil, fmt.Errorf("openai-whisper: response missing transcription text")
	}
	detectedLanguage := req.Language
	if a.Model() == openAITranscribeModel {
		detectedLanguage = ""
		for _, language := range out.Languages {
			if code := strings.TrimSpace(language.Code); code != "" {
				detectedLanguage = code
				break
			}
		}
	}
	return &sttchain.Result{
		Text:             *out.Text,
		DetectedLanguage: detectedLanguage,
		ModelID:          a.Model(),
		Latency:          clk.Now().Sub(start),
	}, nil
}

func openAIFileUpload(format string, audio []byte) ([]byte, string, error) {
	codec, err := audioformat.Detect(audioformat.CodecFromString(format), audio)
	if err != nil {
		return nil, "", err
	}
	switch codec {
	case audioformat.CodecPCMS16LE:
		if len(audio)%2 != 0 {
			return nil, "", fmt.Errorf("canonical PCM must contain complete 16-bit samples")
		}
		return audioformat.WAVFromCanonicalPCM(audio), "audio.wav", nil
	case audioformat.CodecOpus:
		container, _ := audioformat.Detect(audioformat.CodecUnknown, audio)
		if container == audioformat.CodecOGG || container == audioformat.CodecWebM {
			return audio, "audio." + container.String(), nil
		}
	case audioformat.CodecAAC:
		if len(audio) >= 8 && string(audio[4:8]) == "ftyp" {
			return audio, "audio.m4a", nil
		}
	default:
		return audio, "audio." + codec.String(), nil
	}
	return nil, "", fmt.Errorf("OpenAI requires a supported container for %s audio", codec)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
