package prose

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDeskInterruptedProjection(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	for i := range 501 {
		r := Run{ID: fmt.Sprintf("run-%03d", i), Status: "done", CreatedAt: "2026-01-01", Drafts: []string{fmt.Sprintf("Same title\nUnique %d 🦋", i), "Same title\nSecond alternative"}}
		if i == 1 {
			r.Request.RevisionOf = "run-002"
		}
		if i == 2 {
			r.Request.RevisionOf = "run-001"
		}
		if i == 0 {
			r.Request.RevisionOf = "orphan"
		}
		require.NoError(t, s.persist(ctx, r))
	}
	for _, b := range []Brief{{Preview: true}, {Showcase: true}} {
		require.NoError(t, s.persist(ctx, Run{ID: deskID(), Request: b, Status: "done", Drafts: []string{"excluded"}}))
	}
	n, err := s.projectBatch(ctx, 503)
	require.NoError(t, err)
	require.Equal(t, 64, n)
	require.NoError(t, s.persist(ctx, Run{ID: "late", CreatedAt: "2025-10-10", Status: "done", Drafts: []string{"Late"}}))
	require.NoError(t, EnsureSchema(service.db))
	require.NoError(t, s.projectLegacy(ctx))
	require.NoError(t, s.projectLegacy(ctx))
	var count int
	require.NoError(t, service.db.QueryRow("SELECT count(*) FROM desk_origins").Scan(&count))
	require.Equal(t, 1003, count)
	require.NoError(t, service.db.QueryRow("SELECT count(*) FROM desk_projection_issues WHERE reason='cycle'").Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, service.db.QueryRow("SELECT count(*) FROM desk_projection_issues WHERE reason='missing ancestor'").Scan(&count))
	require.Equal(t, 1, count)
	checkDeskContent(t, service.db)
	var id string
	require.NoError(t, service.db.QueryRow("SELECT id FROM desk_pieces LIMIT 1").Scan(&id))
	_, err = service.db.Exec("UPDATE desk_pieces SET owner='other' WHERE id=?", id)
	require.NoError(t, err)
	_, err = s.DeskRead(ctx, "studio_piece", id, nil)
	require.ErrorIs(t, err, sql.ErrNoRows)
	_, err = s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 1, Input: &DeskSnapshot{Label: "must fail"}})
	require.ErrorIs(t, err, sql.ErrNoRows)
	timeDeskSummaries(t, s)
}

func timeDeskSummaries(t *testing.T, s *Studio) {
	t.Helper()
	times := []time.Duration{}
	for range 25 {
		start := time.Now()
		page, err := s.DeskRead(t.Context(), "studio_projects", "", url.Values{"status": {"review"}, "limit": {"24"}})
		require.NoError(t, err)
		_, err = json.Marshal(page)
		require.NoError(t, err)
		times = append(times, time.Since(start))
	}
	slices.Sort(times)
	t.Logf("Filtered summaries with JSON encoding, n=25 p95=%v", times[23])
}

func checkDeskContent(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT o.kind,p.text,CASE o.kind WHEN 'run' THEN json_extract(r.payload,'$.drafts['||(CAST(o.part AS INT)-1)||']') ELSE c.payload->>'$.text' END
 FROM desk_origins o JOIN desk_pieces p ON p.owner=o.owner AND p.id=o.piece_id
 LEFT JOIN studio_runs r ON o.source_id=r.id LEFT JOIN prose_candidates c ON o.part=c.id
 WHERE o.kind IN ('run','section')`)
	require.NoError(t, err)
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var kind, text, source string
		require.NoError(t, rows.Scan(&kind, &text, &source))
		require.Equal(t, sha256.Sum256([]byte(source)), sha256.Sum256([]byte(text)))
		counts[kind]++
	}
	require.NoError(t, rows.Err())
	t.Logf("verified source digests %v", counts)
}

// Rehearse only against an isolated temporary copy of a consistent backup.
func TestDeskMigrationBackup(t *testing.T) {
	path := os.Getenv("PROSE_MIGRATION_BACKUP")
	if path == "" {
		t.Skip("set PROSE_MIGRATION_BACKUP to a SQLite backup to rehearse migration")
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	dest := filepath.Join(t.TempDir(), "rehearsal.db")
	require.NoError(t, os.WriteFile(dest, data, 0600))
	db, err := sql.Open("sqlite", dest)
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	baseline := storeFingerprints(t, db)
	require.NoError(t, EnsureSchema(db))
	s := NewStudio(New(db))
	require.NoError(t, s.projectLegacy(context.Background()))
	require.NoError(t, EnsureSchema(db))
	require.NoError(t, s.projectLegacy(context.Background()))
	checkDeskContent(t, db)
	var count, expected int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM desk_origins WHERE kind='run'").Scan(&count))
	require.NoError(t, db.QueryRow(`SELECT coalesce(sum(json_array_length(payload,'$.drafts')),0) FROM studio_runs WHERE status='done' AND coalesce(payload->>'$.request.preview',0)=0 AND coalesce(payload->>'$.request.showcase',0)=0 AND NOT EXISTS (SELECT 1 FROM desk_requests WHERE run_id=studio_runs.id)`).Scan(&expected))
	require.Equal(t, expected, count)
	timeDeskSummaries(t, s)
	var integrity string
	require.NoError(t, db.QueryRow("PRAGMA integrity_check").Scan(&integrity))
	require.Equal(t, "ok", integrity)
	after := storeFingerprints(t, db)
	for name, digest := range baseline {
		require.Equal(t, digest, after[name], name)
		t.Logf("Verified %s rows for %s", strings.SplitN(digest, ":", 2)[0], name)
	}
	require.NoError(t, db.QueryRow("SELECT count(*) FROM desk_origins WHERE kind='section'").Scan(&count))
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM prose_sections s JOIN prose_documents d ON d.id=s.document_id JOIN prose_candidates c ON c.id=s.payload->>'$.committed_candidate_id'`).Scan(&expected))
	require.Equal(t, expected, count)
	t.Log("All pre-existing owner records preserved")

}

