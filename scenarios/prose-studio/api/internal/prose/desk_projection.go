package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Runs can finish out of order. A durable per-run checkpoint also picks up
// late completions below the high-water mark on the next reconciliation.
func (s *Studio) projectLegacy(ctx context.Context) error {
	var high int64
	if err := s.service.db.QueryRowContext(ctx, "SELECT coalesce(max(rowid),0) FROM studio_runs").Scan(&high); err != nil {
		return err
	}
	for {
		n, err := s.projectBatch(ctx, high)
		if err != nil {
			return err
		}
		if n < 64 {
			return s.projectSections(ctx)
		}
	}
}

func (s *Studio) projectBatch(ctx context.Context, high int64) (int, error) {
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	batch, err := pendingRuns(ctx, tx, high)
	if err != nil {
		return 0, err
	}
	for _, r := range batch {
		if !r.Request.Preview && !r.Request.Showcase {
			if err = projectRun(ctx, tx, r); err != nil {
				return 0, err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO desk_projected(owner,run_id) VALUES(?,?)`, deskOwner, r.ID); err != nil {
			return 0, err
		}
	}
	return len(batch), tx.Commit()
}

func pendingRuns(ctx context.Context, tx *sql.Tx, high int64) ([]Run, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,created,payload FROM studio_runs r
 WHERE r.rowid<=? AND status='done'
 AND NOT EXISTS(SELECT 1 FROM desk_projected d WHERE d.owner=? AND d.run_id=r.id)
 AND NOT EXISTS(SELECT 1 FROM desk_requests q WHERE q.run_id=r.id)
 ORDER BY created,id LIMIT 64`, high, deskOwner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var batch []Run
	for rows.Next() {
		var id, created string
		var data []byte
		var r Run
		if err = rows.Scan(&id, &created, &data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, &r); err != nil {
			return nil, fmt.Errorf("cannot read writing run %s: %w", id, err)
		}
		r.ID, r.CreatedAt = id, created
		batch = append(batch, r)
	}
	return batch, rows.Err()
}

func projectedTitle(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	if line == "" {
		return "Untitled"
	}
	runes := []rune(line)
	if len(runes) > 90 {
		return string(runes[:90]) + "…"
	}
	return line
}

// Corrupt ancestry must never join unrelated manuscripts. Preserve the
// visible draft as unfiled and keep the diagnostic free of private text.
func ancestorIDs(ctx context.Context, tx *sql.Tx, r Run) ([]string, error) {
	parent := r.Request.RevisionOf
	seen := map[string]bool{r.ID: true}
	var ancestry []string
	for next := parent; next != ""; {
		reason := ""
		if seen[next] {
			reason = "cycle"
		} else {
			seen[next] = true
			ancestry = append(ancestry, next)
			err := tx.QueryRowContext(ctx, `SELECT coalesce(payload->>'$.request.revisionOf','') FROM studio_runs WHERE id=? AND status='done'`, next).Scan(&next)
			if errors.Is(err, sql.ErrNoRows) {
				reason = "missing ancestor"
			} else if err != nil {
				return nil, err
			}
		}
		if reason != "" {
			_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO desk_projection_issues(owner,run_id,reason) VALUES(?,?,?)`, deskOwner, r.ID, reason)
			return nil, err
		}
	}
	return ancestry, nil
}

func deskAncestor(ctx context.Context, tx *sql.Tx, r Run) (string, error) {
	ancestry, err := ancestorIDs(ctx, tx, r)
	if err != nil || len(ancestry) == 0 {
		return "", err
	}
	// Restores can import children before their parents, or give
	// multiple writes identical timestamps. Map the oldest eligible parent
	// first, even when it falls outside this batch's creation-time window.
	for i := len(ancestry) - 1; i >= 0; i-- {
		var data []byte
		var created string
		err := tx.QueryRowContext(ctx, `SELECT created,payload FROM studio_runs r WHERE id=?
 AND NOT EXISTS (SELECT 1 FROM desk_projected d WHERE d.owner=? AND d.run_id=r.id)
 AND NOT EXISTS (SELECT 1 FROM desk_requests q WHERE q.run_id=r.id)`, ancestry[i], deskOwner).Scan(&created, &data)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return "", err
		}
		var ancestor Run
		if err = json.Unmarshal(data, &ancestor); err != nil {
			return "", err
		}
		if ancestor.Request.Preview || ancestor.Request.Showcase {
			continue
		}
		ancestor.ID, ancestor.CreatedAt = ancestry[i], created
		if err = projectLinkedRun(ctx, tx, ancestor, ancestor.Request.RevisionOf); err != nil {
			return "", err
		}
	}
	return ancestry[0], nil
}

func projectRun(ctx context.Context, tx *sql.Tx, r Run) error {
	parent, err := deskAncestor(ctx, tx, r)
	if err != nil {
		return err
	}
	return projectLinkedRun(ctx, tx, r, parent)
}

func projectLinkedRun(ctx context.Context, tx *sql.Tx, r Run, parent string) error {
	for i, text := range r.Drafts {
		var known bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM desk_origins WHERE owner=? AND kind='run' AND source_id=? AND part=?)`, deskOwner, r.ID, i+1).Scan(&known); err != nil {
			return err
		}
		if known {
			continue
		}
		title := projectedTitle(text)
		format := r.Request.Situation
		if format == "" {
			format = "article"
		}
		draft := DeskNewPiece{Title: title, Text: text, RunID: r.ID, Version: i + 1, Format: format, Brief: r.Request.Message, Situation: r.Request.Situation, Voice: r.Request.Voice}
		project, pos, err := runDestination(ctx, tx, parent, max(1, r.Request.Version), draft, r.CreatedAt)
		if err != nil {
			return err
		}
		if _, err := insertDeskPiece(ctx, tx, project, draft, pos, r.CreatedAt); err != nil {
			return err
		}
	}
	return nil
}

func runDestination(ctx context.Context, tx *sql.Tx, parent string, version int, draft DeskNewPiece, created string) (string, int, error) {
	var project string
	pos := 0
	if parent != "" {
		err := tx.QueryRowContext(ctx, `SELECT p.project_id FROM desk_origins o JOIN desk_pieces p ON p.owner=o.owner AND p.id=o.piece_id WHERE o.owner=? AND o.kind='run' AND o.source_id=? AND o.part=?`, deskOwner, parent, version).Scan(&project)
		if errors.Is(err, sql.ErrNoRows) {
			// Accepted editorial proposals remain private, yet classic
			// follow-up runs still belong with the selected piece.
			err = tx.QueryRowContext(ctx, `SELECT p.project_id FROM desk_requests q JOIN desk_pieces p ON p.owner=q.owner AND p.id=q.piece_id WHERE q.owner=? AND q.run_id=? AND q.status='applied' AND q.payload->>'$.version'=?`, deskOwner, parent, version).Scan(&project)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", 0, err
		}
	}
	if project == "" {
		id, err := createDeskProject(ctx, tx, DeskNewProject{Title: draft.Title, Format: draft.Format}, created, true)
		return id, 0, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM desk_pieces WHERE owner=? AND project_id=?`, deskOwner, project).Scan(&pos); err != nil {
		return "", 0, err
	}
	_, err := tx.ExecContext(ctx, `UPDATE desk_projects SET updated_at=max(updated_at,?),generation=generation+1 WHERE owner=? AND id=?`, created, deskOwner, project)
	return project, pos, err
}

type pendingSection struct{ doc, title, id, candidate, intent, text string }

func pendingSections(ctx context.Context, tx *sql.Tx) ([]pendingSection, error) {
	rows, err := tx.QueryContext(ctx, `SELECT d.id,coalesce(d.payload->>'$.title',''),s.id,c.id,coalesce(s.payload->>'$.intent',''),c.payload->>'$.text'
 FROM prose_sections s JOIN prose_documents d ON d.id=s.document_id
 JOIN prose_candidates c ON c.id=s.payload->>'$.committed_candidate_id'
 WHERE NOT EXISTS(SELECT 1 FROM desk_origins o WHERE o.owner=? AND o.kind='section' AND o.source_id=s.id AND o.part=c.id)
 ORDER BY d.id,s.payload->>'$.position',s.id`, deskOwner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pending []pendingSection
	for rows.Next() {
		var sec pendingSection
		if err = rows.Scan(&sec.doc, &sec.title, &sec.id, &sec.candidate, &sec.intent, &sec.text); err != nil {
			return nil, err
		}
		pending = append(pending, sec)
	}
	return pending, rows.Err()
}

// Each committed candidate identifies one immutable section snapshot. Later
// document edits leave any writing already in progress on the desk intact.
func (s *Studio) projectSections(ctx context.Context) error {
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	pending, err := pendingSections(ctx, tx)
	if err != nil {
		return err
	}
	for _, sec := range pending {
		if err := sec.project(ctx, tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (sec pendingSection) project(ctx context.Context, tx *sql.Tx) error {
	var project string
	err := tx.QueryRowContext(ctx, `SELECT p.project_id FROM desk_pieces p JOIN desk_origins o ON p.id=o.piece_id AND o.owner=p.owner JOIN prose_sections s ON s.id=o.source_id WHERE o.kind='section' AND o.owner=? AND s.document_id=? LIMIT 1`, deskOwner, sec.doc).Scan(&project)
	now := deskNow()
	if errors.Is(err, sql.ErrNoRows) {
		project, err = createDeskProject(ctx, tx, DeskNewProject{Title: projectedTitle(sec.title), Format: "book"}, now, false)
	}
	if err != nil {
		return err
	}
	if err = sec.snapshot(ctx, tx, project, now); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE desk_projects SET updated_at=?,generation=generation+1 WHERE owner=? AND id=?`, now, deskOwner, project)
	return err
}

func (sec pendingSection) snapshot(ctx context.Context, tx *sql.Tx, project, now string) error {
	var piece DeskPiece
	err := tx.QueryRowContext(ctx, `SELECT p.id,p.head_id FROM desk_pieces p JOIN desk_origins o ON o.owner=p.owner AND o.piece_id=p.id WHERE o.owner=? AND o.kind='section' AND o.source_id=? LIMIT 1`, deskOwner, sec.id).Scan(&piece.ID, &piece.HeadID)
	initial := errors.Is(err, sql.ErrNoRows)
	if initial {
		var pos int
		if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM desk_pieces WHERE owner=? AND project_id=?`, deskOwner, project).Scan(&pos); err != nil {
			return err
		}
		piece, err = insertDeskPiece(ctx, tx, project, DeskNewPiece{Title: projectedTitle(sec.intent), Format: "book", Text: sec.text}, pos, now)
	} else if err == nil {
		piece.Title, piece.Text, piece.Format, piece.UpdatedAt = projectedTitle(sec.intent), sec.text, "book", now
		err = writeDeskVersion(ctx, tx, &piece, "Updated document section", "document", "")
	}
	if err != nil {
		return err
	}
	if initial {
		err = bindTarget(ctx, tx, piece.ID, DeskTarget{Kind: "section", SourceID: sec.id, DocumentID: sec.doc, BaseID: sec.candidate, Digest: bodyDigest(sec.text)})
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO desk_origins(owner,kind,source_id,part,piece_id) VALUES(?,'section',?,?,?)`, deskOwner, sec.id, sec.candidate, piece.ID)
	}
	return err
}
