package video

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/cli/internal/media"
)

// submit sends media directly from open files. The short multipart headers
// are the only buffered request data, independent of media size.
func submit(ctx context.Context, client connect.HTTPClient, baseURL, operation, id string, params []byte, input, field, supplemental string) (*sharedv1.RunOpResponse, error) {
	if len(id) > 128 {
		return nil, fmt.Errorf("operation id exceeds 128 characters")
	}
	upload := media.Upload{ID: id, Files: []media.File{{Field: "file", Path: input}}}
	if supplemental != "" {
		upload.Files = append(upload.Files, media.File{Field: field, Path: supplemental})
	}
	resp, err := upload.Post(ctx, client, strings.TrimRight(baseURL, "/")+"/api/v1/video/"+operation, params)
	return videoResponse(resp, err)
}

func submitGeneration(ctx context.Context, client connect.HTTPClient, baseURL, operation, id string, params []byte) (*sharedv1.RunOpResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+"/api/v1/video/"+operation, bytes.NewReader(params))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if len(id) > 128 {
		return nil, fmt.Errorf("operation id exceeds 128 characters")
	}
	req.Header.Set("Idempotency-Key", id)
	return videoResponse(client.Do(req))
}

func videoResponse(resp *http.Response, err error) (*sharedv1.RunOpResponse, error) {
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
	message := &sharedv1.RunOpResponse{}
	if err := protojson.Unmarshal(data, message); err != nil {
		return nil, fmt.Errorf("decode video job response: %w", err)
	}
	if message.GetJobId() == "" {
		return nil, fmt.Errorf("server returned no video job id")
	}
	return message, nil
}