func TestDeskDocumentRecommitPreservesWorkingText(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	_, err := service.db.Exec(`
 INSERT INTO prose_documents VALUES('book','{"title":"Ordered work"}');
 INSERT INTO prose_sections VALUES('a','book','{"position":1,"intent":"Opening","committed_candidate_id":"first"}');
 INSERT INTO prose_candidates VALUES('first',NULL,'{"text":"Original"}'),('second',NULL,'{"text":"New source"}');`)
	require.NoError(t, err)
	require.NoError(t, s.projectLegacy(ctx))
	var id string
	require.NoError(t, service.db.QueryRow("SELECT id FROM desk_pieces").Scan(&id))
	edited := "Writer edits"
	_, err = s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 1, Input: &DeskEdit{Text: &edited}})
	require.NoError(t, err)
	_, err = service.db.Exec(`UPDATE prose_sections SET payload=json_set(payload,'$.committed_candidate_id','second')`)
	require.NoError(t, err)
	require.NoError(t, s.projectLegacy(ctx))
	require.NoError(t, s.projectLegacy(ctx))
	v, err := s.DeskRead(ctx, "studio_piece", id, nil)
	require.NoError(t, err)
	require.Equal(t, edited, v.(DeskPiece).Text)
	var count int
	require.NoError(t, service.db.QueryRow("SELECT count(*) FROM desk_pieces").Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, service.db.QueryRow("SELECT count(*) FROM desk_versions WHERE piece_id=? AND text='New source'", id).Scan(&count))
	require.Equal(t, 1, count)
}

func TestDeskConcurrentAutosave(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	created, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{Title: "Notebook", Pieces: []DeskNewPiece{{Title: "Draft"}}}})
	require.NoError(t, err)
	id := created.(DeskProject).Pieces[0].ID
	type attempt struct {
		m   DeskMutation
		v   any
		err error
	}
	done := make(chan attempt, 2)
	for _, text := range []string{"First tab", "Second tab"} {
		go func() {
			m := DeskMutation{ID: id, Key: deskID(), Generation: 1, Input: &DeskEdit{Text: &text}}
			v, err := s.DeskWrite(ctx, m)
			done <- attempt{m, v, err}
		}()
	}
	winner, loser := <-done, <-done
	if winner.err != nil {
		winner, loser = loser, winner
	}
	require.NoError(t, winner.err)
	require.ErrorIs(t, loser.err, ErrDeskStale)
	require.Equal(t, winner.v, loser.v)
	replay, err := s.DeskWrite(ctx, winner.m)
	require.NoError(t, err)
	require.Equal(t, winner.v, replay)
	var receipt string
	require.NoError(t, service.db.QueryRow("SELECT result FROM desk_operations").Scan(&receipt))
	require.NotContains(t, receipt, winner.v.(DeskPiece).Text)
}

