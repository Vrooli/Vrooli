package builds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/storage"
)

// The global Test Genie phase settings affect every scenario indefinitely.
// Deployment pauses apply only to this app's future comprehensive runs.
var pauseKey = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,99}$`)

func (h *Handler) pauses(app string, now time.Time) (map[string]time.Time, error) {
	active := map[string]time.Time{}
	if !scenarioName.MatchString(app) {
		return nil, errors.New("invalid app")
	}
	dir := filepath.Join(h.dir, "pauses", app)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return active, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !pauseKey.MatchString(e.Name()) {
			continue
		}
		data, err := h.readRecord(filepath.Join("pauses", app, e.Name()))
		if err != nil {
			return nil, err
		}
		var expiry time.Time
		if err = json.Unmarshal(data, &expiry); err != nil {
			return nil, err
		}
		if expiry.After(now) {
			active[e.Name()] = expiry
		}
	}
	return active, nil
}

func phaseCatalog(ctx context.Context) ([]string, error) {
	base, err := discovery.ResolveScenarioURLDefault(ctx, "test-genie")
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/phases", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Test Genie phases returned %s", resp.Status)
	}
	var catalog struct{ Items []struct{ Name string } }
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&catalog); err != nil {
		return nil, err
	}
	phases := []string{}
	for _, item := range catalog.Items {
		if pauseKey.MatchString(item.Name) {
			phases = append(phases, item.Name)
		}
	}
	slices.Sort(phases)
	return phases, nil
}

func (h *Handler) phasePauses(w http.ResponseWriter, r *http.Request) {
	if h.dir == "" {
		shared.JSONError(w, "Build storage unavailable.", 503)
		return
	}
	if authz.RequireRead(r.Context()) != nil {
		shared.JSONError(w, "Deployment read access required", 403)
		return
	}
	app := mux.Vars(r)["app"]
	if !scenarioName.MatchString(app) {
		shared.JSONError(w, "Invalid app", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	phases, err := phaseCatalog(ctx)
	if err != nil || len(phases) == 0 {
		shared.JSONError(w, "Couldn’t load Test Genie phases. Check its connection and retry.", 502)
		return
	}
	now := time.Now().UTC()
	if r.Method == http.MethodPost && !h.changePause(w, r, app, phases, now) {
		return
	}
	active, err := h.pauses(app, now)
	if err != nil {
		shared.JSONError(w, "Couldn’t read deployment pauses.", 500)
		return
	}
	shared.JSONOK(w, map[string]any{"phases": phases, "active": active})
}

func (h *Handler) changePause(w http.ResponseWriter, r *http.Request, app string, phases []string, now time.Time) bool {
	if authz.RequireReleaseDecision(r.Context()) != nil {
		shared.JSONError(w, "Only a release operator can pause tests.", 403)
		return false
	}
	var change struct {
		Phase string
		Hours *int
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&change) != nil || !slices.Contains(phases, change.Phase) || change.Hours == nil || !slices.Contains([]int{0, 1, 24, 72}, *change.Hours) {
		shared.JSONError(w, "Choose a phase and duration.", 400)
		return false
	}
	data, _ := json.Marshal(now.Add(time.Duration(*change.Hours) * time.Hour))
	if storage.WriteFileAtomic(filepath.Join(h.dir, "pauses", app, change.Phase), data, 0600) != nil {
		shared.JSONError(w, "Couldn’t save this pause.", 500)
		return false
	}
	return true
}
