package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/provenance"
)

// ResolveScenarioFeatureURLDefault resolves a feature for this call. Desktop
// runtimes select compatible full peers before their own installed components.
// A failed desktop feature lookup never falls back to bare scenario discovery.
func ResolveScenarioFeatureURLDefault(ctx context.Context, scenario, feature string) (string, error) {
	return DefaultResolver().ResolveScenarioFeatureURLDefault(ctx, scenario, feature)
}

func (r *Resolver) ResolveScenarioFeatureURLDefault(ctx context.Context, scenario, feature string) (string, error) {
	scenario, feature = strings.TrimSpace(scenario), strings.TrimSpace(feature)
	if scenario == "" || feature == "" {
		return "", fmt.Errorf("scenario and feature are required")
	}
	base := strings.TrimSpace(os.Getenv("VROOLI_RUNTIME_URL"))
	if base == "" {
		return r.ResolveScenarioURLDefault(ctx, scenario)
	}
	u, err := url.Parse(base)
	if err != nil || !loopbackHTTPURL(u) {
		return "", fmt.Errorf("invalid desktop runtime URL")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/features"
	query := u.Query()
	query.Set("scenario", scenario)
	query.Set("feature", feature)
	u.RawQuery = query.Encode()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, err := runtimeRequest(ctx, http.MethodGet, u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("desktop feature %s/%s unavailable (status %d)", scenario, feature, resp.StatusCode)
	}
	var selected struct {
		URL         string `json:"url"`
		Source      string `json:"source"`
		ComponentID string `json:"component_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16*1024)).Decode(&selected); err != nil {
		return "", fmt.Errorf("invalid desktop feature response")
	}
	endpoint, err := url.Parse(selected.URL)
	if err != nil || !loopbackHTTPURL(endpoint) {
		return "", fmt.Errorf("invalid desktop feature endpoint")
	}
	return strings.TrimRight(selected.URL, "/"), nil
}

func loopbackHTTPURL(u *url.URL) bool {
	if u == nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Port() == "" {
		return false
	}
	if u.Hostname() == "localhost" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

func desktopRuntimeURL() (*url.URL, error) {
	u, err := url.Parse(os.Getenv("VROOLI_RUNTIME_URL"))
	if err != nil || !loopbackHTTPURL(u) || u.RawPath != "" || u.Path != "" && u.Path != "/" || os.Getenv("VROOLI_DESKTOP_MODE") != "true" {
		return nil, fmt.Errorf("desktop runtime unavailable")
	}
	return u, nil
}

func runtimeRequest(ctx context.Context, method string, u *url.URL) (*http.Response, error) {
	return runtimeJSONRequest(ctx, method, u, nil)
}

func runtimeJSONRequest(ctx context.Context, method string, u *url.URL, body io.Reader) (*http.Response, error) {
	path := os.Getenv("VROOLI_AUTH_LOCAL_TOKEN_FILE")
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() || info.Size() > 4096 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("desktop runtime credential unavailable")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("desktop runtime credential unavailable")
	}
	identity, statErr := file.Stat()
	token, err := io.ReadAll(io.LimitReader(file, 4097))
	file.Close()
	if err != nil || statErr != nil || !os.SameFile(info, identity) || len(token) > 4096 || strings.TrimSpace(string(token)) == "" || strings.ContainsAny(strings.TrimSpace(string(token)), "\r\n\t ") {
		return nil, fmt.Errorf("desktop runtime credential unavailable")
	}
	// The lookup is this process finding where a feature lives, under the
	// runtime's own credential; the identity of an agent whose request led here
	// is not forwarded to the runtime.
	ctx = provenance.WithoutCallerIdentity(ctx)
	if u.Hostname() == "localhost" {
		// The local control listener does not need a hostname lookup.
		copyURL := *u
		copyURL.Host = net.JoinHostPort("127.0.0.1", u.Port())
		u = &copyURL
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("desktop runtime request failed: %w", err)
	}
	return resp, nil
}
