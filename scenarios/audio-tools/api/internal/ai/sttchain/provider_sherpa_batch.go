package sttchain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"audio-tools/internal/audioformat"
)

// SherpaBatchBackend binds an explicit catalog model to its expected native
// composition. Health and inference both verify the loaded identity.
type SherpaBatchBackend struct {
	Endpoint    string
	ModelID     string
	Composition string
}

var sherpaBatchHTTP = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

func (b *SherpaBatchBackend) Model() string { return b.ModelID }

func (b *SherpaBatchBackend) IsAvailable(ctx context.Context) bool {
	return b.IsServiceable(ctx)
}

func (b *SherpaBatchBackend) IsServiceable(ctx context.Context) bool {
	_, err := b.call(ctx, http.MethodGet, "/healthz/offline-stt", nil)
	return err == nil
}

func (b *SherpaBatchBackend) Transcribe(ctx context.Context, req Request) (BatchResult, error) {
	if req.Model != "" && req.Model != b.ModelID {
		return BatchResult{}, ErrUnaryModelUnavailable
	}
	if req.InitialPrompt != "" {
		return BatchResult{}, fmt.Errorf("Sherpa offline does not accept initial prompts")
	}
	codec, err := audioformat.Detect(audioformat.CodecFromString(req.Format), req.Audio)
	if err != nil {
		return BatchResult{}, err
	}
	pcm, err := sherpaBatchPCM(ctx, codec, req.Audio)
	if err != nil {
		return BatchResult{}, err
	}
	result, err := b.call(ctx, http.MethodPost, "/v1/audio/transcriptions", pcm)
	if err != nil {
		return BatchResult{}, err
	}
	return BatchResult{
		Text: result, ModelID: b.ModelID, CompositionSHA256: b.Composition,
		DurationSeconds: float64(pcm.Size()) / (audioformat.CanonicalSampleRate * audioformat.CanonicalBytesPerSample),
	}, nil
}

func sherpaBatchPCM(ctx context.Context, codec audioformat.Codec, input []byte) (*io.SectionReader, error) {
	const maxPCMBytes = 15 * audioformat.CanonicalSampleRate * audioformat.CanonicalBytesPerSample
	pcm, err := audioformat.IndexedCanonicalPCM(codec, bytes.NewReader(input), int64(len(input)))
	if err != nil {
		return nil, err
	}
	if pcm == nil {
		normalized, err := audioformat.New().NormalizeBounded(ctx, codec, input, maxPCMBytes)
		if err != nil {
			return nil, err
		}
		pcm = io.NewSectionReader(bytes.NewReader(normalized), 0, int64(len(normalized)))
	}
	if pcm.Size() > maxPCMBytes {
		return nil, fmt.Errorf("%w: Sherpa offline accepts at most 15 seconds", audioformat.ErrPCMOutputLimit)
	}
	if pcm.Size() == 0 || pcm.Size()%audioformat.CanonicalBytesPerSample != 0 {
		return nil, fmt.Errorf("Sherpa offline requires complete 16 kHz mono PCM for at most 15 seconds")
	}
	return pcm, nil
}

func (b *SherpaBatchBackend) call(ctx context.Context, method, path string, pcm io.Reader) (string, error) {
	if b.Endpoint == "" || b.Composition == "" {
		return "", ErrUnaryModelUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(b.Endpoint, "/")+path, pcm)
	if err != nil {
		return "", err
	}
	if pcm != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Sherpa-Composition-SHA256", b.Composition)
	}
	resp, err := sherpaBatchHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusPreconditionFailed, http.StatusServiceUnavailable:
		return "", fmt.Errorf("%w: Sherpa offline returned HTTP %d", ErrUnaryModelUnavailable, resp.StatusCode)
	default:
		return "", fmt.Errorf("Sherpa offline returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		Text        *string `json:"text"`
		Composition string  `json:"composition_sha256"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return "", err
	}
	if result.Composition != b.Composition {
		return "", fmt.Errorf("%w: Sherpa offline composition mismatch", ErrUnaryModelUnavailable)
	}
	if pcm != nil {
		if result.Text == nil {
			return "", fmt.Errorf("Sherpa offline response lacks transcript")
		}
		return *result.Text, nil
	}
	return "", nil
}
