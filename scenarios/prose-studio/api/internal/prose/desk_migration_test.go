package prose

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func deskTableExists(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name=?)", name).Scan(&exists))
	return exists
}

func storeTextDigests(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, spec := range []string{"desk_pieces:id,text", "desk_versions:id,text", "prose_candidates:id,payload", "studio_runs:id,payload"} {
		table, columns, _ := strings.Cut(spec, ":")
		if !deskTableExists(t, db, table) {
			continue
		}
		rows, err := db.Query("SELECT " + columns + " FROM " + table + " ORDER BY id")
		require.NoError(t, err)
		h := sha256.New()
		enc := json.NewEncoder(h)
		count := 0
		for rows.Next() {
			var id, value string
			require.NoError(t, rows.Scan(&id, &value))
			require.NoError(t, enc.Encode([]string{id, value}))
			count++
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		out[table] = fmt.Sprintf("%d:%x", count, h.Sum(nil))
	}
	return out
}

type deskOriginText struct{ piece, text, source string }

func checkDeskContentWithEdits(t *testing.T, db *sql.DB, allowEdits bool) {
	t.Helper()
	rows, err := db.Query(`SELECT o.kind,p.id,p.text,CASE o.kind WHEN 'run' THEN json_extract(r.payload,'$.drafts['||(CAST(o.part AS INT)-1)||']') ELSE c.payload->>'$.text' END
 FROM desk_origins o JOIN desk_pieces p ON p.owner=o.owner AND p.id=o.piece_id
 LEFT JOIN studio_runs r ON o.source_id=r.id LEFT JOIN prose_candidates c ON o.part=c.id
 WHERE o.kind IN ('run','section')`)
	require.NoError(t, err)
	var origins []deskOriginText
	counts := map[string]int{}
	edited := 0
	for rows.Next() {
		var kind, id, text, source string
		require.NoError(t, rows.Scan(&kind, &id, &text, &source))
		if !allowEdits {
			require.Equal(t, sha256.Sum256([]byte(source)), sha256.Sum256([]byte(text)))
		}
		if source != text {
			edited++
		}
		origins = append(origins, deskOriginText{id, text, source})
		counts[kind]++
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	versions := map[string]map[string]bool{}
	vrows, err := db.Query(`SELECT v.piece_id,v.text,v.parent_id,v.label FROM desk_versions v WHERE v.owner=?
 AND EXISTS(SELECT 1 FROM desk_origins o WHERE o.owner=v.owner AND o.piece_id=v.piece_id AND o.kind IN ('run','section'))`, deskOwner)
	require.NoError(t, err)
	for vrows.Next() {
		var piece, text, parent, label string
		require.NoError(t, vrows.Scan(&piece, &text, &parent, &label))
		if versions[piece] == nil {
			versions[piece] = map[string]bool{}
		}
		versions[piece][text] = true
	}
	require.NoError(t, vrows.Err())
	require.NoError(t, vrows.Close())
	for _, item := range origins {
		if allowEdits && item.text != item.source {
			require.True(t, versions[item.piece][item.source], "edited piece %s lost its classic source in version history", item.piece)
		}
	}
	initials, err := db.Query(`SELECT v.piece_id,v.text FROM desk_versions v WHERE v.owner=? AND v.parent_id='' AND v.label='First draft'
 AND EXISTS(SELECT 1 FROM desk_origins o WHERE o.owner=v.owner AND o.piece_id=v.piece_id AND o.kind IN ('run','section'))`, deskOwner)
	require.NoError(t, err)
	for initials.Next() {
		var piece, text string
		require.NoError(t, initials.Scan(&piece, &text))
		matched := slices.ContainsFunc(origins, func(o deskOriginText) bool { return o.piece == piece && o.source == text })
		require.True(t, matched, "initial version of %s must match an unchanged classic source", piece)
	}
	require.NoError(t, initials.Err())
	require.NoError(t, initials.Close())
	var broken int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM desk_pieces p WHERE EXISTS(SELECT 1 FROM desk_origins o WHERE o.owner=p.owner AND o.piece_id=p.id AND o.kind IN ('run','section'))
 AND NOT EXISTS(SELECT 1 FROM desk_versions v WHERE v.owner=p.owner AND v.piece_id=p.id AND v.id=p.head_id)`).Scan(&broken))
	require.Zero(t, broken)
	t.Logf("verified source digests %v (%d edited pieces with retained source versions)", counts, edited)
}

func rehearseDeskBackup(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	dest := filepath.Join(t.TempDir(), "rehearsal.db")
	require.NoError(t, os.WriteFile(dest, data, 0600))
	db, err := sql.Open("sqlite", dest)
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	preDesk := !deskTableExists(t, db, "desk_schema")
	baseline := storeFingerprints(t, db)
	textsBefore := storeTextDigests(t, db)
	require.NoError(t, EnsureSchema(db))
	s := NewStudio(New(db))
	require.NoError(t, s.projectLegacy(context.Background()))
	require.NoError(t, EnsureSchema(db))
	require.NoError(t, s.projectLegacy(context.Background()))
	checkDeskContentWithEdits(t, db, !preDesk)
	var count, expected int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM desk_origins WHERE kind='run'").Scan(&count))
	require.NoError(t, db.QueryRow(`SELECT coalesce(sum(json_array_length(payload,'$.drafts')),0) FROM studio_runs WHERE status='done' AND coalesce(payload->>'$.request.preview',0)=0 AND coalesce(payload->>'$.request.showcase',0)=0 AND NOT EXISTS (SELECT 1 FROM desk_requests WHERE run_id=studio_runs.id)`).Scan(&expected))
	require.Equal(t, expected, count)
	timeDeskSummaries(t, s)
	var integrity string
	require.NoError(t, db.QueryRow("PRAGMA integrity_check").Scan(&integrity))
	require.Equal(t, "ok", integrity)
	require.Equal(t, textsBefore, storeTextDigests(t, db))
	after := storeFingerprints(t, db)
	for name, digest := range baseline {
		require.Equal(t, digest, after[name], name)
		t.Logf("Verified %s rows for %s", strings.SplitN(digest, ":", 2)[0], name)
	}
	require.NoError(t, db.QueryRow("SELECT count(*) FROM desk_origins WHERE kind='section'").Scan(&count))
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM prose_sections s JOIN prose_documents d ON d.id=s.document_id JOIN prose_candidates c ON c.id=s.payload->>'$.committed_candidate_id'`).Scan(&expected))
	if preDesk {
		require.Equal(t, expected, count)
	} else {
		require.GreaterOrEqual(t, count, expected)
	}
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM prose_sections s JOIN prose_documents d ON d.id=s.document_id JOIN prose_candidates c ON c.id=s.payload->>'$.committed_candidate_id' JOIN desk_origins o ON o.owner=? AND o.kind='section' AND o.source_id=s.id AND o.part=c.id`, deskOwner).Scan(&count))
	require.Equal(t, expected, count)
	var orphan int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM desk_origins o LEFT JOIN prose_sections s ON s.id=o.source_id LEFT JOIN prose_candidates c ON c.id=o.part WHERE o.kind='section' AND (s.id IS NULL OR c.id IS NULL)`).Scan(&orphan))
	require.Zero(t, orphan)
	t.Log("All pre-existing owner records, text digests and classic sources preserved")
}

