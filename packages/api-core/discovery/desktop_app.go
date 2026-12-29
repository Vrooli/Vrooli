package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

// DesktopAppRunning asks the installed private supervisor, without launching.
func DesktopAppRunning(ctx context.Context, app string) (bool, error) {
	return desktopApp(ctx, "status", app, "")
}

// StartDesktopApp waits for the supervisor to verify, start and probe the
// requested release. Only the installer supplies a path before switching.
func StartDesktopApp(ctx context.Context, app, path string) error {
	running, err := desktopApp(ctx, "start", app, path)
	if err == nil && !running {
		return errors.New("desktop application is not ready")
	}
	return err
}

func StopDesktopApp(ctx context.Context, app string) error {
	running, err := desktopApp(ctx, "stop", app, "")
	if err == nil && running {
		return errors.New("desktop application is still running")
	}
	return err
}

func desktopApp(ctx context.Context, verb, app, path string) (bool, error) {
	if !repocontract.IsScenarioSlug(app) || path != "" && (!filepath.IsAbs(path) || filepath.Clean(path) != path) {
		return false, errors.New("invalid app name or release directory")
	}
	u, err := desktopRuntimeURL()
	if err != nil {
		return false, err
	}
	u.Path = "/apps/" + verb
	payload, err := json.Marshal(struct {
		App  string `json:"app"`
		Path string `json:"path,omitempty"`
	}{app, path})
	if err != nil {
		return false, err
	}
	limit := 90 * time.Second
	if verb == "status" {
		limit = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	resp, err := runtimeJSONRequest(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("desktop app %s failed (HTTP %d)", verb, resp.StatusCode)
	}
	var state struct {
		Running *bool `json:"running"`
		Port    *int  `json:"port"`
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &state) != nil || state.Running == nil || state.Port == nil || *state.Port < 0 || *state.Port > 65535 || *state.Running != (*state.Port > 0) {
		return false, errors.New("invalid desktop runtime app status")
	}
	return *state.Running, nil
}
