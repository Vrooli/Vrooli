package database

import (
	"context"
	"testing"
)

func TestTranscriptStreamMigrationKeepsLegacyUsage(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	for _, statement := range []string{
		"ALTER TABLE transcript_usage DROP COLUMN first_token_ms",
		"ALTER TABLE transcript_usage DROP COLUMN streamed_ms",
		`INSERT INTO transcript_usage(file_key,line_offset,ordinal,run_id,observed_at,output_tokens) VALUES('archive',1,0,'old','2026-12-01T00:00:00Z',123)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := db.InitializeSchema(); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := NewTranscriptIndexRepository(db).TranscriptUsageForRun(ctx, "old")
	if err != nil || len(rows) != 1 || rows[0].Usage.OutputTokens != 123 || rows[0].Usage.FirstTokenMS != 0 || rows[0].Usage.StreamedMS != 0 {
		t.Fatalf("legacy usage %+v, error %v", rows, err)
	}
}
