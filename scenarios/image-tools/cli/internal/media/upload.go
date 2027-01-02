// Package media owns the multipart and managed-result transport shared by CLI
// commands. Command handlers supply the concrete operation and protobuf types.
package media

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
	"github.com/vrooli/cli-core/cliapp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type File struct{ Field, Path string }

type Upload struct {
	Files            []File
	ID               string
	MaxFileBytes     int64
	MaxResponseBytes int64
}

// Post streams open files with a known Content-Length. Only multipart headers
// and settings are buffered, even when many plates share a single request.
func (u Upload) Post(ctx context.Context, client connect.HTTPClient, url string, params []byte) (*http.Response, error) {
	var headers bytes.Buffer
	writer := multipart.NewWriter(&headers)
	if params != nil {
		if err := writer.WriteField("params", string(params)); err != nil {
			return nil, err
		}
	}
	var parts []io.Reader
	var length int64
	flush := func() {
		length += int64(headers.Len())
		parts = append(parts, bytes.NewReader(bytes.Clone(headers.Bytes())))
		headers.Reset()
	}
	for _, part := range u.Files {
		f, n, err := openFile(part, u.MaxFileBytes)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if _, err = writer.CreateFormFile(part.Field, filepath.Base(part.Path)); err != nil {
			return nil, err
		}
		flush()
		parts = append(parts, io.LimitReader(f, n))
		length += n
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	flush()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, io.MultiReader(parts...))
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if u.ID != "" {
		req.Header.Set("Idempotency-Key", u.ID)
	}
	return client.Do(req)
}

func openFile(part File, limit int64) (*os.File, int64, error) {
	stat, err := os.Stat(part.Path)
	if err != nil {
		return nil, 0, fmt.Errorf("read %s %q: %w", part.Field, part.Path, err)
	}
	if !stat.Mode().IsRegular() || stat.Size() == 0 {
		return nil, 0, fmt.Errorf("%s must be a nonempty regular file", part.Path)
	}
	if limit > 0 && stat.Size() > limit {
		return nil, 0, fmt.Errorf("%s exceeds %d bytes", part.Path, limit)
	}
	f, err := os.Open(part.Path)
	return f, stat.Size(), err
}

// Call sends a typed settings part and decodes the expected protobuf JSON.
func (u Upload) Call(ctx context.Context, core *cliapp.ScenarioApp, path string, params, result proto.Message, expected int) error {
	var encoded []byte
	var err error
	if params != nil {
		encoded, err = protojson.Marshal(params)
		if err != nil {
			return fmt.Errorf("marshal params: %w", err)
		}
	}
	hc, base := cliapp.NewConnectHTTPClient(core)
	resp, err := u.Post(ctx, hc, strings.TrimRight(base, "/")+path, encoded)
	if err != nil {
		return fmt.Errorf("post %s: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := payload(resp.Body, u.MaxResponseBytes)
	if err != nil {
		return err
	}
	if resp.StatusCode != expected {
		return fmt.Errorf("%s failed (%d): %s", path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if err := protojson.Unmarshal(data, result); err != nil {
		return fmt.Errorf("decode %s response: %w", path, err)
	}
	return nil
}

func payload(body io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		return io.ReadAll(body)
	}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response exceeds %d bytes", limit)
	}
	return data, err
}
