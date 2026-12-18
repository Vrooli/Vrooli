package assistance

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	analysis "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/analysis"
	"google.golang.org/protobuf/encoding/protojson"
)

const MaxImageAttachmentBytes = 2 << 20

func imageMatches(name string, data []byte) bool {
	expected := "image/png"
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".png" {
		expected = "image/jpeg"
	}
	if len(data) > MaxImageAttachmentBytes || http.DetectContentType(data) != expected {
		return false
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || config.Width*config.Height > 8_000_000 {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(data))
	return err == nil
}

func (s *ImportService) readImage(ctx context.Context, source ImportSource) (ImportedRecipe, string) {
	if s.ocr == nil {
		return ImportedRecipe{}, "ocr_unavailable"
	}
	text, err := s.ocr.ReadText(ctx, source.Name, source.Image)
	if err != nil {
		if ctx.Err() != nil {
			return ImportedRecipe{}, "interrupted"
		}
		return ImportedRecipe{}, "ocr_unavailable"
	}
	notes, err := TextSource(text)
	if err != nil {
		return ImportedRecipe{}, "ocr_no_text"
	}
	result := parseTextRecipe(notes.Text)
	result.SourceDigest = sourceDigest(string(source.Image))
	return result, ""
}

type imageToolsOCR struct {
	resolve func(context.Context) (string, error)
	client  *http.Client
}

func NewImageToolsOCR() ImageReader {
	return imageToolsOCR{
		resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "image-tools")
		},
		client: &http.Client{
			Timeout:       40 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (reader imageToolsOCR) ReadText(ctx context.Context, name string, data []byte) (string, error) {
	unavailable := errors.New("local image text reading is unavailable")
	if database.IsTestMode(ctx) {
		return "", unavailable
	}
	discoverCtx, stop := context.WithTimeout(ctx, 2*time.Second)
	base, err := reader.resolve(discoverCtx)
	stop()
	if err != nil {
		return "", unavailable
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", unavailable
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/analysis/ocr", &body)
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	response, err := reader.client.Do(request)
	if err != nil {
		return "", unavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", unavailable
	}
	const maxOCRResponse = 256 << 10
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxOCRResponse+1))
	parsed := &analysis.AnalyzeResponse{}
	if err != nil || len(raw) > maxOCRResponse || protojson.Unmarshal(raw, parsed) != nil ||
		parsed.GetJobId() == "" || parsed.GetOcr() == nil {
		return "", unavailable
	}
	return parsed.GetOcr().GetFullText(), nil
}
