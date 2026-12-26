//go:build image_tools_upgrade

package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/boottest"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

// TestCatalogUpgrade exercises the entire schema bootstrap on a detached
// SQLite backup. No source media, model directory or live registry is mounted.
func TestCatalogUpgrade(t *testing.T) {
	src := os.Getenv("IMAGE_TOOLS_UPGRADE_SNAPSHOT")
	if !filepath.IsAbs(src) {
		t.Fatal("provide a closed, absolute SQLite backup file via IMAGE_TOOLS_UPGRADE_SNAPSHOT")
	}
	var catalog string
	counts := map[string]int{}
	inspect := func(ctx context.Context, after bool) error {
		db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(catalog)+"?mode=ro")
		if err != nil {
			return err
		}
		defer db.Close()
		var integrity string
		if err = db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil || integrity != "ok" {
			return fmt.Errorf("catalog check: %q %v", integrity, err)
		}
		for _, name := range []string{"jobs", "photo_library", "photo_asset", "prepared_photograph", "photo_recipe", "model_keep", "step_picture", "step_revision"} {
			var n int
			if err = db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE name=?", name).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				if err = db.QueryRowContext(ctx, "SELECT count(*) FROM "+name).Scan(&n); err != nil {
					return err
				}
			}
			if after && n < counts[name] {
				return fmt.Errorf("%s declined from %d to %d", name, counts[name], n)
			}
			if after {
				t.Logf("%s %d → %d", name, counts[name], n)
			}
			counts[name] = n
		}
		return nil
	}
	boottest.Run(t, boottest.Config{Service: "image-tools-api", Variant: fmt.Sprintf("upgrade%d", os.Getpid()), StartupTimeout: 90 * time.Second, Env: []string{"VROOLI_HOME=" + t.TempDir(), "VROOLI_AUTH_MODE=personal_local", "VROOLI_DATA_DIR=", "UV_OFFLINE=1"},
		PrepareStorage: func(ctx context.Context, root, namespace string) error {
			resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto, EnvGet: func(k string) string {
				if k == "VROOLI_STORAGE_ROOT" {
					return root
				}
				return ""
			}})
			if err != nil {
				return err
			}
			paths, err := resolver.Resolve(storage.Options{ScenarioID: namespace})
			if err != nil {
				return err
			}
			if rel, err := filepath.Rel(root, paths.DataDir); err != nil || !filepath.IsLocal(rel) {
				return fmt.Errorf("outside test storage")
			}
			if err = os.MkdirAll(paths.DataDir, 0700); err != nil {
				return err
			}
			catalog = filepath.Join(paths.DataDir, "image-tools.db")
			bytes, err := os.ReadFile(src)
			if err != nil {
				return err
			}
			if err = os.WriteFile(catalog, bytes, 0600); err != nil {
				return err
			}
			return inspect(ctx, false)
		},
		AfterHealthy: func(ctx context.Context, _ string) error { return inspect(ctx, true) }})
}
