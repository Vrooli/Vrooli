// Package delivery projects one approved flat design onto a scenario.
// All editable and presentation-only state stays in the workspace.
package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"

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

type invalidDelivery string

func (e invalidDelivery) Error() string { return string(e) }

var errConflict = errors.New("destination changed during delivery")

func deliver(ctx context.Context, q request) (*receipt, error) {
	if !repo.IsScenarioSlug(q.Scenario) || strings.TrimSpace(q.Brand) == "" {
		return nil, invalidDelivery("Select an app and brand.")
	}
	root, err := repo.ResolveScenarioSourceRoot("brand-manager", "")
	if err != nil {
		return nil, err
	}
	dir, err := repo.ResolveScenarioPath(root, q.Scenario)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err != nil || !info.IsDir() {
		return nil, invalidDelivery("Select an available app folder.")
	}
	if err := q.resolveApproval(); err != nil {
		return nil, err
	}
	return apply(ctx, dir, q)
}

func (q *request) resolveApproval() error {
	if q.Detach {
		return nil
	}
	if q.Version < 1 {
		return invalidDelivery("Choose an approved version.")
	}
	if q.Preview && q.Icon != "" {
		return nil
	}
	data, err := workspace.Approved(q.Brand, q.Version)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
			return invalidDelivery("Choose an existing approved version.")
		}
		return err
	}
	return q.useApproved(data)
}

func (q *request) useApproved(data []byte) error {
	var v struct{ Name, Line, ApprovedIcon, ApprovedDark string }
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	// A draft may supply artwork for preview only. Never fill missing
	// approved fields from a caller's unreviewed proposal.
	if v.ApprovedIcon == "" {
		return invalidDelivery("Approve a new version with a logo before using it in an app.")
	}
	q.Icon, q.Dark, q.Name, q.Description = v.ApprovedIcon, v.ApprovedDark, v.Name, v.Line
	return nil
}

func apply(ctx context.Context, dir string, q request) (*receipt, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	source := sourceFiles{}
	raw, err := source.read(root, service)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, invalidDelivery("Add .vrooli/service.json to the app before delivery.")
	}
	if err != nil {
		return nil, err
	}
	files, err := source.plan(root, raw, q)
	if err != nil {
		return nil, err
	}
	names := installOrder(files)
	if !q.Preview {
		if err = commit(ctx, root, names, files, source); err != nil {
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

func (source sourceFiles) plan(root *os.Root, raw []byte, q request) (map[string][]byte, error) {
	config, previous, err := readService(raw)
	if err != nil {
		return nil, invalidDelivery("Repair the app’s service.json before delivery.")
	}
	if q.Detach {
		if !previous.matches(q) {
			return nil, errConflict
		}
		clean, err := editField(raw, "branding", nil)
		if err != nil {
			return nil, err
		}
		return map[string][]byte{service: clean, brandlock.Path: nil}, nil
	}
	if strings.TrimSpace(q.Name) == "" {
		return nil, invalidDelivery("Give the brand a name and approve it again.")
	}
	if q.Description == "" {
		q.Description = q.Name
	}
	files, err := source.webFiles(root, q)
	if err != nil {
		return nil, err
	}
	files[service], err = updateService(raw, config, previous.Targets, q)
	if err != nil {
		return nil, invalidDelivery("Repair the service section in the app’s service.json.")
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

func (source sourceFiles) webFiles(root *os.Root, q request) (map[string][]byte, error) {
	files, err := render(q.Icon, q.Dark)
	if err != nil {
		return nil, invalidDelivery("Choose visible square PNG artwork between 16 and 4096 pixels.")
	}
	if files[manifest], err = source.webManifest(root, q); err != nil {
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
	page, err := source.read(root, index)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, invalidDelivery("Choose an app with a ui/index.html page.")
	}
	if err != nil {
		return nil, err
	}
	files[index], err = head(page, q.Name, q.Description)
	if err != nil {
		return nil, invalidDelivery("Add a complete head element to ui/index.html.")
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

func (source sourceFiles) webManifest(root *os.Root, q request) ([]byte, error) {
	data, err := source.read(root, manifest)
	doc := map[string]any{"display": "standalone", "start_url": "../", "scope": "../"}
	if err == nil {
		if err = json.Unmarshal(data, &doc); err != nil || doc == nil {
			return nil, invalidDelivery("Repair the app’s site.webmanifest JSON before delivery.")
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
