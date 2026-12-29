package openrouter

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	apiKeyEnv  = "OPENROUTER_API_KEY" // #nosec G101 -- environment variable name, not a hardcoded credential.
	baseURLEnv = "OPENROUTER_BASE_URL"
)

var ErrAPIKeyMissing = errors.New("OPENROUTER_API_KEY not configured")

// The messages name the setting and never repeat its value, which may hold a password.
var (
	errUnsafeBaseURL  = errors.New("OPENROUTER_BASE_URL must use https, or http to this computer, with no user name or password in it")
	errUnsafeRedirect = errors.New("openrouter redirect refused: it would send the key over an unprotected connection")
)

type Config struct {
	APIKey  string
	BaseURL string
}

type Status struct {
	Configured bool
	Error      string
}

// ResolveConfig is the only source of the key, so it is also where an address
// the key may not be sent to is refused.
func ResolveConfig() (Config, error) {
	apiKey := strings.TrimSpace(os.Getenv(apiKeyEnv))
	if apiKey == "" {
		return Config{}, ErrAPIKeyMissing
	}
	baseURL := strings.TrimSpace(os.Getenv(baseURLEnv))
	if err := checkBaseURL(baseURL); err != nil {
		return Config{}, err
	}
	return Config{APIKey: apiKey, BaseURL: baseURL}, nil
}

// checkBaseURL accepts an empty setting (the default address), https anywhere,
// and http only to the loopback interface.
func checkBaseURL(raw string) error {
	if raw == "" {
		return nil
	}
	address, err := url.Parse(raw)
	if err != nil || !safeAddress(address) {
		return errUnsafeBaseURL
	}
	return nil
}

func safeAddress(address *url.URL) bool {
	host := address.Hostname()
	if host == "" || address.User != nil {
		return false
	}
	if address.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(host)
	return address.Scheme == "http" && (strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback())
}

// NewHTTPClient is the client for requests that carry the key. It follows a
// redirect only to an address the key may be sent to, and never from https to http.
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		downgrade := via[len(via)-1].URL.Scheme == "https" && next.URL.Scheme != "https"
		if len(via) >= 10 || downgrade || !safeAddress(next.URL) {
			return errUnsafeRedirect
		}
		return nil
	}}
}

func CheckConfig() Status {
	if _, err := ResolveConfig(); err != nil {
		return Status{Configured: false, Error: err.Error()}
	}
	return Status{Configured: true}
}
