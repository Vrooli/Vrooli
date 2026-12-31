package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"brand-manager/internal/workspace"
	"github.com/vrooli/api-core/schedule"
	repo "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/repo-contract-go/brandlock"
)

// Automatic checks never apply changes. The report is separate from workspace
// settings so a browser saving preferences cannot overwrite a newer run.
type checkReport struct {
	At       time.Time                    `json:"at"`
	Reasons  []string                     `json:"reasons"`
	Blockers int                          `json:"blockers"`
	Results  map[string]map[string]Answer `json:"results"`
	Night    string                       `json:"night,omitempty"`
}

type monitor struct {
	dir, home       string
	apps, approvals map[string]int64
	night           string
}

func startMonitor(mux *http.ServeMux, dir string) func() {
	home, err := workspace.Root()
	if err != nil {
		log.Printf("automatic brand checks unavailable: %v", err)
		return func() {}
	}
	m := &monitor{dir: dir, home: home}
	mux.HandleFunc("GET /api/v1/checks/latest", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		b, e := os.ReadFile(m.file())
		if errors.Is(e, os.ErrNotExist) {
			w.Write([]byte("{}"))
			return
		}
		if e != nil {
			http.Error(w, "Cannot load the last automatic check", 500)
			return
		}
		w.Write(b)
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		clock := schedule.System()
		ticker := clock.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			policy, err := LoadPolicy()
			if err == nil {
				err = m.tick(ctx, clock.Now(), policy)
			}
			if err != nil && ctx.Err() == nil {
				log.Printf("automatic brand checks: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C():
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (m *monitor) file() string { return filepath.Join(m.home, "last-check.json") }

func (m *monitor) tick(ctx context.Context, now time.Time, p Policy) error {
	night, nightly := m.nightlyRun(now, p)
	apps, err := m.watchApps(ctx, p)
	if err != nil {
		return err
	}
	approvals, err := m.watchApprovals(p)
	if err != nil {
		return err
	}

	var reasons []string
	if nightly {
		reasons = append(reasons, "Nightly")
	}
	if p.OnChange && m.apps != nil && !maps.Equal(apps, m.apps) {
		reasons = append(reasons, "App changed")
	}
	if m.hasNewApproval(approvals) {
		reasons = append(reasons, "Version approved")
	}
	if len(reasons) > 0 {
		if err := m.runChecks(ctx, now, p, reasons, night); err != nil {
			return err
		}
	}
	m.apps, m.approvals, m.night = apps, approvals, night
	return nil
}

func (m *monitor) nightlyRun(now time.Time, p Policy) (string, bool) {
	if m.night == "" {
		var prior checkReport
		if b, e := os.ReadFile(m.file()); e == nil && json.Unmarshal(b, &prior) == nil {
			m.night = prior.Night
		}
	}
	today := now.Format(time.DateOnly)
	if p.Nightly && now.Hour() >= 3 && today != m.night {
		return today, true
	}
	return m.night, false
}

func (m *monitor) watchApps(ctx context.Context, p Policy) (map[string]int64, error) {
	if !p.OnChange {
		return nil, nil
	}
	return appFiles(ctx, m.dir)
}

func (m *monitor) watchApprovals(p Policy) (map[string]int64, error) {
	if !p.OnApproval {
		return nil, nil
	}
	approvals := map[string]int64{}
	dirs, e := os.ReadDir(filepath.Join(m.home, "brands"))
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return nil, e
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		versions := filepath.Join(m.home, "brands", d.Name(), "versions")
		entries, e := os.ReadDir(versions)
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return nil, e
		}
		for _, v := range entries {
			if v.IsDir() {
				approvals[filepath.Join(d.Name(), v.Name())] = 1
			}
		}
	}
	return approvals, nil
}

func (m *monitor) hasNewApproval(approvals map[string]int64) bool {
	if m.approvals == nil {
		return false
	}
	for key := range approvals {
		if _, seen := m.approvals[key]; !seen {
			return true
		}
	}
	return false
}

func (m *monitor) runChecks(ctx context.Context, now time.Time, p Policy, reasons []string, night string) error {
	list, e := listApps(ctx, m.dir, p)
	if e != nil {
		return e
	}
	report := checkReport{At: now, Reasons: reasons, Night: night, Results: map[string]map[string]Answer{}}
	for _, app := range list {
		report.Results[app.Scenario] = app.Answers
		for _, a := range app.Answers {
			if a.Kind == "b" {
				report.Blockers++
				break
			}
		}
	}
	return m.save(report)
}

func (m *monitor) save(r checkReport) error {
	f, e := os.CreateTemp(m.home, ".check-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(r)
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), m.file())
}

// Sample only inputs the five questions read. Linked files are watched even
// if absent today, so repairing a broken link triggers a fresh inspection.
func appFiles(ctx context.Context, dir string) (map[string]int64, error) {
	files := map[string]int64{}
	e := eachScenario(ctx, dir, func(s, path string) error {
		root, e := os.OpenRoot(path)
		if e != nil {
			return e
		}
		defer root.Close()
		record := func(rel string) {
			if rel == "" {
				return
			}
			if info, e := root.Stat(rel); e == nil {
				files[filepath.Join(s, rel)] = info.ModTime().UnixNano()
			}
		}
		for _, rel := range []string{".vrooli/service.json", brandlock.Path, "ui/index.html"} {
			record(rel)
		}
		parsePage(root).watchLinks(record)
		var release brandlock.Release
		if json.Unmarshal(read(root, brandlock.Path), &release) == nil {
			for name := range release.Files {
				record(name)
			}
		}
		return nil
	})
	return files, e
}

func eachScenario(ctx context.Context, dir string, visit func(string, string) error) error {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return fmt.Errorf("list scenarios: %w", e)
	}
	for _, entry := range entries {
		if e := ctx.Err(); e != nil {
			return e
		}
		if !entry.IsDir() || !repo.IsScenarioSlug(entry.Name()) {
			continue
		}
		root := filepath.Join(dir, entry.Name())
		if _, e := os.Stat(filepath.Join(root, ".vrooli/service.json")); os.IsNotExist(e) {
			continue
		}
		if e := visit(entry.Name(), root); e != nil {
			return e
		}
	}
	return nil
}

func listApps(ctx context.Context, dir string, p Policy) ([]*App, error) {
	list := []*App{}
	e := eachScenario(ctx, dir, func(s, root string) error {
		a, e := Inspect(s, root, p)
		if e != nil {
			return e
		}
		a.icon, a.tab, a.page = asset{}, asset{}, nil
		list = append(list, a)
		return nil
	})
	return list, e
}

func (p *page) watchLinks(record func(string)) {
	for _, link := range p.links {
		rel := strings.ToLower(link.attrs["rel"])
		if strings.Contains(rel, "icon") || rel == "manifest" {
			record(publicPath(link.attrs["href"]))
			record(publicPath(link.attrs["data-dark-icon"]))
		}
	}
	for _, key := range []string{"og:image", "twitter:image"} {
		record(publicPath(p.content(key)))
	}
}
