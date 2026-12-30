// Package livechanges connects Planner's private-workspace databases to the
// shared Vrooli live-change substrate. Every real workspace carries its own
// generation and revision, and only committed domain writes advance its cursor.
//
// Workspace domains are mounted behind the existing workspace resolver, so the
// handler is authenticated and dataset-scoped exactly like every other Planner
// route. Operational bookkeeping (refresh leases, delivery attempts, and async
// job state) is left untracked because background pipelines rewrite it without
// changing the user's workspace data; tracking it would wake clients in a loop.
package livechanges

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/livechange"

	"personal-planner/internal/module"
)

// Endpoints returns the shared live-change endpoint descriptors.
func Endpoints() []module.EndpointDescriptor { return livechange.Endpoints() }

// bookkeepingTables are operational tables written by background refresh,
// delivery, or job machinery rather than by domain edits. They are written on
// read paths or worker heartbeats and must not advance the dataset cursor.
var bookkeepingTables = map[string]struct{}{
	"calendar_schedule_preview_jobs": {},
	"provider_calendar_sync":         {},
	"provider_refresh_clock":         {},
	"reminder_delivery_jobs":         {},
}

// Install adds or refreshes the shared live-change triggers on a migrated
// workspace database while preserving its existing generation and revision.
func Install(ctx context.Context, db *sql.DB) error {
	tables, err := trackedTables(ctx, db)
	if err != nil {
		return err
	}
	if err := livechange.InstallSQLite(ctx, db, tables); err != nil {
		return fmt.Errorf("install workspace live changes: %w", err)
	}
	return nil
}

func trackedTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list workspace tables for live changes: %w", err)
	}
	defer rows.Close()
	tables := make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scan workspace table for live changes: %w", err)
		}
		if isInternalTable(name) {
			continue
		}
		if _, excluded := bookkeepingTables[strings.ToLower(name)]; excluded {
			continue
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list workspace tables for live changes: %w", err)
	}
	return tables, nil
}

// isInternalTable mirrors the shared package's internal-table exclusion so an
// explicit table list never names SQLite internals, migration metadata, or the
// livechange state table.
func isInternalTable(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "sqlite_") ||
		lower == "schema_migrations" ||
		strings.HasPrefix(lower, "schema_migrations_") ||
		strings.HasPrefix(lower, "livechange_")
}

// NewHandler builds the shared generated Connect live-change handler over the
// pool routed for each request's context. Planner workspace handles carry a
// primary pool; Test Genie's leased workspaces carry a pinned test pool, and
// both resolve through RoutedDB without falling back to production storage.
func NewHandler(db *database.RoutedDB) (string, http.Handler) {
	return livechange.NewHandler(func(ctx context.Context) (string, error) {
		pool, err := db.PoolForContext(ctx)
		if err != nil {
			return "", err
		}
		return livechange.SQLiteCursor(ctx, pool)
	})
}

// Module mounts the shared generated Connect route inside the workspace-
// selected handler stack, inheriting the scenario's authentication, workspace
// isolation, security headers, logging, and recovery middleware.
func Module(db *database.RoutedDB) module.Module {
	path, handler := NewHandler(db)
	return module.Module{Name: "live-changes", Endpoints: Endpoints(), Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
	}}
}
