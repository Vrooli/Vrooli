package diarization

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
)

var ErrUnavailable = errors.New("speaker diarization is unavailable")

const maxDiarizationResponseBytes = 4 << 20

type Turn struct {
	Start   float64
	End     float64
	Speaker int
}

type Client interface {
	Diarize(context.Context, io.Reader, string) ([]Turn, error)
}

type NemotronClient struct {
	baseURL string
	http    *http.Client
}

func NewNemotronClient(baseURL string) *NemotronClient {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return &NemotronClient{}
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return &NemotronClient{
		baseURL: parsed.String(),
		http: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}
}

func (c *NemotronClient) Diarize(ctx context.Context, audio io.Reader, filename string) ([]Turn, error) {
	if c == nil || c.baseURL == "" || c.http == nil || audio == nil {
		return nil, ErrUnavailable
	}
	filename = strings.TrimSpace(filename)
	if filename == "" {
		filename = "recording.wav"
	}

	reader, writer := io.Pipe()
	defer reader.Close()
	multipartWriter := multipart.NewWriter(writer)
	go func() {
		part, err := multipartWriter.CreateFormFile("file", filename)
		if err == nil {
			_, err = io.Copy(part, audio)
		}
		if err == nil {
			err = multipartWriter.Close()
		} else {
			_ = multipartWriter.Close()
		}
		_ = writer.CloseWithError(err)
	}()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/audio/diarizations", reader)
	if err != nil {
		_ = reader.CloseWithError(err)
		return nil, err
	}
	request.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	response, err := c.http.Do(request)
	if err != nil {
		_ = reader.CloseWithError(err)
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusServiceUnavailable || response.StatusCode == http.StatusNotFound {
			return nil, ErrUnavailable
		}
		return nil, fmt.Errorf("speaker diarization returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxDiarizationResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read speaker diarization result: %w", err)
	}
	if len(body) > maxDiarizationResponseBytes {
		return nil, errors.New("speaker diarization result exceeds 4 MiB")
	}
	var result struct {
		Segments *[]struct {
			Start   float64 `json:"start"`
			End     float64 `json:"end"`
			Speaker int     `json:"speaker"`
		} `json:"segments"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode speaker diarization result: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("speaker diarization returned multiple JSON values")
		}
		return nil, fmt.Errorf("decode trailing speaker diarization result: %w", err)
	}
	if result.Segments == nil {
		return nil, errors.New("speaker diarization response is missing segments")
	}
	turns := make([]Turn, 0, len(*result.Segments))
	for _, segment := range *result.Segments {
		if math.IsNaN(segment.Start) || math.IsInf(segment.Start, 0) || math.IsNaN(segment.End) || math.IsInf(segment.End, 0) || segment.Start < 0 || segment.End <= segment.Start || segment.Speaker < 1 || segment.Speaker > 8 {
			return nil, errors.New("speaker diarization returned invalid timing or speaker identity")
		}
		turns = append(turns, Turn{Start: segment.Start, End: segment.End, Speaker: segment.Speaker})
	}
	return turns, nil
}

var _ Client = (*NemotronClient)(nil)
