package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type HTTPNotFound struct {
	Body    []byte
	Message string
}

func (e *HTTPNotFound) Error() string { return e.Message }

// DoAuthenticated always contacts exactly the intended provider endpoint.
// Never forward bearer credentials or replay a mutation on a redirect.
func DoAuthenticated(client *http.Client, req *http.Request) (*http.Response, error) {
	if client == nil {
		client = http.DefaultClient
	}
	bound := *client
	bound.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if bound.Timeout <= 0 {
		bound.Timeout = 30 * time.Second
	}
	return bound.Do(req)
}

// DoJSONRequest sends an authenticated JSON request to a provider API.
func DoJSONRequest(ctx context.Context, token func(context.Context) (string, error), client *http.Client, baseURL, defaultBaseURL, name, method, path string, payload, out any) error {
	if token == nil {
		return fmt.Errorf("%w: %s credential source unavailable", ErrProviderUnavailable, name)
	}
	value, err := token(ctx)
	if err != nil || value == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("%w: %s credential unavailable", ErrProviderUnavailable, name)
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+value)
	req.Header.Set("Content-Type", "application/json")
	// A provider can commit the create before a gateway drops the reply.
	// The original hold and intent must then survive for inventory recovery.
	uncertain := func(err error) error {
		if method == http.MethodPost {
			return errors.Join(ErrCreateResponseLost, err)
		}
		return err
	}
	resp, err := DoAuthenticated(client, req)
	if err != nil {
		return uncertain(fmt.Errorf("%w: %v", ErrProviderUnavailable, err))
	}
	defer resp.Body.Close()
	const maxResponse = 4 << 20
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if readErr != nil || len(data) > maxResponse {
		return uncertain(fmt.Errorf("%w: %s response could not be read", ErrProviderUnavailable, name))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := fmt.Sprintf("%s returned HTTP %d", name, resp.StatusCode)
		if resp.StatusCode == http.StatusNotFound {
			return &HTTPNotFound{Body: data, Message: message}
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout {
			return uncertain(fmt.Errorf("%w: %s", ErrProviderUnavailable, message))
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return fmt.Errorf("%w: %s", ErrProviderUnavailable, message)
		}
		return fmt.Errorf("%s", message)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return uncertain(fmt.Errorf("decode %s response: %w", name, err))
		}
	}
	return nil
}
