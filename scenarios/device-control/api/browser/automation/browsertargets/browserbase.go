package browsertargets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

const browserbaseAPI = "https://api.browserbase.com/v1/sessions"

// Browserbase is constructed once per explicit launch or project check. The
// credential stays private to the API, including the one release callback.
type Browserbase struct {
	project, key string
	seconds      int
	client       *http.Client
}

// DeploymentBrowserbase distinguishes a partial deployment from an absent one.
// A damaged deployment must not silently switch to a personal account.
func DeploymentBrowserbase() (*Browserbase, bool) {
	raw := os.Getenv("DEVICE_CONTROL_BROWSERBASE_MAX_SECONDS")
	project, key := os.Getenv("BROWSERBASE_PROJECT_ID"), os.Getenv("BROWSERBASE_API_KEY")
	if raw == "" && project == "" && key == "" {
		return nil, false
	}
	seconds, _ := strconv.Atoi(raw)
	return NewBrowserbase(project, key, seconds, nil), true
}

func NewBrowserbase(project, key string, seconds int, transport http.RoundTripper) *Browserbase {
	id, err := uuid.Parse(strings.TrimSpace(project))
	key = strings.TrimSpace(key)
	if err != nil || id == uuid.Nil || seconds < 60 || seconds > 3600 || key == "" || strings.ContainsAny(key, "\x00\r\n") || (os.Getenv(driver.PlaywrightDriverEnv) != "" && !driver.LocalEndpoint(os.Getenv(driver.PlaywrightDriverEnv))) {
		return nil
	}
	return &Browserbase{project: id.String(), key: key, seconds: seconds, client: &http.Client{
		Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (p *Browserbase) MaxSeconds() int { return p.seconds }

var errBrowserbase = errors.New("Browserbase session request failed")

// Test verifies only the selected project. No paid session is created.
func (p *Browserbase) Test(ctx context.Context) error {
	var project struct {
		ID string `json:"id"`
	}
	if p == nil || p.request(ctx, http.MethodGet, "https://api.browserbase.com/v1/projects/"+p.project, nil, &project) != nil || project.ID != p.project {
		return errBrowserbase
	}
	return nil
}

func (p *Browserbase) request(ctx context.Context, method, path string, params any, result any) error {
	var body []byte
	var err error
	if params != nil {
		body, err = json.Marshal(params)
	}
	if err != nil {
		return errBrowserbase
	}
	req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
	if err != nil {
		return errBrowserbase
	}
	if params != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-BB-API-Key", p.key)
	res, err := p.client.Do(req)
	if err != nil {
		return errBrowserbase
	}
	defer res.Body.Close()
	if result == nil && (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone) {
		return nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errBrowserbase
	}
	if result != nil {
		data, err := io.ReadAll(io.LimitReader(res.Body, (64<<10)+1))
		if err != nil || len(data) > 64<<10 || json.Unmarshal(data, result) != nil {
			return errBrowserbase
		}
	}
	return nil
}

func (p *Browserbase) allocate(ctx context.Context) (*allocation, error) {
	// Bound the reservation at its source even when the connection drops
	// before the local owner receives a response with a release handle.
	until := time.Now().Add(time.Duration(p.seconds) * time.Second)
	params := map[string]any{
		"projectId": p.project, "timeout": p.seconds, "keepAlive": false,
		"browserSettings": map[string]bool{"logSession": false, "recordSession": false, "solveCaptchas": false},
	}
	var result struct {
		ID  uuid.UUID `json:"id"`
		URL string    `json:"connectUrl"`
	}
	if err := p.request(ctx, http.MethodPost, browserbaseAPI, params, &result); err != nil || result.ID == uuid.Nil {
		return nil, errBrowserbase
	}
	sessionID := result.ID.String()
	a := &allocation{until: until, release: func(ctx context.Context) error {
		return p.request(ctx, http.MethodPost, browserbaseAPI+"/"+sessionID, map[string]string{"status": "REQUEST_RELEASE", "projectId": p.project}, nil)
	}}
	u, err := url.Parse(result.URL)
	if err != nil || u.Scheme != "wss" || !strings.HasSuffix(u.Hostname(), ".browserbase.com") || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return nil, errors.Join(errBrowserbase, a.close(ctx))
	}
	a.endpoint = result.URL
	return a, nil
}
