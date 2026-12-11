package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
)

// HTTPDoer is the outbound request seam for handlers that proxy or forward
// requests. Production wires a configured *http.Client; tests supply a fake.
type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// Logger is the API's injectable operation-log boundary.
type Logger interface {
	Printf(format string, args ...any)
	Infof(format string, args ...any)
}

type discardLogger struct{}

func (discardLogger) Printf(string, ...any) {}
func (discardLogger) Infof(string, ...any)  {}

func (s *Server) logf(format string, args ...any) {
	if s != nil && s.Logger != nil {
		s.Logger.Printf(format, args...)
		return
	}
	discardLogger{}.Printf(format, args...)
}

// Internal owner APIs can redirect within the discovered origin. Credentials
// and proxy requests must never follow a redirect to a different service.
func ownerHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) == 0 || len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		origin := via[0].URL
		if req.URL.Scheme != origin.Scheme || !strings.EqualFold(req.URL.Host, origin.Host) || req.URL.User != nil {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

// ownerEndpoint combines trusted discovery output with a route built by the
// caller. Reject authority-bearing and parent paths even after URL decoding.
func ownerEndpoint(base, route string) (string, error) {
	origin, err := url.Parse(base)
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" {
		return "", fmt.Errorf("invalid service discovery origin")
	}
	rel, err := url.ParseRequestURI(route)
	if err != nil || !strings.HasPrefix(route, "/") || strings.HasPrefix(route, "//") || rel.IsAbs() || rel.Host != "" {
		return "", fmt.Errorf("invalid service route")
	}
	for _, segment := range strings.Split(rel.Path, "/") {
		if segment == "." || segment == ".." {
			return "", fmt.Errorf("invalid service route segment")
		}
	}
	return strings.TrimRight(origin.String(), "/") + route, nil
}

// BaseClient provides shared HTTP helpers for service clients.
type BaseClient struct {
	httpClient  *http.Client
	serviceName string
	resolver    *discovery.Resolver
}

// NewBaseClient creates a BaseClient for the named service.
func NewBaseClient(serviceName string, timeout time.Duration) BaseClient {
	return BaseClient{
		httpClient:  ownerHTTPClient(timeout),
		serviceName: serviceName,
	}
}

func (b *BaseClient) resolveBaseURL(ctx context.Context) (string, error) {
	if b.resolver != nil {
		return b.resolver.ResolveScenarioURLDefault(ctx, b.serviceName)
	}
	return discovery.ResolveScenarioURLDefault(ctx, b.serviceName)
}

func (b *BaseClient) doGet(ctx context.Context, path string, result interface{}) error {
	baseURL, err := b.resolveBaseURL(ctx)
	if err != nil {
		return fmt.Errorf("resolve %s url: %w", b.serviceName, err)
	}

	target, err := ownerEndpoint(baseURL, path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil) // #nosec G704 -- The origin comes from named service discovery and ownerEndpoint validates the route.
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := b.httpClient.Do(req) // #nosec G704 -- Requests are bound to the discovered owner and the client restricts redirects to its origin.
	if err != nil {
		return fmt.Errorf("%s request failed: %w", b.serviceName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return b.parseError(resp)
	}

	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (b *BaseClient) doJSON(ctx context.Context, path string, body, result interface{}) error {
	baseURL, err := b.resolveBaseURL(ctx)
	if err != nil {
		return fmt.Errorf("resolve %s url: %w", b.serviceName, err)
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}

	target, err := ownerEndpoint(baseURL, path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(bodyBytes)) // #nosec G704 -- The origin comes from named service discovery and ownerEndpoint validates the route.
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := b.httpClient.Do(req) // #nosec G704 -- Requests are bound to the discovered owner and the client restricts redirects to its origin.
	if err != nil {
		return fmt.Errorf("%s request failed: %w", b.serviceName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return b.parseError(resp)
	}

	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (b *BaseClient) doJSONAccept(ctx context.Context, path string, body, result interface{}, acceptStatuses ...int) error {
	baseURL, err := b.resolveBaseURL(ctx)
	if err != nil {
		return fmt.Errorf("resolve %s url: %w", b.serviceName, err)
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}

	target, err := ownerEndpoint(baseURL, path)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(bodyBytes)) // #nosec G704 -- The origin comes from named service discovery and ownerEndpoint validates the route.
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := b.httpClient.Do(req) // #nosec G704 -- Requests are bound to the discovered owner and the client restricts redirects to its origin.
	if err != nil {
		return fmt.Errorf("%s request failed: %w", b.serviceName, err)
	}
	defer resp.Body.Close()

	accepted := false
	for _, s := range acceptStatuses {
		if resp.StatusCode == s {
			accepted = true
			break
		}
	}
	if !accepted {
		return b.parseError(resp)
	}

	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (b *BaseClient) parseError(resp *http.Response) error {
	body, _ := io.ReadAll(resp.Body)
	var errResp struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &errResp); err == nil {
		if errResp.Error != "" {
			return fmt.Errorf("%s error: %s", b.serviceName, errResp.Error)
		}
		if errResp.Message != "" {
			return fmt.Errorf("%s error: %s", b.serviceName, errResp.Message)
		}
	}
	return fmt.Errorf("%s error: status %d, body: %s", b.serviceName, resp.StatusCode, string(body))
}
