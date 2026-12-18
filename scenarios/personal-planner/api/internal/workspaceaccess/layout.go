package workspaceaccess

import (
	"path/filepath"

	"github.com/vrooli/api-core/storage"
)

// LegacyDatabasePath resolves the historical, variant-aware path without
// creating or opening its database.
func LegacyDatabasePath() (string, error) {
	return storage.SQLitePath(storage.SQLiteConfig{Scenario: Resource})
}

// WorkspaceDirectory locates private partitions beside the legacy database.
func WorkspaceDirectory(legacyPath string) string {
	return filepath.Join(filepath.Dir(legacyPath), "workspaces")
}
