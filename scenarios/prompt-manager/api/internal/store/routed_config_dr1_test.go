package store

import (
	"context"
	"strings"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

func TestDR1RoutedConfigCopiesAllConfigStores(t *testing.T) {
	roots := filerouting.New(storage.Paths{ConfigDir: t.TempDir()})
	if _, err := roots.InstallLeasedTestRoots("dr1-config", 0, false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = roots.ClearTestRoots("dr1-config") })
	ctx := database.WithTestMode(context.Background())
	want, err := roots.Pick(ctx, storage.ClassConfig)
	if err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		name string
		got  func() (string, bool, error)
	}{
		{"action", func() (string, bool, error) {
			original := NewRoutedFileActionStore(roots)
			got, err := original.forContext(ctx)
			return got.configDir, got != original && got.roots == nil && original.roots == roots, err
		}},
		{"agent", func() (string, bool, error) {
			original := NewRoutedFileAgentStore(roots)
			got, err := original.forContext(ctx)
			return got.configDir, got != original && got.roots == nil && original.roots == roots, err
		}},
		{"relation", func() (string, bool, error) {
			original := NewRoutedFileRelationStore(roots)
			got, err := original.forContext(ctx)
			return got.configDir, got != original && got.roots == nil && original.roots == roots, err
		}},
		{"topic", func() (string, bool, error) {
			original := NewRoutedFileTopicStore(roots)
			got, err := original.forContext(ctx)
			return got.configDir, got != original && got.roots == nil && original.roots == roots, err
		}},
		{"skill", func() (string, bool, error) {
			original := &FileSkillStore{roots: roots, scenarioRoots: []string{"scenario-root"}, scenarioCacheDir: "scenario-cache"}
			got, err := original.forContext(ctx)
			return got.configDir, got != original && got.roots == nil && original.roots == roots && got.scenarioRoots[0] == "scenario-root" && got.scenarioCacheDir == "scenario-cache", err
		}},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			got, cloned, err := check.got()
			if err != nil || got != want || !cloned {
				t.Fatalf("routed copy = %q, cloned=%v, err=%v; want %q with preserved store state", got, cloned, err, want)
			}
		})
	}
}

func TestDR1SeededFaultRejectsStaleConfigLease(t *testing.T) {
	roots := filerouting.New(storage.Paths{ConfigDir: t.TempDir()})
	if _, err := roots.InstallLeasedTestRoots("dr1-stale-config", 0, false); err != nil {
		t.Fatal(err)
	}
	pinned, err := roots.PinTestRoots(context.Background(), "dr1-stale-config")
	if err != nil {
		t.Fatal(err)
	}
	if err := roots.ClearTestRoots("dr1-stale-config"); err != nil {
		t.Fatal(err)
	}
	_, err = NewRoutedFileAgentStore(roots).forContext(pinned)
	if err == nil || !strings.Contains(err.Error(), "resolve routed config root") {
		t.Fatalf("stale routed config lease err = %v, want fail-closed route error", err)
	}
}
