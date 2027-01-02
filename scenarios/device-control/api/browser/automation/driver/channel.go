package driver

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/vrooli/api-core/localhttp"
)

const (
	commandKeyEnv  = "DEVICE_CONTROL_DRIVER_KEY"
	callbackKeyEnv = "DEVICE_CONTROL_CALLBACK_KEY"
	commandHeader  = "X-Device-Control-Driver"
	callbackHeader = "X-Device-Control-Callback"
)

// Generate independent, process-scoped channel keys for a managed helper.
// A callback does not grant session admission or administrative recovery.
var commandKey = sync.OnceValue(rand.Text)
var callbackKey = sync.OnceValue(rand.Text)

func LocalEndpoint(raw string) bool {
	return strings.TrimSuffix(raw, "/") == managedEndpoint()
}

func SidecarChannelEnvironment() []string {
	return []string{commandKeyEnv + "=" + commandKey(), callbackKeyEnv + "=" + callbackKey()}
}

func CallbackOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := callbackKey()
		endpoint, err := Endpoint()
		if err != nil {
			http.Error(w, "Driver unavailable", http.StatusServiceUnavailable)
			return
		}
		if !LocalEndpoint(endpoint) {
			expected = os.Getenv(callbackKeyEnv)
		}
		if expected == "" || len(r.Header.Values(callbackHeader)) != 1 || subtle.ConstantTimeCompare([]byte(expected), []byte(r.Header.Get(callbackHeader))) != 1 {
			http.Error(w, "Private driver callback required", http.StatusUnauthorized)
			return
		}
		r.Header.Del(callbackHeader)
		next.ServeHTTP(w, r)
	})
}

func WithTransportKey(key string) ClientOption {
	return func(c *Client) { c.transportKey = key }
}

type authenticatedTransport struct {
	origin string
	key    string
	inner  http.RoundTripper
}

func (t authenticatedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := req.URL
	if u.User != nil || (u.Scheme+"://"+u.Host) != t.origin || (req.Host != "" && req.Host != u.Host) {
		return nil, errors.New("driver destination mismatch")
	}
	request := req.Clone(req.Context())
	request.Header.Set(commandHeader, t.key)
	return t.inner.RoundTrip(request)
}

func (c *Client) protectTransport() error {
	if c.transportKey == "" {
		return nil
	}
	httpClient, ok := c.httpClient.(*http.Client)
	if !ok {
		return errors.New("driver channel requires a standard HTTP client")
	}
	u, err := url.Parse(c.baseURL)
	if err != nil || u.User != nil || u.Host == "" || (u.Scheme != "https" && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") {
		return errors.New("invalid authenticated driver origin")
	}
	client := *httpClient
	inner := client.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	client.Transport = authenticatedTransport{origin: u.Scheme + "://" + u.Host, key: c.transportKey, inner: inner}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.httpClient = &client
	return nil
}

const protectedPrefix = "/api/v1/browser"

var protectedSession = regexp.MustCompile(`^/protected/session/[A-Za-z0-9_-]{1,128}/(observation|navigate|fill|clear|submit|confirm|count-records|close)$`)

// ProtectedHandler relays the small document protocol used by Secrets Manager.
// A personal UI session may not act as this service or inspect protected pages.
func (c *Client) ProtectedHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !localhttp.IsOwner(r.Context()) || r.URL.IsAbs() || r.URL.RawQuery != "" || r.URL.RawPath != "" || c.transportKey == "" {
			http.Error(w, "Private owner transport required", http.StatusForbidden)
			return
		}
		path, ok := strings.CutPrefix(r.URL.Path, protectedPrefix)
		parts := protectedSession.FindStringSubmatch(path)
		start := path == "/protected/session/start"
		if !ok || (!start && parts == nil) {
			http.NotFound(w, r)
			return
		}
		method := http.MethodPost
		if !start && parts[1] == "observation" {
			method = http.MethodGet
		}
		if r.Method != method {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		request, err := http.NewRequestWithContext(r.Context(), method, c.baseURL+path, http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		request.Header.Set("Content-Type", "application/json")
		if !start {
			for _, key := range []string{SessionExecutionHeader, SessionLeaseHeader} {
				if len(r.Header.Values(key)) != 1 || r.Header.Get(key) == "" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				request.Header.Set(key, r.Header.Get(key))
			}
		}
		response, err := c.httpClient.Do(request)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		const maxResponse = 16 << 10
		raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
		defer clear(raw)
		if err != nil || len(raw) > maxResponse {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			raw = protectedRefusal(path, response.StatusCode, raw)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(raw)
	})
}

// Negative receipts distinguish a confirmed refusal from a lost response.
// Never relay a driver's diagnostic text, page contents or supplied input.
func protectedRefusal(path string, status int, body []byte) []byte {
	var receipt struct {
		Class  string `json:"operation_class"`
		Status string `json:"status"`
		Error  struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &receipt) != nil {
		return nil
	}
	switch {
	case status == http.StatusNotFound && strings.HasSuffix(path, "/close") && receipt.Error.Code == "SESSION_NOT_FOUND":
		return []byte(`{"error":{"code":"SESSION_NOT_FOUND"}}`)
	case status == http.StatusConflict && strings.HasSuffix(path, "/submit") && receipt.Class == "protected_submit" && receipt.Status == "refused":
		return []byte(`{"operation_class":"protected_submit","status":"refused"}`)
	}
	return nil
}
