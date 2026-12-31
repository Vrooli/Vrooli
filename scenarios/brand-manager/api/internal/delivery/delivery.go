// Package delivery projects one approved flat design onto a scenario.
// All editable and presentation-only state stays in the workspace.
package delivery

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"brand-manager/internal/catalog"
	"brand-manager/internal/workspace"
	repo "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/brandlock"
)

const service = ".vrooli/service.json"
const index = "ui/index.html"
const manifest = public + "site.webmanifest"

type request struct {
	Scenario, Brand, Name, Description, Icon, Dark string
	Version                                        int
	Preview, Detach                                bool
}

type receipt struct {
	Scenario string   `json:"scenario"`
	Brand    string   `json:"brand"`
	Version  int      `json:"version"`
	Files    []string `json:"files"`
}

func Register(mux *http.ServeMux) {
	var mu sync.Mutex
	mux.HandleFunc("POST /api/v1/delivery", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var q request
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20))
		if err := d.Decode(&q); err != nil || d.Decode(new(any)) != io.EOF {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "expected one delivery request"})
			return
		}
		mu.Lock()
		defer mu.Unlock()
		result, err := deliver(q)
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		json.NewEncoder(w).Encode(result)
	})
}

func deliver(q request) (*receipt, error) {
	if !repo.IsScenarioSlug(q.Scenario) || q.Brand == "" {
		return nil, errors.New("select a scenario and brand")
	}
	root, err := repo.ResolveScenarioSourceRoot("brand-manager", "")
	if err != nil {
		return nil, err
	}
	dir, err := repo.ResolveScenarioPath(root, q.Scenario)
	if err != nil {
		return nil, err
	}
	if info, e := os.Lstat(dir); e != nil || !info.IsDir() {
		return nil, errors.New("scenario directory unavailable")
	}
	if err := q.resolveApproval(); err != nil {
		return nil, err
	}
	return apply(dir, q)
}

func (q *request) resolveApproval() error {
	if q.Detach {
		return nil
	}
	if q.Version < 1 {
		return errors.New("choose an approved version")
	}
	if q.Preview && q.Icon != "" {
		return nil
	}
	data, err := workspace.Approved(q.Brand, q.Version)
	if err != nil {
		return fmt.Errorf("read approved version: %w", err)
	}
	return q.useApproved(data)
}

func (q *request) useApproved(data []byte) error {
	var v struct{ Name, Line, ApprovedIcon, ApprovedDark string }
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if v.ApprovedIcon != "" {
		q.Icon, q.Dark = v.ApprovedIcon, v.ApprovedDark
	}
	if v.Name != "" {
		q.Name = v.Name
	}
	if v.Line != "" {
		q.Description = v.Line
	}
	return nil
}

func apply(dir string, q request) (*receipt, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := root.ReadFile(service)
	if err != nil {
		return nil, err
	}
	files, err := plan(root, raw, q)
	if err != nil {
		return nil, err
	}
	names := installOrder(files)
	if !q.Preview {
		if err = commit(root, names, files, raw); err != nil {
			return nil, err
		}
	}
	return &receipt{q.Scenario, q.Brand, q.Version, names}, nil
}

func installOrder(files map[string][]byte) []string {
	names := make([]string, 0, len(files))
	for k := range files {
		if k != brandlock.Path {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	names = append(names, brandlock.Path)
	return names
}

func plan(root *os.Root, raw []byte, q request) (map[string][]byte, error) {
	config, previous, err := readService(raw)
	if err != nil {
		return nil, err
	}
	if q.Detach {
		if !previous.matches(q) {
			return nil, errors.New("this brand is not linked to that scenario")
		}
		clean, err := editField(raw, "branding", nil)
		if err != nil {
			return nil, err
		}
		return map[string][]byte{service: clean, brandlock.Path: nil}, nil
	}
	if strings.TrimSpace(q.Name) == "" {
		return nil, errors.New("the approved brand needs a name")
	}
	if q.Description == "" {
		q.Description = q.Name
	}
	files, err := webFiles(root, q)
	if err != nil {
		return nil, err
	}
	files[service], err = updateService(raw, config, previous.Targets, q)
	if err != nil {
		return nil, err
	}
	return files, nil
}

// Old installations can reference a legacy ID or a slug derived from the name.
func (previous binding) matches(q request) bool {
	if previous.Brand == q.Brand {
		return true
	}
	snapshot, err := workspace.Approved(q.Brand, 0)
	var v struct {
		LegacyID, Name string
		Apps           []string
	}
	if err != nil || json.Unmarshal(snapshot, &v) != nil || v.LegacyID == "" || previous.Version != 0 || !slices.Contains(v.Apps, q.Scenario) {
		return false
	}
	slug := strings.ToLower(strings.Join(strings.Fields(v.Name), "-"))
	return previous.Brand == "" || previous.Brand == v.LegacyID || previous.Brand == slug
}

func webFiles(root *os.Root, q request) (map[string][]byte, error) {
	files, err := render(q.Icon, q.Dark)
	if err != nil {
		return nil, err
	}
	if files[manifest], err = webManifest(root, q); err != nil {
		return nil, err
	}
	// The page and service declarations are shared with other tools. Hash only
	// files owned by delivery, so unrelated UI edits never invalidate the lock.
	release := brandlock.New(q.Brand, q.Version, files)
	if release.Blocking, err = blocking(q.Scenario); err != nil {
		return nil, err
	}
	files[brandlock.Path], err = pretty(release)
	if err != nil {
		return nil, err
	}
	page, err := root.ReadFile(index)
	if err != nil {
		return nil, err
	}
	files[index], err = head(page, q.Name, q.Description)
	if err != nil {
		return nil, err
	}
	return files, nil
}

func blocking(scenario string) (bool, error) {
	p, err := catalog.LoadPolicy()
	return p.Blocks(scenario, "ver"), err
}

func pretty(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	return append(b, '\n'), err
}

func webManifest(root *os.Root, q request) ([]byte, error) {
	data, err := root.ReadFile(manifest)
	doc := map[string]any{"display": "standalone", "start_url": "../", "scope": "../"}
	if err == nil {
		if err = json.Unmarshal(data, &doc); err != nil || doc == nil {
			return nil, errors.New("invalid site.webmanifest")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for key, value := range map[string]string{"start_url": "../", "display": "standalone", "theme_color": "#181e2a", "background_color": "#181e2a"} {
		if text, _ := doc[key].(string); strings.TrimSpace(text) == "" {
			doc[key] = value
		}
	}
	doc["name"], doc["short_name"], doc["description"] = q.Name, q.Name, q.Description
	doc["icons"] = []map[string]string{
		{"src": "icon-192.png", "sizes": "192x192", "type": "image/png"},
		{"src": "icon-512.png", "sizes": "512x512", "type": "image/png"},
		{"src": "maskable-icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
	}
	doc["_brand"] = map[string]any{"slug": q.Brand, "version": q.Version}
	return pretty(doc)
}
