package eventlog_test

import (
	"context"
	"database/sql"
	"testing"

	"swarm-manager/internal/eventlog"
)

func TestInitSchemaResumesInterruptedEvidenceProgressMigration(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	legacyStatements := []string{
		`DROP TABLE evidence_checkpoints`,
		`DROP TABLE evidence_watermarks`,
		`CREATE TABLE evidence_checkpoints (producer_id TEXT NOT NULL, run_id TEXT NOT NULL, fact_kind TEXT NOT NULL, cursor TEXT NOT NULL, updated_at TEXT NOT NULL, PRIMARY KEY(producer_id, run_id, fact_kind))`,
		`CREATE TABLE evidence_watermarks (producer_id TEXT NOT NULL, run_id TEXT NOT NULL, fact_kind TEXT NOT NULL, coverage TEXT NOT NULL, completed_at TEXT NOT NULL, PRIMARY KEY(producer_id, run_id, fact_kind))`,
		`INSERT INTO evidence_checkpoints VALUES ('legacy-producer', 'run-checkpoint', 'review_evidence', 'cursor-19', '2026-07-30T01:02:03Z')`,
		`INSERT INTO evidence_watermarks VALUES ('legacy-producer', 'run-terminal', 'review_evidence', 'complete', '2026-07-30T04:05:06Z')`,
	}
	for _, statement := range legacyStatements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare interrupted schema: %v", err)
		}
	}

	repo := eventlog.NewSQLiteRepository(db)
	if err := repo.InitSchema(ctx); err != nil {
		t.Fatalf("resume InitSchema: %v", err)
	}

	var producer, runID, factKind, checkpointAt string
	if err := db.QueryRowContext(ctx, `SELECT producer, run_id, fact_kind, checkpoint_at FROM evidence_checkpoints`).Scan(&producer, &runID, &factKind, &checkpointAt); err != nil {
		t.Fatalf("read migrated checkpoint: %v", err)
	}
	if producer != "legacy-producer" || runID != "run-checkpoint" || factKind != "review_evidence" || checkpointAt != "2026-07-30T01:02:03Z" {
		t.Fatalf("migrated checkpoint = (%q, %q, %q, %q)", producer, runID, factKind, checkpointAt)
	}

	var terminalAt string
	if err := db.QueryRowContext(ctx, `SELECT producer, run_id, fact_kind, terminal_at FROM evidence_watermarks`).Scan(&producer, &runID, &factKind, &terminalAt); err != nil {
		t.Fatalf("read migrated watermark: %v", err)
	}
	if producer != "legacy-producer" || runID != "run-terminal" || factKind != "review_evidence" || terminalAt != "2026-07-30T04:05:06Z" {
		t.Fatalf("migrated watermark = (%q, %q, %q, %q)", producer, runID, factKind, terminalAt)
	}

	for _, table := range []string{"legacy_evidence_checkpoints_v0", "legacy_evidence_watermarks_v0"} {
		var retained string
		err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&retained)
		if err != nil && err != sql.ErrNoRows {
			t.Fatalf("check retained table %s: %v", table, err)
		}
		if err == sql.ErrNoRows {
			t.Fatalf("migration discarded legacy table %s", table)
		}
	}
}
