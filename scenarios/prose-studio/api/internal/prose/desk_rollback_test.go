package prose

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Reopen a private copy only. Never let the runner, a model or a live
// scenario start against these files. The backup path itself is read-only.
func isolatedStore(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	var integrity string
	require.NoError(t, db.QueryRow("PRAGMA integrity_check").Scan(&integrity))
	require.Equal(t, "ok", integrity)
	return db
}

func copyStore(t *testing.T, source, dest string) {
	t.Helper()
	data, err := os.ReadFile(source)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(dest, data, 0600))
}

// The same procedure runs against synthetic data on every test run. The
// integration run additionally consumes an online backup and its real sources.
func TestDeskRollback(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	stage := filepath.Join(dir, "stage.db")
	if src := os.Getenv("PROSE_MIGRATION_BACKUP"); src != "" {
		copyStore(t, src, stage)
	}
	db := isolatedStore(t, stage)
	require.NoError(t, EnsureSchema(db))
	s := NewStudio(New(db))
	require.NoError(t, s.projectLegacy(ctx))
	project, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{Title: "Rollback fixture", Pieces: []DeskNewPiece{
		{Title: "Original", Text: "Tomato season.", Source: "Private source", Brief: "A letter"},
		{Title: "Empty"},
		{Title: "Cut", Text: "A cut passage."},
	}}})
	require.NoError(t, err)
	j := project.(DeskProject)
	a, b := j.Pieces[0], j.Pieces[2]
	reviewed := true
	_, err = s.DeskWrite(ctx, DeskMutation{ID: a.ID, Generation: 1, Input: &DeskEdit{Reviewed: &reviewed}})
	require.NoError(t, err)
	noted, err := s.DeskWrite(ctx, DeskMutation{ID: a.ID, Generation: 2, Input: &DeskAnnotation{Text: "Private note"}})
	require.NoError(t, err)
	require.True(t, noted.(DeskPiece).Reviewed)
	require.Equal(t, "open", noted.(DeskPiece).Status)
	text := "After migration.\r\n\r\nÉté 🦋.  "
	_, err = s.DeskWrite(ctx, DeskMutation{ID: a.ID, Generation: 3, Input: &DeskEdit{Text: &text}})
	require.NoError(t, err)
	_, err = s.DeskWrite(ctx, DeskMutation{ID: b.ID, Generation: 1, Input: &DeskEdit{Cut: &reviewed}})
	require.NoError(t, err)
	_, err = s.DeskWrite(ctx, DeskMutation{ID: j.ID, Generation: 1, Input: &DeskProjectChange{Archived: &reviewed}})
	require.NoError(t, err)
	require.NoError(t, s.projectLegacy(ctx))
	before := storeFingerprints(t, db)
	// Closing the last connection checkpoints this isolated staging database.
	require.NoError(t, db.Close())
	backup := filepath.Join(dir, "checkpoint.db")
	copyStore(t, stage, backup)
	replay := isolatedStore(t, stage)
	require.Equal(t, before, storeFingerprints(t, replay))
	classic := NewStudio(New(replay))
	replayWorkingCopies(t, classic)
	after := storeFingerprints(t, replay)
	require.NotEqual(t, before["studio_runs"], after["studio_runs"])
	for table, digest := range before {
		if table != "studio_runs" {
			require.Equal(t, digest, after[table], table)
		}
	}
	require.NoError(t, replay.Close())
	// Restore into a new directory, leaving the rollback branch available.
	restored := filepath.Join(dir, "restored.db")
	copyStore(t, backup, restored)
	db = isolatedStore(t, restored)
	require.Equal(t, before, storeFingerprints(t, db))
	require.NoError(t, EnsureSchema(db))
	s = NewStudio(New(db))
	require.NoError(t, s.projectLegacy(ctx))
	require.Equal(t, before, storeFingerprints(t, db))
	current, err := s.DeskRead(ctx, "studio_piece", a.ID, nil)
	require.NoError(t, err)
	p := current.(DeskPiece)
	require.Equal(t, text, p.Text)
	require.Equal(t, "Private source", p.Source)
	require.Equal(t, "Private note", p.Notes[0].Text)
	require.Equal(t, "changed", p.Status)
	require.False(t, p.Reviewed)
	t.Logf("Restored %d tables from the checkpoint. All logical row hashes match after reopening and reconciling.", len(before))
}

func storeFingerprints(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	require.NoError(t, err)
	var tables []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		tables = append(tables, name)
	}
	require.NoError(t, rows.Err())
	out := map[string]string{}
	for _, name := range tables {
		q := "SELECT * FROM \"" + strings.ReplaceAll(name, "\"", "\"\"") + "\" ORDER BY rowid"
		rows, err = db.Query(q)
		require.NoError(t, err)
		cols, err := rows.Columns()
		require.NoError(t, err)
		values := make([]any, len(cols))
		refs := make([]any, len(cols))
		for i := range refs {
			refs[i] = &values[i]
		}
		h := sha256.New()
		enc := json.NewEncoder(h)
		require.NoError(t, enc.Encode(cols))
		count := 0
		for rows.Next() {
			require.NoError(t, rows.Scan(refs...))
			require.NoError(t, enc.Encode(values))
			count++
		}
		require.NoError(t, rows.Err())
		out[name] = fmt.Sprintf("%d:%x", count, h.Sum(nil))
	}
	return out
}

func replayWorkingCopies(t *testing.T, s *Studio) {
	t.Helper()
	ctx := t.Context()
	rows, err := s.service.db.Query("SELECT id,text FROM desk_pieces WHERE owner=? ORDER BY id", deskOwner)
	require.NoError(t, err)
	var drafts []string
	empty := 0
	for rows.Next() {
		var id, text string
		require.NoError(t, rows.Scan(&id, &text))
		if strings.TrimSpace(text) == "" {
			empty++
			continue
		}
		drafts = append(drafts, text)
	}
	require.NoError(t, rows.Err())
	for _, text := range drafts {
		r, err := s.Submit(ctx, Brief{Draft: text, LocalOnly: true}, true)
		require.NoError(t, err)
		classic, err := s.Run(ctx, r.ID)
		require.NoError(t, err)
		require.Len(t, classic.Drafts, 1)
		require.Equal(t, sha256.Sum256([]byte(text)), sha256.Sum256([]byte(classic.Drafts[0])))
		require.Empty(t, classic.Sources)
		require.Empty(t, classic.Request.Context)
	}
	t.Logf("Verified %d clean working copies through classic manual save and read. %d empty pieces remain in the checkpoint.", len(drafts), empty)
}
