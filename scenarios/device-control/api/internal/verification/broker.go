package verification

import (
	"context"
	_ "embed"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

const (
	maxRequests = 128
	maxResource = 4 << 20
	maxTransfer = 24 << 20
	fixturePage = "https://fixture.invalid/"
)

//go:embed fixtures/healthy.html
var healthy []byte

//go:embed fixtures/broken.html
var broken []byte

type fetch struct {
	ID     int    `json:"id"`
	URL    string `json:"url"`
	Method string `json:"method"`
	Kind   string `json:"kind"`
}

type response struct {
	ID      int               `json:"id"`
	Status  int               `json:"status,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
	Error   string            `json:"error,omitempty"`
}

// The browser has no sockets to the host or Internet. The only network path is
// an anonymous, origin-bound GET through this broker. It discards all caller and
// browser headers, including cookies, and never grants redirect authority.
type broker struct {
	target  *url.URL
	fixture []byte
	client  *http.Client
}

func openBroker(ctx context.Context, in contract.Input) (*broker, error) {
	if in.Fixture() {
		target, _ := url.Parse(fixturePage)
		content := healthy
		if in.URL == "fixture://broken" {
			content = broken
		}
		return &broker{target: target, fixture: content}, nil
	}
	target, err := url.Parse(in.URL)
	if err != nil {
		return nil, err
	}
	if target.Path == "" {
		target.Path = "/"
	}
	client, err := contract.PublicHTTPS(ctx, target.Host)
	if err != nil {
		return nil, err
	}
	return &broker{target: target, client: client}, nil
}

func (b *broker) get(ctx context.Context, q fetch) response {
	u, err := url.Parse(q.URL)
	if err != nil || len(q.URL) > 4096 || q.Method != "GET" || u.User != nil || u.Scheme != "https" ||
		u.Host != b.target.Host || strings.ContainsAny(q.URL, "\\\n\r") ||
		(q.Kind == "document" && u.String() != b.target.String()) {
		return response{Error: "request_blocked"}
	}
	if b.fixture != nil {
		if u.Path != "/" {
			return response{Status: 404, Headers: map[string]string{"content-type": "text/plain"}, Body: []byte("Missing")}
		}
		return response{Status: 200, Headers: map[string]string{"content-type": "text/html; charset=utf-8"}, Body: b.fixture}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, q.URL, nil)
	if err != nil {
		return response{Error: "request_blocked"}
	}
	req.Header.Set("User-Agent", "Device-Control-Verification/1.0")
	res, err := b.client.Do(req)
	if err != nil {
		return response{Error: "website_unreachable"}
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return response{Error: "redirect_blocked"}
	case res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 429:
		return response{Error: "access_refused"}
	case res.ContentLength > maxResource:
		return response{Error: "resource_too_large"}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResource+1))
	if err != nil {
		return response{Error: "website_unreachable"}
	}
	if len(data) > maxResource {
		return response{Error: "resource_too_large"}
	}
	headers := map[string]string{}
	for _, name := range []string{"Content-Type", "Content-Encoding", "Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "Cross-Origin-Resource-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Embedder-Policy"} {
		if h := res.Header.Get(name); h != "" {
			headers[strings.ToLower(name)] = h
		}
	}
	return response{Status: res.StatusCode, Headers: headers, Body: data}
}

// Bound outstanding I/O per job; encoding and transfer accounting are atomic.
type exchange struct {
	mu      sync.Mutex
	bytes   int64
	failure string
}

func (e *exchange) send(answer response, write func(any) error) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.failure != "" {
		return false
	}
	if e.bytes+int64(len(answer.Body)) > maxTransfer {
		answer = response{ID: answer.ID, Error: "transfer_limit"}
	}
	e.bytes += int64(len(answer.Body))
	if answer.Error != "" {
		e.failure = answer.Error
		return false
	}
	if err := write(answer); err != nil {
		e.failure = "worker_disconnected"
	}
	return e.failure == ""
}
