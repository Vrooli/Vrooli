package library

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type transferClient interface {
	Do(*http.Request) (*http.Response, error)
}

type transferHTTPError struct {
	Status int
	Body   string
}

func (e *transferHTTPError) Error() string {
	return fmt.Sprintf("photo transfer API returned %d: %s", e.Status, e.Body)
}

func checkTransferStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return &transferHTTPError{Status: resp.StatusCode, Body: strings.TrimSpace(string(data))}
}

// A valid JSON prefix can hide a second or truncated receipt. Bound the entire
// response and decode one JSON value, including on a resumed transfer.
func transferResponse(client transferClient, req *http.Request, target any, limit int64) error {
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request photo transfer: %w", err)
	}
	defer resp.Body.Close()
	if err = checkTransferStatus(resp); err != nil || target == nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("photo transfer response exceeds %d bytes", limit)
	}
	if _, ack := target.(*struct{}); ack && len(data) == 0 {
		return nil
	}
	if err = json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode photo transfer response: %w", err)
	}
	return nil
}

func libraryRequest(ctx context.Context, method, endpoint string, input any) (*http.Request, error) {
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func transferJSON(ctx context.Context, client transferClient, method, endpoint string, input, target any, limit int64) error {
	req, err := libraryRequest(ctx, method, endpoint, input)
	if err != nil {
		return err
	}
	return transferResponse(client, req, target, limit)
}

func dataImportApplyJSON(client transferClient, method, endpoint string, input, target any) error {
	return transferJSON(context.Background(), client, method, endpoint, input, target, 2<<20)
}

func folderImportRequest[T any](ctx context.Context, client transferClient, baseURL, method, endpoint string, input any) (result T, err error) {
	err = transferJSON(ctx, client, method, strings.TrimRight(baseURL, "/")+endpoint, input, &result, 1<<20)
	return
}

// Folder and package uploads use the same endpoint. A duplicate can already
// have a different catalog path, but must still name these original bytes.
type uploadReceipt struct {
	Asset struct {
		ID        string `json:"id"`
		LibraryID string `json:"library_id"`
		SHA256    string `json:"sha256"`
		SizeBytes int64  `json:"size_bytes"`
	} `json:"asset"`
	Duplicate bool `json:"duplicate"`
}

func sendOriginal(client transferClient, req *http.Request, library, digest string, size int64) (uploadReceipt, error) {
	var receipt uploadReceipt
	if err := transferResponse(client, req, &receipt, 1<<20); err != nil {
		return uploadReceipt{}, err
	}
	a := receipt.Asset
	if strings.TrimSpace(a.ID) == "" || a.LibraryID != library || a.SHA256 != digest || a.SizeBytes != size {
		return uploadReceipt{}, fmt.Errorf("photo upload receipt does not match the selected library and original")
	}
	return receipt, nil
}
