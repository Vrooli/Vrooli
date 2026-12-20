package workspaceipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/workspaceipc/desktop"
)

// LaunchEnv is supervisor-owned. Consume it before any service starts children.
// Each API receives only the endpoints it owns, never the renderer token as
// evidence of service identity.
const LaunchEnv = desktop.LaunchEnv

var desktopLinks = readLaunchLinks()

func readLaunchLinks() map[string]string {
	raw, ok := os.LookupEnv(LaunchEnv)
	if !ok {
		return nil
	}
	os.Unsetenv(LaunchEnv)
	var links map[string]string
	if json.Unmarshal([]byte(raw), &links) != nil {
		return nil
	}
	return links
}

// PrivateEnabled selects a transport before any requests. Authentication
// failures never select a different transport.
func PrivateEnabled() bool {
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return os.Getenv("VROOLI_AUTH_MODE") == "personal_local"
	}
	if runtime.GOOS != "linux" || os.Getenv("VROOLI_LIFECYCLE_MANAGED") != "true" {
		return false
	}
	mode := os.Getenv("VROOLI_AUTH_MODE")
	// The local Device Control process has no human login mode. Its private listener
	// accepts only an API peer verified by the lifecycle and the kernel.
	return mode == "personal_local" || (mode == "" && os.Getenv("VROOLI_SCENARIO") == "device-control")
}

func ServePrivate(ctx context.Context, provider, caller string, handler http.Handler) (func(), error) {
	if !PrivateEnabled() || provider != os.Getenv("VROOLI_SCENARIO") || handler == nil {
		return nil, errUnavailable
	}
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		return serveDesktop(ctx, desktop.Link{Provider: provider, Caller: caller, Channel: desktop.Browser}, handler)
	}
	return servePair(ctx, provider, caller, handler)
}

// PrivateClient returns nil for deployments using the normal service issuer.
// An unavailable private peer fails its request instead of using another app.
func PrivateClient(provider, caller string, timeout time.Duration) *http.Client {
	if !PrivateEnabled() {
		return nil
	}
	return transportClient(desktop.Link{Provider: provider, Caller: caller, Channel: desktop.Browser}, timeout)
}

// PostJSON uses the deployment-selected private transport or the existing
// authenticated service boundary. No caller credentials cross a private link.
func PostJSON(ctx context.Context, private, public *http.Client, resolve func(context.Context) (string, error), token func(context.Context) (string, error), path string, payload []byte) (*http.Response, error) {
	base, bearer, client := BaseURL, "", private
	if client == nil {
		client = public
		endpoint, err := resolve(ctx)
		if err != nil {
			return nil, errUnavailable
		}
		origin, err := discovery.ParseHTTPOrigin(endpoint)
		if err != nil {
			return nil, errUnavailable
		}
		base = origin.String()
		bearer, err = token(ctx)
		if err != nil || bearer == "" {
			return nil, ErrServiceIdentity
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(payload))
	if err != nil {
		return nil, errUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return client.Do(req)
}

var ErrServiceIdentity = errors.New("workspace service identity unavailable")
