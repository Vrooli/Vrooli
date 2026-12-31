package catalog

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	repo "github.com/vrooli/repo-contract-go"
)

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
		if _, e := os.Lstat(filepath.Join(root, ".vrooli/service.json")); os.IsNotExist(e) {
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
			a = &App{Scenario: s, Name: s, Kind: "na", Types: []string{}, Answers: map[string]Answer{}, External: slices.Contains(p.Outside, s), Unavailable: InspectionMessage(e)}
		}
		a.icon, a.tab, a.tabLight, a.tabDark = asset{}, asset{}, asset{}, asset{}
		a.page, a.service = nil, nil
		list = append(list, a)
		return nil
	})
	return list, e
}
