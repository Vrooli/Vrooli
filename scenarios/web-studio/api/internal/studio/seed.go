package studio

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

//go:embed seed.json
var seedManifestJSON []byte

type seedManifest struct {
	Projects []Project  `json:"projects"`
	Works    []seedWork `json:"works"`
}

type seedWork struct {
	Title         string          `json:"title"`
	Target        string          `json:"target"`
	ProjectID     string          `json:"projectId"`
	Artifact      string          `json:"artifact"`
	Scope         string          `json:"scope"`
	Label         string          `json:"label"`
	Notes         string          `json:"notes"`
	Path          string          `json:"path"`
	Entry         string          `json:"entry"`
	Concept       json.RawMessage `json:"concept"`
	ExtraVersions []seedVersion   `json:"extraVersions"`
}

type seedVersion struct {
	Label string `json:"label"`
	Notes string `json:"notes"`
	Path  string `json:"path"`
	Entry string `json:"entry"`
}

func repoRootFromCwd() string {
	if r := strings.TrimSpace(os.Getenv("WEB_STUDIO_REPO_ROOT")); r != "" {
		return r
	}
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "scenarios", "web-studio", ".vrooli", "service.json")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if home, err := os.UserHomeDir(); err == nil {
		cand := filepath.Join(home, "Vrooli")
		if _, err := os.Stat(filepath.Join(cand, "scenarios", "web-studio")); err == nil {
			return cand
		}
	}
	return "."
}

func expandSeedPath(p string, repo rootPaths) string {
	p = strings.ReplaceAll(p, "{{repo}}", repo.Repo)
	p = strings.ReplaceAll(p, "{{home}}", repo.Home)
	return p
}

type rootPaths struct{ Repo, Home string }

func (s *Studio) SeedIfEmpty(ctx context.Context) (map[string]any, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM works`).Scan(&count); err != nil {
		return nil, err
	}
	if count > 0 {
		return map[string]any{"skipped": "store already has works"}, nil
	}
	return s.Seed(ctx)
}

// Seed registers real design assets already in this workspace under projects so
// the studio is immediately queryable and reviewable. It is idempotent by work title.
func (s *Studio) Seed(ctx context.Context) (map[string]any, error) {
	ctx = context.WithValue(ctx, suppressNotifications{}, true)
	var m seedManifest
	if err := json.Unmarshal(seedManifestJSON, &m); err != nil {
		return nil, fmt.Errorf("seed manifest: %w", err)
	}
	home, _ := os.UserHomeDir()
	roots := rootPaths{Repo: repoRootFromCwd(), Home: home}
	for _, p := range m.Projects {
		if err := s.EnsureProject(ctx, p.ID, p.Name, p.Description); err != nil {
			return nil, err
		}
	}
	// existing works by title
	existing := map[string]string{}
	rows, err := s.db.QueryContext(ctx, `SELECT id,title FROM works`)
	if err == nil {
		for rows.Next() {
			var id, title string
			if rows.Scan(&id, &title) == nil {
				existing[title] = id
			}
		}
		rows.Close()
	}
	opened := []map[string]any{}
	skipped := []map[string]any{}
	for _, item := range m.Works {
		if id, ok := existing[item.Title]; ok {
			skipped = append(skipped, map[string]any{"title": item.Title, "reason": "exists", "workId": id})
			// ensure extra versions exist for idempotent partial seed recovery
			if err := s.seedExtraVersions(ctx, id, item, roots); err != nil {
				skipped = append(skipped, map[string]any{"title": item.Title, "reason": err.Error()})
			}
			continue
		}
		path := expandSeedPath(item.Path, roots)
		if _, err := os.Stat(path); err != nil {
			skipped = append(skipped, map[string]any{"title": item.Title, "reason": "source missing", "path": path})
			continue
		}
		formatKey, formatLabel := "html", "HTML"
		if item.Artifact == "image" {
			formatKey, formatLabel = "image", "Images"
		} else if item.Artifact == "component" {
			formatLabel = "HTML component"
		}
		scopeKey := item.Scope
		if scopeKey == "" {
			scopeKey = "page"
		}
		work, err := s.CreateWork(ctx, CreateWorkInput{
			ProjectID: item.ProjectID, Title: item.Title, Target: item.Target,
			FormatKey: formatKey, FormatLabel: formatLabel, ScopeKey: scopeKey, PrimaryLabel: item.Label, Concept: item.Concept,
		})
		if err != nil {
			skipped = append(skipped, map[string]any{"title": item.Title, "reason": err.Error()})
			continue
		}
		v, err := s.AddVersion(ctx, AddVersionInput{WorkID: work.ID, Path: path, Entry: item.Entry, Label: item.Label, Notes: item.Notes, Author: "seed"})
		if err != nil {
			skipped = append(skipped, map[string]any{"title": item.Title, "reason": err.Error()})
			continue
		}
		if err := s.seedExtraVersions(ctx, work.ID, item, roots); err != nil {
			skipped = append(skipped, map[string]any{"title": item.Title, "extra": err.Error()})
		}
		opened = append(opened, map[string]any{"workId": work.ID, "title": item.Title, "version": v.Label, "sourceHash": v.SourceHash})
		existing[item.Title] = work.ID
	}
	s.notifySeedSummary(ctx, len(opened))
	return map[string]any{"opened": opened, "skipped": skipped, "projects": len(m.Projects)}, nil
}

func (s *Studio) seedExtraVersions(ctx context.Context, workID string, item seedWork, roots rootPaths) error {
	for _, ev := range item.ExtraVersions {
		var count int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM versions WHERE work_id=? AND label=?`, workID, ev.Label).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		p := expandSeedPath(ev.Path, roots)
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("extra version %s source missing: %s", ev.Label, p)
		}
		if _, err := s.AddVersion(ctx, AddVersionInput{WorkID: workID, Path: p, Entry: ev.Entry, Label: ev.Label, Notes: ev.Notes, Author: "seed"}); err != nil {
			return err
		}
	}
	return nil
}