func TestDeskSharedNoteCountsOnce(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	v, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{Title: "Notebook", Pieces: []DeskNewPiece{{Title: "First"}, {Title: "Next"}}}})
	require.NoError(t, err)
	project := v.(DeskProject)
	a, b := project.Pieces[0], project.Pieces[1]
	_, err = s.DeskWrite(ctx, DeskMutation{ID: a.ID, Generation: 1, Input: &DeskAnnotation{Text: "Verify both dates", PeerID: b.ID}})
	require.NoError(t, err)
	v, err = s.DeskRead(ctx, "studio_project", project.ID, nil)
	require.NoError(t, err)
	project = v.(DeskProject)
	require.Equal(t, 1, project.OpenNotes)
	for _, piece := range project.Pieces {
		require.Equal(t, 1, piece.OpenNotes)
	}
	v, err = s.DeskRead(ctx, "studio_piece", b.ID, nil)
	require.NoError(t, err)
	peer := v.(DeskPiece)
	resolve := true
	_, err = s.DeskWrite(ctx, DeskMutation{ID: b.ID, Generation: peer.Generation, NoteID: peer.Notes[0].ID, Input: &DeskResolution{Resolved: &resolve, Reason: "Both confirmed"}})
	require.NoError(t, err)
	v, err = s.DeskRead(ctx, "studio_project", project.ID, nil)
	require.NoError(t, err)
	require.Zero(t, v.(DeskProject).OpenNotes)
}

func TestDeskNewLinkedRuns(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	parent := Run{ID: "z-original", CreatedAt: "2026-02-10", Status: "done", Drafts: []string{"First option", "Second option"}}
	child := Run{ID: "a-revision", CreatedAt: parent.CreatedAt, Status: "done", Request: Brief{RevisionOf: parent.ID, Version: 2}, Drafts: []string{"Rewritten"}}
	require.NoError(t, s.persist(ctx, child))
	require.NoError(t, s.persist(ctx, parent))
	require.NoError(t, s.projectLegacy(ctx))
	follow, err := s.Submit(ctx, Brief{RevisionOf: child.ID, Version: 1, Draft: "Newer manual revision"}, true)
	require.NoError(t, err)
	require.NoError(t, s.projectLegacy(ctx))
	require.NoError(t, s.projectLegacy(ctx))
	v, err := s.DeskRead(ctx, "studio_projects", "", url.Values{"runId": {follow.ID}})
	require.NoError(t, err)
	page := v.(DeskPage)
	require.Equal(t, 1, page.Total)
	pieces := page.Projects[0].Pieces
	require.Len(t, pieces, 3)
	require.Equal(t, 2, pieces[0].Version)
	require.Equal(t, parent.ID, pieces[0].RunID)
	require.Equal(t, child.ID, pieces[1].RunID)
	require.Equal(t, follow.ID, pieces[2].RunID)
	require.Equal(t, pieces[2].ID, page.Projects[0].MatchedPieceID)
	checkDeskContent(t, service.db)
}

func TestSharedDecisionRequiresCurrentPeerAtCommit(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	ctx := t.Context()
	result, err := s.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{Title: "Family chronology", Pieces: []DeskNewPiece{{Title: "Spring"}, {Title: "Winter"}}}})
	require.NoError(t, err)
	project := result.(DeskProject)
	left, right := project.Pieces[0], project.Pieces[1]
	version := 0
	note := &DeskAnnotation{Text: "Different ages", PeerID: right.ID, PeerGeneration: &version}
	save := DeskMutation{ID: left.ID, Generation: 1, Input: note}
	_, err = s.DeskWrite(ctx, save)
	require.ErrorIs(t, err, ErrDeskStale)
	version = 1
	saved, err := s.DeskWrite(ctx, save)
	require.NoError(t, err)
	notes := saved.(DeskPiece).Notes
	require.Len(t, notes, 1)
	version = 2
	edited := "I was eleven."
	_, err = s.DeskWrite(ctx, DeskMutation{ID: right.ID, Generation: 2, Input: &DeskEdit{Text: &edited}})
	require.NoError(t, err)
	resolve := true
	decision := DeskMutation{ID: left.ID, Generation: 2, NoteID: notes[0].ID, Input: &DeskResolution{Resolved: &resolve, Reason: "Different winters", PeerGeneration: &version}}
	_, err = s.DeskWrite(ctx, decision)
	require.ErrorIs(t, err, ErrDeskStale)
	row, err := s.DeskRead(ctx, "studio_piece", left.ID, nil)
	require.NoError(t, err)
	require.False(t, row.(DeskPiece).Notes[0].Resolved)
	require.Empty(t, row.(DeskPiece).Notes[0].Reason)
	version = 3
	result, err = s.DeskWrite(ctx, decision)
	require.NoError(t, err)
	require.True(t, result.(DeskPiece).Notes[0].Resolved)
}
