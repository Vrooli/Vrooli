package database

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/jmoiron/sqlx"

	"github.com/sirupsen/logrus"
)

func TestInitSchemaAddsMissingWorkflowFilePathColumn(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "legacy-bas.db")

	log := logrus.New()
	db, err := sqlx.Connect("sqlite", dbPath)
	if err != nil {
		t.Fatalf("connect sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := db.Exec(`
		CREATE TABLE workflows (
			id TEXT PRIMARY KEY,
			project_id TEXT,
			name TEXT NOT NULL,
			folder_path TEXT NOT NULL,
			version INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)
	`); err != nil {
		t.Fatalf("create legacy workflows table: %v", err)
	}

	wrapped := &DB{DB: db, log: log}
	if err := wrapped.ensureWorkflowSchemaCompatibility(context.Background()); err != nil {
		t.Fatalf("ensureWorkflowSchemaCompatibility() error = %v", err)
	}

	hasColumn, err := wrapped.columnExists(context.Background(), "workflows", "file_path")
	if err != nil {
		t.Fatalf("columnExists() error = %v", err)
	}
	if !hasColumn {
		t.Fatal("expected workflows.file_path column to be added")
	}
}

func TestInitSchemaAddsMissingExecutionCompatibilityColumns(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "legacy-executions.db")

	log := logrus.New()
	db, err := sqlx.Connect("sqlite", dbPath)
	if err != nil {
		t.Fatalf("connect sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := db.Exec(`
		CREATE TABLE executions (
			id TEXT PRIMARY KEY,
			workflow_id TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			started_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			completed_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)
	`); err != nil {
		t.Fatalf("create legacy executions table: %v", err)
	}

	wrapped := &DB{DB: db, log: log}
	if err := wrapped.ensureExecutionSchemaCompatibility(context.Background()); err != nil {
		t.Fatalf("ensureExecutionSchemaCompatibility() error = %v", err)
	}

	for _, columnName := range []string{"error_message", "result_path", "resumed_from_id", "adhoc_project_id", "observed_steps", "failed_steps", "selector_attempts", "failed_selectors"} {
		hasColumn, err := wrapped.columnExists(context.Background(), "executions", columnName)
		if err != nil {
			t.Fatalf("columnExists(%q) error = %v", columnName, err)
		}
		if !hasColumn {
			t.Fatalf("expected executions.%s column to be added", columnName)
		}
	}
}
