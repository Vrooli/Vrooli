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

// Refusal is an answer the provider gave and this package could not map to
// one of the named errors. Code is the provider's own machine-readable reason.
// The body stays out of the message, because it can carry private details.
type Refusal struct {
	Provider string
	Status   int
	Code     string
}

func (e *Refusal) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s returned HTTP %d (%s)", e.Provider, e.Status, e.Code)
	}
	return fmt.Sprintf("%s returned HTTP %d", e.Provider, e.Status)
}

// Reason is what one provider's error body says. Err is the named error it
// stands for: ErrInstanceNotFound, ErrSoldOut, ErrKeyRefused or nil.
type Reason struct {
	Code string
	Err  error
}

// API is how one adapter talks to its provider. Explain reads that provider's
// error format, so nothing outside the adapter's folder knows it.
type API struct {
	Name       string
	BaseURL    string
	HTTPClient *http.Client
	Token      func(context.Context) (string, error)
	// SetKey puts the key on a request. The default is a bearer token.
	SetKey  func(*http.Request, string)
	Explain func(status int, body []byte) Reason
	// Anonymous sends no key, for prices a provider publishes to everyone.
	Anonymous bool
	// Repeatable marks a POST that makes nothing, such as a delete. Losing its
	// reply leaves nothing behind to look for.
	Repeatable bool
}

// DoAuthenticated always contacts exactly the intended provider endpoint.
// Never forward credentials or replay a mutation on a redirect.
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

// Get reads one path. It is the only call the read-only parts use.
func (a API) Get(ctx context.Context, path string, out any) error {
	return a.Do(ctx, http.MethodGet, path, nil, nil, out)
}

// Do sends one JSON request and maps the answer to the package's named errors.
func (a API) Do(ctx context.Context, method, path string, header http.Header, payload, out any) error {
	if method != http.MethodGet {
		ctx = context.WithValue(ctx, writing{}, true)
	}
	key, err := a.key(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.BaseURL+path, body)
	if err != nil {
		return err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	switch {
	case a.Anonymous:
	case a.SetKey != nil:
		a.SetKey(req, key)
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	// A provider can commit the create before a gateway drops the reply.
	// The original hold and intent must then survive for inventory recovery.
	uncertain := func(err error) error {
		if method == http.MethodPost && !a.Repeatable {
			return errors.Join(ErrCreateResponseLost, err)
		}
		return err
	}
	resp, err := DoAuthenticated(a.HTTPClient, req)
	if err != nil {
		return uncertain(fmt.Errorf("%w: %v", ErrProviderUnavailable, err))
	}
	defer resp.Body.Close()
	const maxResponse = 16 << 20
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if readErr != nil || len(data) > maxResponse {
		return uncertain(fmt.Errorf("%w: %s response could not be read", ErrProviderUnavailable, a.Name))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return a.refusal(resp.StatusCode, data, uncertain)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return uncertain(fmt.Errorf("decode %s response: %w", a.Name, err))
		}
	}
	return nil
}

type writing struct{}

// Writing reports that a key is being asked for to change something at the
// provider. Whoever hands out keys can then refuse a key that may only look.
func Writing(ctx context.Context) bool {
	write, _ := ctx.Value(writing{}).(bool)
	return write
}

func (a API) key(ctx context.Context) (string, error) {
	if a.Anonymous {
		return "", nil
	}
	if a.Token == nil {
		return "", fmt.Errorf("%w: %s credential source unavailable", ErrProviderUnavailable, a.Name)
	}
	key, err := a.Token(ctx)
	if err != nil || key == "" || strings.TrimSpace(key) != key {
		// The cause is kept, so a caller can tell "not connected" from "down".
		return "", errors.Join(fmt.Errorf("%w: %s credential unavailable", ErrProviderUnavailable, a.Name), err)
	}
	return key, nil
}

func (a API) refusal(status int, body []byte, uncertain func(error) error) error {
	var reason Reason
	if a.Explain != nil {
		reason = a.Explain(status, body)
	}
	refused := &Refusal{Provider: a.Name, Status: status, Code: reason.Code}
	switch {
	case status == http.StatusUnauthorized:
		return errors.Join(ErrKeyRefused, refused)
	case status >= 500 || status == http.StatusRequestTimeout:
		return uncertain(errors.Join(ErrProviderUnavailable, refused))
	case status == http.StatusTooManyRequests:
		return errors.Join(ErrProviderUnavailable, refused)
	case reason.Err != nil:
		return errors.Join(reason.Err, refused)
	}
	return refused
}
