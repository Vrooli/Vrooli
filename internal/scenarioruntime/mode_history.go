package scenarioruntime

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/vrooli/vrooli/internal/sqliteutil"
)

// ModeHistory is the only projection the settings migration needs. An entry
// means the app ran here. Its value says whether it is still active.
type ModeHistory struct {
	Version int
	Apps    map[string]bool
}

// InspectModeHistory reads the columns shared by the two supported registry
// versions. It never opens a writer or treats a failed read as an empty machine.
// Ordinary registry clients still require the current schema.
func InspectModeHistory(ctx context.Context, home, path string) (ModeHistory, error) {
	if path == "" {
		var err error
		if path, err = DefaultDBPath(home); err != nil {
			return ModeHistory{}, err
		}
	}
	return sqliteutil.Inspect(ctx, path, func(tx *sql.Tx) (ModeHistory, error) { return readModeHistory(ctx, tx) })
}

func readModeHistory(ctx context.Context, db *sql.Tx) (ModeHistory, error) {
	version, err := readSchemaVersion(ctx, db)
	if err != nil {
		return ModeHistory{}, err
	}
	switch {
	case version > SchemaVersion:
		return ModeHistory{}, &SchemaCompatibilityError{DatabaseVersion: version, BinaryVersion: SchemaVersion}
	case version < int(StateFormat().MigratesFrom):
		return ModeHistory{}, outdatedRegistryError(version)
	}
	rows, err := db.QueryContext(ctx, "SELECT DISTINCT scenario, status FROM runtime_instances WHERE variant = ?", DefaultVariant)
	if err != nil {
		return ModeHistory{}, fmt.Errorf("read app history: %w", err)
	}
	defer rows.Close()
	h := ModeHistory{Version: version, Apps: map[string]bool{}}
	for rows.Next() {
		var app, status string
		if err := rows.Scan(&app, &status); err != nil {
			return ModeHistory{}, err
		}
		h.Apps[app] = h.Apps[app] || IsActiveInstanceStatus(status)
	}
	if err := rows.Err(); err != nil {
		return ModeHistory{}, err
	}
	return h, nil
}