func TestDeskMigrationEditedProjection(t *testing.T) {
	ctx := context.Background()
	base := strings.Replace(schemaSQL, deskSchema, "", 1)
	openLegacy := func(t *testing.T, path string) *sql.DB {
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		for _, stmt := range strings.Split(base, ";") {
			if strings.TrimSpace(stmt) != "" {
				_, err = db.Exec(stmt)
				require.NoError(t, err)
			}
		}
		return db
	}
	stage := filepath.Join(t.TempDir(), "post-desk.db")
	db := openLegacy(t, stage)
	s := NewStudio(New(db))
	r, err := s.Submit(ctx, Brief{Draft: "Original classic source", LocalOnly: true}, true)
	require.NoError(t, err)
	_, err = s.Run(ctx, r.ID)
	require.NoError(t, err)
	showcase, err := s.Submit(ctx, Brief{Draft: "Archived example", Situation: "email", Showcase: true}, true)
	require.NoError(t, err)
	done, err := s.Run(ctx, showcase.ID)
	require.NoError(t, err)
	require.NotEmpty(t, done.Drafts)
	require.NoError(t, s.SetShowcaseArchived(ctx, []string{showcase.ID}, true))
	_, err = db.Exec(`INSERT INTO prose_documents VALUES('doc','{"title":"Book"}');
 INSERT INTO prose_sections VALUES('sec','doc','{"position":1,"intent":"Opening","committed_candidate_id":"cand"}');
 INSERT INTO prose_candidates VALUES('cand',NULL,'{"text":"Committed section source"}');`)
	require.NoError(t, err)
	require.NoError(t, EnsureSchema(db))
	require.NoError(t, s.projectLegacy(ctx))
	var id string
	require.NoError(t, db.QueryRow("SELECT piece_id FROM desk_origins WHERE source_id=?", r.ID).Scan(&id))
	edited := "Writer edit retained"
	_, err = s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 1, Input: &DeskEdit{Text: &edited}})
	require.NoError(t, err)
	second := "Second revision"
	_, err = s.DeskWrite(ctx, DeskMutation{ID: id, Generation: 2, Input: &DeskEdit{Text: &second}})
	require.NoError(t, err)
	var project string
	require.NoError(t, db.QueryRow("SELECT project_id FROM desk_pieces WHERE id=?", id).Scan(&project))
	archived := true
	_, err = s.DeskWrite(ctx, DeskMutation{ID: project, Generation: 1, Input: &DeskProjectChange{Archived: &archived}})
	require.NoError(t, err)
	require.NoError(t, s.projectLegacy(ctx))
	require.NoError(t, db.Close())
	rehearseDeskBackup(t, stage)
}
