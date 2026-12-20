package browseraccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/cli-core/browserclient"
	"github.com/vrooli/cli-core/cliutil"
)

type brokerClient struct {
	baseURL, token, grant string
	client                *http.Client
	resolveConsole        func(context.Context) (string, error)
}

func (b *brokerClient) request(ctx context.Context, method, path string, body any) ([]byte, error) {
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.baseURL+path, payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Agent-Identity-Token", b.token)
	req.Header.Set("X-Vrooli-Browser-Grant-Receipt", b.grant)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Credentials are for this owner alone. Neither cookies nor redirects
	// from an injected transport may delegate them.
	client := *b.client
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Device Control browser broker request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// A target error can echo credentials or embed hostile instructions.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4097))
		return nil, browserinteraction.ResponseError(resp.StatusCode, body)
	}
	return browserclient.ReadResponse(resp.Body)
}

var scenarioID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,95}$`)

func screenshotTarget(ctx context.Context, raw, scenario, route string) (string, error) {
	if scenario != "" {
		if raw != "" || !scenarioID.MatchString(scenario) {
			return "", errors.New("use a single local scenario name or --url")
		}
		if route == "" {
			route = "/"
		}
		u, err := url.Parse(route)
		if err != nil || !strings.HasPrefix(route, "/") || strings.HasPrefix(route, "//") || strings.Contains(route, "\\") || u.IsAbs() || u.Host != "" {
			return "", errors.New("--path must be a local route starting with /")
		}
		result := cliutil.LookupScenarioPort(ctx, cliutil.ResolveShadowTarget(scenario), "UI_PORT", cliutil.PortCachePolicy{})
		if !result.Resolved() {
			return "", fmt.Errorf("cannot locate the running UI for %s", scenario)
		}
		port, err := strconv.ParseUint(result.Port, 10, 16)
		if err != nil || port == 0 {
			return "", errors.New("invalid scenario UI port")
		}
		u.Scheme, u.Host = "http", fmt.Sprintf("127.0.0.1:%d", port)
		return u.String(), nil
	}
	u, err := url.Parse(raw)
	if route != "" || err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("screenshot requires --url HTTP(S)_URL or --scenario NAME [--path /route]")
	}
	return u.String(), nil
}

// screenshot is scoped to a new isolated page. It never invokes the private
// archive RPC and never accepts a destination path on the owner's machine.
func (b *brokerClient) screenshot(ctx context.Context, target string, width, height int) (data []byte, err error) {
	req := map[string]any{"start_url": target, "reuse_mode": "fresh", "backend": "managed"}
	if width != 0 || height != 0 {
		if width < 240 || height < 180 || width > 4096 || height > 4096 || width*height > 8_294_400 {
			return nil, errors.New("set both width and height within 240×180 to 4096×4096 and 8,294,400 pixels")
		}
		req["viewport_width"], req["viewport_height"] = width, height
	}
	opened, err := b.request(ctx, http.MethodPost, "/browser/sessions", req)
	if err != nil {
		return nil, err
	}
	var session struct {
		ID string `json:"session_id"`
	}
	if json.Unmarshal(opened, &session) != nil || !browserinteraction.ValidSessionID(session.ID) {
		return nil, errors.New("browser owner did not return a session")
	}
	base := "/browser/sessions/" + session.ID
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
		defer cancel()
		if _, e := b.request(closeCtx, http.MethodPost, base+"/close", struct{}{}); e != nil {
			err = errors.Join(err, fmt.Errorf("release isolated session %s: %w", session.ID, e))
		}
	}()
	return b.request(ctx, http.MethodPost, base+"/observe", struct{}{})
}
