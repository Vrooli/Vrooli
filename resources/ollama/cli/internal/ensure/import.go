package ensure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var artifactSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// UploadGGUFBlob sends one already-pinned GGUF file to Ollama's private blob
// endpoint. The caller owns file hashing, disk admission, and managed-daemon
// verification; this method only speaks the Ollama API.
func (c *Client) UploadGGUFBlob(ctx context.Context, sha256 string, file io.Reader, size int64) error {
	sha256 = strings.TrimSpace(sha256)
	if !artifactSHA256.MatchString(sha256) || file == nil || size <= 0 {
		return errors.New("GGUF blob upload requires a lowercase SHA-256 digest, file, and positive size")
	}
	digest := "sha256:" + sha256
	u := strings.TrimRight(c.BaseURL, "/") + "/api/blobs/" + url.PathEscape(digest)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, file)
	if err != nil {
		return fmt.Errorf("create Ollama GGUF blob request: %w", err)
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("upload Ollama GGUF blob %s: %w", digest, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("upload Ollama GGUF blob %s: HTTP %d: %s", digest, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// CreateGGUFModel creates one new Ollama model from an uploaded, digested GGUF
// blob. It deliberately never overwrites an existing tag; the owner must prove
// the intended identity and select it through policy separately.
func (c *Client) CreateGGUFModel(ctx context.Context, model, filename, sha256 string, licenses []string) error {
	if !artifactSHA256.MatchString(strings.TrimSpace(sha256)) || strings.TrimSpace(model) == "" || strings.TrimSpace(filename) == "" {
		return errors.New("GGUF model creation requires a model name, file name, and lowercase SHA-256 digest")
	}
	stream := false
	body, err := json.Marshal(map[string]any{
		"model":   model,
		"stream":  &stream,
		"files":   map[string]string{filename: "sha256:" + sha256},
		"license": licenses,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/api/create", strings.NewReader(string(body)))
	if err != nil {
		return fmt.Errorf("create Ollama GGUF model request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("create Ollama GGUF model %q: %w", model, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("create Ollama GGUF model %q: HTTP %d: %s", model, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return fmt.Errorf("decode Ollama GGUF model creation result: %w", err)
	}
	if result.Error != "" || !strings.EqualFold(strings.TrimSpace(result.Status), "success") {
		return fmt.Errorf("Ollama GGUF model creation did not confirm success (status %q, error %q)", result.Status, result.Error)
	}
	return nil
}
