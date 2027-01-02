package prose

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// DeskMutation associates a conditional write and its replay receipt in
// one SQLite transaction. A retried request is checked before its old ETag.
type DeskMutation struct {
	ID, NoteID, Key string
	Generation      int
	Input           any
}

func (s *Studio) DeskWrite(ctx context.Context, m DeskMutation) (any, error) {
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	digest, err := m.digest()
	if err != nil {
		return nil, err
	}
	if m.Key != "" {
		replay, err := m.replay(ctx, tx, digest)
		if err != nil || replay != nil {
			return replay, err
		}
	}
	result, err := s.mutateDesk(ctx, tx, m)
	if err != nil {
		return decorateDeskResult(result), err
	}
	if m.Key != "" {
		if err = m.record(ctx, tx, digest, result); err != nil {
			return nil, err
		}
	}
	return decorateDeskResult(result), tx.Commit()
}

func (m DeskMutation) digest() (string, error) {
	blob, err := json.Marshal(m)
	if err != nil {
		return "", err
	}

	if len(m.Key) > 200 || strings.TrimSpace(m.Key) != m.Key {
		return "", errors.New("provide an Idempotency-Key of 1–200 characters")
	}
	return fmt.Sprintf("%T:%x", m.Input, sha256.Sum256(blob)), nil
}

func (m DeskMutation) replay(ctx context.Context, tx *sql.Tx, digest string) (any, error) {
	var prev string
	var result []byte
	err := tx.QueryRowContext(ctx, `SELECT digest,result FROM desk_operations WHERE owner=? AND key=?`, deskOwner, m.Key).Scan(&prev, &result)
	if err == nil {
		if prev != digest {
			return nil, ErrDeskKey
		}
		// Autosave receipts omit the working manuscript. Its exact text
		// is already authenticated by the payload digest above.
		if m.returnsPiece() {
			var saved DeskPiece
			if err = json.Unmarshal(result, &saved); err != nil {
				return nil, err
			}
			if edit, ok := m.Input.(*DeskEdit); ok && edit.Text != nil {
				saved.Text = *edit.Text
			}
			return decorateDeskResult(saved), nil
		}
		return json.RawMessage(result), nil
	}

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return nil, err
}

func (m DeskMutation) returnsPiece() bool {
	switch m.Input.(type) {
	case *DeskEdit, *DeskNewPiece, *DeskSnapshot, *DeskRestore, *DeskAnnotation, *DeskResolution:
		return true
	}
	return false
}

func decorateDeskResult(result any) any {
	if p, ok := result.(DeskPiece); ok {
		p.CurrentChecks = currentDeskAuthorChecks(p)
		return p
	}
	return result
}

func (m DeskMutation) record(ctx context.Context, tx *sql.Tx, digest string, result any) error {
	receipt := result
	if edit, ok := m.Input.(*DeskEdit); ok && edit.Text != nil {
		saved := result.(DeskPiece)
		saved.Text = ""
		receipt = saved
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO desk_operations(owner,key,digest,result,created_at) VALUES(?,?,?,?,?)`, deskOwner, m.Key, digest, string(data), deskNow()); err != nil {
		return err
	}

	return nil
}

func (s *Studio) mutateDesk(ctx context.Context, tx *sql.Tx, m DeskMutation) (any, error) {
	switch v := m.Input.(type) {
	case *DeskIntake:
		return saveIntake(ctx, tx, m.Generation, v)
	case *DeskNewProject:
		return s.startDeskProject(ctx, tx, v)
	case *DeskProjectChange, *DeskNewPiece:
		return s.updateDeskProject(ctx, tx, m)
	default:
		return m.updatePiece(ctx, tx)
	}
}

func saveIntake(ctx context.Context, tx *sql.Tx, generation int, v *DeskIntake) (any, error) {
	current, err := deskIntake(ctx, tx)
	if err != nil {
		return nil, err
	}
	if generation != current.Generation {
		return current, ErrDeskStale
	}
	saved := *v
	saved.Generation = current.Generation + 1
	if len(v.Draft) == 0 {
		return nil, errors.New("provide a draft or null")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO desk_intake(owner,generation,draft) VALUES(?,?,?) ON CONFLICT(owner) DO UPDATE SET generation=excluded.generation,draft=excluded.draft`, deskOwner, saved.Generation, string(saved.Draft))
	return saved, err
}

