package imagetools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	"brand-manager/internal/assets"
	"brand-manager/internal/generation"

	"google.golang.org/protobuf/encoding/protojson"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

// submitAI posts the multipart submit edge and parses SubmitAIResponse, mapping
// image-tools' status codes onto the typed brand-level readiness errors.
func (c *Client) submitAI(ctx context.Context, baseURL, operation string, file []byte, params *sharedv1.AIParams) (*sharedv1.SubmitAIResponse, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if len(file) > 0 {
		if err := writeImagePart(mw, "file", "source.png", file); err != nil {
			return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
		}
	}
	if params != nil {
		raw, err := protojson.Marshal(params)
		if err != nil {
			return nil, generation.ErrImageJobFailed{Operation: operation, Detail: "marshal params: " + err.Error()}
		}
		if err := mw.WriteField("params", string(raw)); err != nil {
			return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
		}
	}
	return c.postAI(ctx, baseURL, operation, &body, mw)
}

func writeImagePart(mw *multipart.Writer, field, name string, data []byte) error {
	part, err := mw.CreateFormFile(field, name)
	if err != nil {
		return err
	}
	_, err = part.Write(data)
	return err
}

func (c *Client) postAI(ctx context.Context, baseURL, operation string, body *bytes.Buffer, mw *multipart.Writer) (*sharedv1.SubmitAIResponse, error) {
	if err := mw.Close(); err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
	}

	url := strings.TrimRight(baseURL, "/") + "/api/v1/ai/" + operation
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Image-Tools-App", "brand-manager")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, generation.ErrImageBackendUnavailable{Detail: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	out, readErr := readResponse(resp.Body, 1<<20)
	if readErr != nil && resp.StatusCode == http.StatusAccepted {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: "read submission: " + readErr.Error()}
	}

	if resp.StatusCode != http.StatusAccepted {
		return nil, submitStatusError(operation, resp.StatusCode, strings.TrimSpace(string(out)))
	}
	parsed := &sharedv1.SubmitAIResponse{}
	if err := protojson.Unmarshal(out, parsed); err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: "decode submit response: " + err.Error()}
	}
	if strings.TrimSpace(parsed.GetJobId()) == "" {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: "missing job ID"}
	}
	return parsed, nil
}

// submitStatusError maps the submit edge's HTTP status onto a typed error.
// 409 (model not installed) / 422 (not runnable / override invalid) / 503 (no
// backend / no provider) are readiness problems with actionable hints; a refused
// connection is unavailability; anything else is a job failure.
func submitStatusError(operation string, status int, body string) error {
	var response struct{ Message string }
	if json.Unmarshal([]byte(body), &response) == nil && strings.TrimSpace(response.Message) != "" {
		body = response.Message
	}
	switch status {
	case http.StatusConflict, http.StatusUnprocessableEntity, http.StatusServiceUnavailable:
		return generation.ErrImageBackendNotReady{Operation: operation, Hint: body}
	case http.StatusTooManyRequests:
		return generation.ErrImageRateLimited
	default:
		return generation.ErrImageJobFailed{Operation: operation, Detail: fmt.Sprintf("submit returned %d: %s", status, body)}
	}
}

// runOp posts the synchronous deterministic ops edge and returns the result
// bytes. paramsJSON is the OpParams oneof as protojson (e.g. `{"resize":{...}}`).
func (c *Client) runOp(ctx context.Context, operation string, src []byte, paramsJSON string) ([]byte, error) {
	baseURL, err := c.resolve(ctx)
	if err != nil {
		return nil, generation.ErrImageBackendUnavailable{Detail: err.Error()}
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := writeImagePart(mw, "file", "source.png", src); err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
	}
	if err := mw.WriteField("params", paramsJSON); err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
	}
	if err := mw.Close(); err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
	}

	url := strings.TrimRight(baseURL, "/") + "/api/v1/ops/" + operation + "?output=bytes"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
	if err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Image-Tools-App", "brand-manager")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, generation.ErrImageBackendUnavailable{Detail: err.Error()}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: fmt.Sprintf("operation returned %d", resp.StatusCode)}
	}
	out, err := readResponse(resp.Body, assets.MaxAssetBytes)
	if err == nil {
		err = validateOperation(operation, out)
	}
	if err != nil {
		return nil, generation.ErrImageJobFailed{Operation: operation, Detail: err.Error()}
	}
	return out, nil
}

// downloadBlob fetches the job's result blob bytes + mime.
func (c *Client) downloadBlob(ctx context.Context, baseURL, ref string) ([]byte, string, error) {
	url := strings.TrimRight(baseURL, "/") + "/api/v1/blobs/" + strings.TrimLeft(ref, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("blob returned %d", resp.StatusCode)
	}
	data, err := readResponse(resp.Body, assets.MaxAssetBytes)
	if err != nil {
		return nil, "", err
	}
	media, err := artworkType(data)
	if err != nil {
		return nil, "", err
	}
	return data, media, nil
}

func readResponse(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("response too large")
	}
	if len(data) == 0 {
		return nil, errors.New("empty response")
	}
	return data, nil
}
