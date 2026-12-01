package capabilities

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"audio-tools/internal/httpc"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
)

// WhisperChecker verifies that Whisper can accept and process an ASR request by
// sending a minimal silent WAV to the /asr endpoint. This catches cases where
// the Whisper health endpoint (GET /) responds but the ASR path is broken
// (e.g. model not loaded, ffmpeg issues). It is a readiness check, not a
// transcript-quality check.
type WhisperChecker struct {
	BaseURL string
	Doer    httpc.Doer
	Managed *activityedge.WhisperInferenceClient
}

// generateSilentWAV builds a minimal 16kHz mono 16-bit PCM WAV file
// containing 200 ms of silence, above whisper.cpp's minimum after trimming.
func generateSilentWAV() []byte {
	const (
		sampleRate  = 16000
		numChannels = 1
		bitsPerSamp = 16
		numSamples  = 3200
		dataSize    = numSamples * numChannels * (bitsPerSamp / 8)
	)

	buf := &bytes.Buffer{}
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataSize))
	buf.WriteString("WAVE")
	buf.WriteString("fmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint16(numChannels))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*numChannels*bitsPerSamp/8))
	_ = binary.Write(buf, binary.LittleEndian, uint16(numChannels*bitsPerSamp/8))
	_ = binary.Write(buf, binary.LittleEndian, uint16(bitsPerSamp))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataSize))
	buf.Write(make([]byte, dataSize))

	return buf.Bytes()
}

func (c *WhisperChecker) Check(ctx context.Context) (Status, string) {
	if c == nil || c.Doer == nil {
		return StatusUnknown, "checker is not configured"
	}
	liveReq, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/", nil)
	if err != nil {
		return StatusUnavailable, "failed to create request: " + err.Error()
	}
	liveResp, err := c.Doer.Do(liveReq)
	if err != nil {
		return StatusUnavailable, "resource is not responding"
	}
	liveResp.Body.Close()
	if liveResp.StatusCode != http.StatusOK && liveResp.StatusCode != http.StatusTemporaryRedirect {
		return StatusUnavailable, "resource returned unexpected status"
	}
	// Select only a protocol option from this response. The Server header is
	// not model identity or readiness evidence.
	nativeWhisper := liveResp.Header.Get("Server") == "whisper.cpp"

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("audio_file", "health.wav")
	if err != nil {
		return StatusUnavailable, "failed to prepare transcription fixture: " + err.Error()
	}
	if _, err := part.Write(generateSilentWAV()); err != nil {
		return StatusUnavailable, "failed to write transcription fixture: " + err.Error()
	}
	if nativeWhisper {
		// Probe the live recognizer with a 200 ms clip, one decoding
		// temperature, and a text-only response. Transcription retries and
		// language probabilities add work without strengthening readiness.
		for _, field := range []struct{ name, value string }{
			{"audio_ctx", "64"},
			{"temperature_inc", "0"},
			{"response_format", "json"},
		} {
			if err := writer.WriteField(field.name, field.value); err != nil {
				return StatusUnavailable, "failed to configure transcription fixture: " + err.Error()
			}
		}
	}
	if err := writer.Close(); err != nil {
		return StatusUnavailable, "failed to finalize transcription fixture: " + err.Error()
	}

	asrURL := c.BaseURL + "/asr?output=json&language=en"
	asrReq, err := http.NewRequestWithContext(ctx, "POST", asrURL, &body)
	if err != nil {
		return StatusUnavailable, "failed to create transcription request: " + err.Error()
	}
	asrReq.Header.Set("Content-Type", writer.FormDataContentType())

	asrResp, identity, err := c.Managed.Do(asrReq, c.Doer)
	if err != nil {
		return StatusUnavailable, "transcription request failed: " + err.Error()
	}
	defer asrResp.Body.Close()

	if asrResp.StatusCode != http.StatusOK {
		return StatusUnavailable, "transcription endpoint returned non-200 status"
	}

	var result struct {
		Text *string `json:"text"`
	}
	if err := json.NewDecoder(asrResp.Body).Decode(&result); err != nil {
		return StatusUnavailable, "transcription response is not valid JSON"
	}
	if result.Text == nil {
		return StatusUnavailable, "transcription response is missing text"
	}
	if identity != nil {
		return StatusAvailable, fmt.Sprintf("fresh ASR verified, managed Whisper generation %s, selected model SHA-256 %s", identity.Generation, identity.SelectedModelSHA256)
	}

	return StatusAvailable, "resource is healthy and ASR readiness verified; transcript quality not assessed"
}

// KokoroChecker verifies that Kokoro can actually synthesize audio by
// sending a minimal text input to the /v1/audio/speech endpoint. This
// catches cases where the voices endpoint responds but synthesis is broken.
type KokoroChecker struct {
	BaseURL string
	Doer    httpc.Doer
}

func (c *KokoroChecker) Check(ctx context.Context) (Status, string) {
	if c == nil || c.Doer == nil {
		return StatusUnknown, "checker is not configured"
	}
	liveReq, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/v1/audio/voices", nil)
	if err != nil {
		return StatusUnavailable, "failed to create request: " + err.Error()
	}
	liveResp, err := c.Doer.Do(liveReq)
	if err != nil {
		return StatusUnavailable, "resource is not responding"
	}
	liveResp.Body.Close()
	if liveResp.StatusCode != http.StatusOK {
		return StatusUnavailable, "resource returned unexpected status"
	}

	body := `{"input":"test","voice":"af_heart","response_format":"mp3","model":"kokoro"}`
	synthReq, err := http.NewRequestWithContext(ctx, "POST", c.BaseURL+"/v1/audio/speech", strings.NewReader(body))
	if err != nil {
		return StatusUnavailable, "failed to create synthesis request: " + err.Error()
	}
	synthReq.Header.Set("Content-Type", "application/json")

	synthResp, err := c.Doer.Do(synthReq)
	if err != nil {
		return StatusUnavailable, "synthesis request failed: " + err.Error()
	}
	defer synthResp.Body.Close()

	if synthResp.StatusCode != http.StatusOK {
		return StatusUnavailable, "synthesis endpoint returned non-200 status"
	}

	buf := make([]byte, 4)
	n, _ := io.ReadFull(synthResp.Body, buf)
	if n < 4 {
		return StatusUnavailable, "synthesis returned empty audio"
	}

	return StatusAvailable, "resource is healthy and synthesis verified"
}