func (s *Studio) startDeskProject(ctx context.Context, tx *sql.Tx, v *DeskNewProject) (any, error) {
	id, err := createDeskProject(ctx, tx, *v, deskNow(), false)
	if err != nil {
		return nil, err
	}

	if err = s.appendDeskPieces(ctx, tx, DeskProject{ID: id, Format: v.Format}, v.Pieces); err != nil {
		return nil, err
	}
	return deskProject(ctx, tx, id)
}

func (s *Studio) appendDeskPieces(ctx context.Context, tx *sql.Tx, project DeskProject, pieces []DeskNewPiece) error {
	for i, p := range pieces {
		if p.Format == "" {
			p.Format = project.Format
		}
		if _, err := s.addDeskPiece(ctx, tx, project.ID, p, len(project.Pieces)+i); err != nil {
			return err
		}
	}

	return nil
}

func (s *Studio) updateDeskProject(ctx context.Context, tx *sql.Tx, m DeskMutation) (any, error) {
	project, err := deskProject(ctx, tx, m.ID)
	if err != nil {
		return nil, err
	}
	if project.Generation != m.Generation {
		return project, ErrDeskStale
	}
	if piece, ok := m.Input.(*DeskNewPiece); ok {
		input := *piece
		if input.Format == "" {
			input.Format = project.Format
		}
		p, err := s.addDeskPiece(ctx, tx, m.ID, input, len(project.Pieces))
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE desk_projects SET generation=generation+1,updated_at=?,unfiled=0 WHERE owner=? AND id=?`, deskNow(), deskOwner, m.ID)
		return p, err
	}

	change := m.Input.(*DeskProjectChange)
	if err = s.appendDeskPieces(ctx, tx, project, change.Pieces); err != nil {
		return nil, err
	}
	return changeDeskProject(ctx, tx, project, change)
}

func (m DeskMutation) updatePiece(ctx context.Context, tx *sql.Tx) (any, error) {
	p, err := deskPiece(ctx, tx, m.ID)
	if err != nil {
		return nil, err
	}
	if p.Generation != m.Generation {
		return p, ErrDeskStale
	}
	p.UpdatedAt = deskNow()
	switch v := m.Input.(type) {
	case *DeskEdit:
		return editDeskPiece(ctx, tx, p, v)
	case *DeskSnapshot:
		return nameDeskVersion(ctx, tx, p, v)
	case *DeskRestore:
		return restoreDeskVersion(ctx, tx, p, v)
	case *DeskAnnotation:
		return addAnnotation(ctx, tx, p, v)
	case *DeskResolution:
		return resolveAnnotation(ctx, tx, p, m.NoteID, v)
	default:
		return nil, errors.New("unknown desk operation")
	}
}

func nameDeskVersion(ctx context.Context, tx *sql.Tx, p DeskPiece, v *DeskSnapshot) (any, error) {
	if strings.TrimSpace(v.Label) == "" {
		return nil, errors.New("name this version")
	}
	if err := writeDeskVersion(ctx, tx, &p, v.Label, "writer", ""); err != nil {
		return nil, err
	}
	return persistDeskPiece(ctx, tx, p, false)
}

func restoreDeskVersion(ctx context.Context, tx *sql.Tx, p DeskPiece, v *DeskRestore) (any, error) {
	if err := snapshotDirty(ctx, tx, &p, "Before restore"); err != nil {
		return nil, err
	}
	err := tx.QueryRowContext(ctx, `SELECT title,format,text,run_id,version,brief,voice,situation,source FROM desk_versions WHERE owner=? AND piece_id=? AND id=?`, deskOwner, p.ID, v.RevisionID).Scan(&p.Title, &p.Format, &p.Text, &p.RunID, &p.Version, &p.Brief, &p.Voice, &p.Situation, &p.Source)
	if err != nil {
		return nil, err
	}
	return saveDeskRevision(ctx, tx, p, "Restored version", "writer", v.RevisionID)
}

func editDeskPiece(ctx context.Context, tx *sql.Tx, p DeskPiece, v *DeskEdit) (DeskPiece, error) {
	session, err := editSession(ctx, tx, &p, v.Session)
	if err != nil {
		return p, err
	}
	changed := p.applyEdits(v)
	if strings.TrimSpace(p.Title) == "" {
		return p, errors.New("a title is required")
	}
	if v.Reviewed != nil {
		rid := ""
		if *v.Reviewed {
			if err := writeDeskVersion(ctx, tx, &p, "Final read", "writer", ""); err != nil {
				return p, err
			}
			rid = p.HeadID
		}
		if _, err := tx.ExecContext(ctx, `UPDATE desk_pieces SET reviewed_id=?,reviewed_generation=? WHERE owner=? AND id=?`, rid, p.Generation+1, deskOwner, p.ID); err != nil {
			return p, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desk_pieces SET session=?,review_note=? WHERE owner=? AND id=?`, session, p.ReviewNote, deskOwner, p.ID); err != nil {
		return p, err
	}
	return persistDeskPiece(ctx, tx, p, changed)
}

