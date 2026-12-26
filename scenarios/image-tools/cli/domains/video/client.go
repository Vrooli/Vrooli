package video

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"
)

// submit sends media directly from open files. The short multipart headers
// are the only buffered request data, independent of media size.
func submit(ctx context.Context, client connect.HTTPClient, baseURL, operation, id string, params []byte, input, supplemental string) (*opsv1.RunOpResponse, error) {
	var headers bytes.Buffer
	writer := multipart.NewWriter(&headers)
	if err := writer.WriteField("params", string(params)); err != nil {
		return nil, err
	}
	var body []io.Reader
	var length int64
	flushHeaders := func() {
		length += int64(headers.Len())
		body = append(body, bytes.NewReader(bytes.Clone(headers.Bytes())))
		headers.Reset()
	}
	parts := []struct{ name, filename string }{{"file", input}}
	if supplemental != "" {
		field := "reference"
		switch operation {
		case "join", "analyze":
			field = "next"
		case "edit":
			field = "overlay"
		case "segment":
			field = "background"
		}
		parts = append(parts, struct{ name, filename string }{field, supplemental})
	}
	for _, part := range parts {
		stat, err := os.Stat(part.filename)
		if err != nil {
			return nil, err
		}
		if !stat.Mode().IsRegular() || stat.Size() == 0 {
			return nil, fmt.Errorf("%s must be a nonempty regular file", part.filename)
		}
		file, err := os.Open(part.filename)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		if _, err := writer.CreateFormFile(part.name, filepath.Base(part.filename)); err != nil {
			return nil, err
		}
		flushHeaders()
		body = append(body, io.LimitReader(file, stat.Size()))
		length += stat.Size()
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	flushHeaders()
	url := strings.TrimRight(baseURL, "/") + "/api/v1/video/" + operation
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, io.MultiReader(body...))
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return sendVideoRequest(client, req, id)
}

func submitGeneration(ctx context.Context, client connect.HTTPClient, baseURL, id string, params []byte) (*opsv1.RunOpResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/v1/video/generate", bytes.NewReader(params))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return sendVideoRequest(client, req, id)
}

func sendVideoRequest(client connect.HTTPClient, req *http.Request, id string) (*opsv1.RunOpResponse, error) {
	if len(id) > 128 {
		return nil, fmt.Errorf("operation id exceeds 128 characters")
	}
	req.Header.Set("Idempotency-Key", id)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusAccepted {
		return nil, fmt.Errorf("server returned %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	message := &opsv1.RunOpResponse{}
	if err := protojson.Unmarshal(data, message); err != nil {
		return nil, fmt.Errorf("decode video job response: %w", err)
	}
	if message.GetJobId() == "" {
		return nil, fmt.Errorf("server returned no video job id")
	}
	return message, nil
}