func editSession(ctx context.Context, tx *sql.Tx, p *DeskPiece, next string) (string, error) {
	var session string
	if err := tx.QueryRowContext(ctx, `SELECT session FROM desk_pieces WHERE owner=? AND id=?`, deskOwner, p.ID).Scan(&session); err != nil {
		return "", err
	}
	if session != next && next != "" {
		if err := snapshotDirty(ctx, tx, p, "Before editing"); err != nil {
			return "", err
		}
		session = next
	}

	return session, nil
}

func (p *DeskPiece) applyEdits(v *DeskEdit) bool {
	changed := false
	for dst, src := range map[*string]*string{&p.Title: v.Title, &p.Format: v.Format, &p.Text: v.Text, &p.Source: v.Source, &p.Brief: v.Brief, &p.Voice: v.Voice, &p.Situation: v.Situation} {
		if src != nil && *dst != *src {
			*dst = *src
			changed = true
		}
	}
	if v.Cut != nil {
		p.Cut = *v.Cut
	}
	if v.ReviewNote != nil {
		p.ReviewNote = *v.ReviewNote
	}

	return changed
}

func createDeskProject(ctx context.Context, tx *sql.Tx, v DeskNewProject, now string, unfiled bool) (string, error) {
	if strings.TrimSpace(v.Title) == "" {
		return "", errors.New("a project title is required")
	}
	if v.Format == "" {
		v.Format = "article"
	}
	if v.Artwork == "" {
		v.Artwork = v.Format
	}
	id := deskID()
	_, err := tx.ExecContext(ctx, `INSERT INTO desk_projects(owner,id,title,format,artwork,updated_at,unfiled) VALUES(?,?,?,?,?,?,?)`, deskOwner, id, v.Title, v.Format, v.Artwork, now, unfiled)
	return id, err
}

func changeDeskProject(ctx context.Context, tx *sql.Tx, p DeskProject, v *DeskProjectChange) (DeskProject, error) {
	if v.Title != nil {
		p.Title = *v.Title
	}
	if strings.TrimSpace(p.Title) == "" {
		return p, errors.New("a project title is required")
	}
	if v.Format != nil {
		p.Format = *v.Format
	}
	if v.Artwork != nil {
		p.Artwork = *v.Artwork
	}
	if v.Pinned != nil {
		p.Pinned = *v.Pinned
	}
	if v.Archived != nil {
		p.Archived = *v.Archived
	}
	if len(v.Pieces) > 0 {
		p.Unfiled = false
	}

	if err := reorderDesk(ctx, tx, p, v.Order); err != nil {
		return p, err
	}
	_, err := tx.ExecContext(ctx, `UPDATE desk_projects SET title=?,artwork=?,format=?,pinned=?,archived=?,unfiled=?,generation=generation+1,updated_at=? WHERE owner=? AND id=?`, p.Title, p.Artwork, p.Format, p.Pinned, p.Archived, p.Unfiled, deskNow(), deskOwner, p.ID)
	if err != nil {
		return p, err
	}
	return deskProject(ctx, tx, p.ID)
}

func reorderDesk(ctx context.Context, tx *sql.Tx, p DeskProject, order []string) error {
	if order == nil {
		return nil
	}
	bad := errors.New("include each piece in this project exactly once")
	if len(order) != len(p.Pieces) {
		return bad
	}
	ids := map[string]bool{}
	for _, piece := range p.Pieces {
		ids[piece.ID] = true
	}
	for i, id := range order {
		if !ids[id] {
			return bad
		}
		delete(ids, id)
		if _, err := tx.ExecContext(ctx, `UPDATE desk_pieces SET position=? WHERE owner=? AND project_id=? AND id=?`, i, deskOwner, p.ID, id); err != nil {
			return err
		}
	}

	return nil
}

func (s *Studio) addDeskPiece(ctx context.Context, tx *sql.Tx, project string, v DeskNewPiece, pos int) (DeskPiece, error) {
	if strings.TrimSpace(v.Title) == "" {
		return DeskPiece{}, errors.New("a piece title is required")
	}
	if v.RunID != "" {
		if err := v.loadRun(ctx, tx); err != nil {
			return DeskPiece{}, err
		}
	} else if strings.TrimSpace(v.Text) != "" && v.Voice == "" && v.Situation == "" {
		if err := s.storeManualDraft(ctx, tx, &v); err != nil {
			return DeskPiece{}, err
		}
	}
	p, err := insertDeskPiece(ctx, tx, project, v, pos, deskNow())
	if err != nil {
		return p, err
	}
	return deskPiece(ctx, tx, p.ID)
}

func (v *DeskNewPiece) loadRun(ctx context.Context, tx *sql.Tx) error {
	var data []byte
	if err := tx.QueryRowContext(ctx, `SELECT payload FROM studio_runs WHERE id=? AND status='done' AND NOT EXISTS(SELECT 1 FROM desk_requests WHERE run_id=studio_runs.id)`, v.RunID).Scan(&data); err != nil {
		return err
	}
	var r Run
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	if v.Version == 0 {
		v.Version = 1
	}
	if v.Version < 1 || v.Version > len(r.Drafts) || r.Request.Showcase || r.Request.Preview {
		return errors.New("choose a saved draft")
	}
	v.Text = r.Drafts[v.Version-1]
	v.Brief, v.Voice, v.Situation = r.Request.Message, r.Request.Voice, r.Request.Situation

	return nil
}

func (s *Studio) storeManualDraft(ctx context.Context, tx *sql.Tx, v *DeskNewPiece) error {
	r, err := s.prepareRun(Run{}, Brief{Draft: v.Text, Message: v.Brief, Count: 1, Mode: "completion", CreativeFreedom: "adaptive", LocalOnly: true}, true)
	if err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO studio_runs(id,created,status,payload) VALUES(?,?,?,?)`, r.ID, r.CreatedAt, r.Status, string(data)); err != nil {
		return err
	}
	v.RunID, v.Version = r.ID, 1

	return nil
}

func insertDeskPiece(ctx context.Context, tx *sql.Tx, project string, v DeskNewPiece, pos int, now string) (DeskPiece, error) {
	if v.Format == "" {
		v.Format = "article"
	}
	p := DeskPiece{ID: deskID(), ProjectID: project, Position: pos, Generation: 1, Title: v.Title, Format: v.Format, Text: v.Text, Words: len(strings.Fields(v.Text)), RunID: v.RunID, Version: v.Version, UpdatedAt: now, Brief: v.Brief, Voice: v.Voice, Situation: v.Situation, Source: v.Source}
	if err := writeDeskVersion(ctx, tx, &p, "First draft", "writer", ""); err != nil {
		return p, err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO desk_pieces(owner,id,project_id,position,generation,head_id,title,format,text,words,run_id,version,updated_at,brief,voice,situation,source)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, deskOwner, p.ID, p.ProjectID, pos, p.Generation, p.HeadID, p.Title, p.Format, p.Text, p.Words, p.RunID, p.Version, p.UpdatedAt, p.Brief, p.Voice, p.Situation, p.Source)
	if err == nil && p.RunID != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO desk_origins(owner,kind,source_id,part,piece_id) VALUES(?,'run',?,?,?)`, deskOwner, p.RunID, strconv.Itoa(p.Version), p.ID)
	}
	return p, err
}

type DeskIntake struct {
	Generation int             `json:"generation"`
	Draft      json.RawMessage `json:"draft"`
}

func deskIntake(ctx context.Context, tx *sql.Tx) (DeskIntake, error) {
	var d DeskIntake
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT generation,draft FROM desk_intake WHERE owner=?`, deskOwner).Scan(&d.Generation, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	d.Draft = raw
	return d, err
}
