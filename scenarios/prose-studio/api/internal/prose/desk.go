package prose

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

var ErrDeskStale = errors.New("this draft changed elsewhere. Reload and compare before saving")
var ErrDeskKey = errors.New("this request key was already used with different input")

func deskID() string { return uuid.NewString() }

func deskNow() string { return time.Now().UTC().Format(time.RFC3339Nano) }

type DeskPiece struct {
	Reviewed      bool          `json:"reviewed"`
	ID            string        `json:"id"`
	ProjectID     string        `json:"projectId"`
	Title         string        `json:"title"`
	Format        string        `json:"format"`
	Position      int           `json:"position"`
	Cut           bool          `json:"cut"`
	Generation    int           `json:"generation"`
	HeadID        string        `json:"headId"`
	Words         int           `json:"words"`
	OpenNotes     int           `json:"openNotes"`
	Status        string        `json:"status"`
	UpdatedAt     string        `json:"updatedAt"`
	RunID         string        `json:"runId"`
	Version       int           `json:"version"`
	Text          string        `json:"text"`
	Notes         []DeskNote    `json:"notes"`
	Brief         string        `json:"brief"`
	Voice         string        `json:"voice"`
	Situation     string        `json:"situation"`
	Source        string        `json:"source"`
	ReviewNote    string        `json:"reviewNote"`
	CurrentChecks []AuthorCheck `json:"currentChecks,omitempty"`
}

type DeskVersion struct {
	ID        string `json:"id"`
	PieceID   string `json:"pieceId"`
	Title     string `json:"title"`
	Format    string `json:"format"`
	Label     string `json:"label"`
	Actor     string `json:"actor"`
	CreatedAt string `json:"createdAt"`
	ParentID  string `json:"parentId"`
	RestoreID string `json:"restoreId"`
	Text      string `json:"text"`
	RunID     string `json:"runId"`
	Version   int    `json:"version"`
	Brief     string `json:"brief"`
	Voice     string `json:"voice"`
	Situation string `json:"situation"`
	Source    string `json:"source"`
}

type DeskNote struct {
	ID         string `json:"id"`
	PieceID    string `json:"pieceId"`
	Text       string `json:"text"`
	Quote      string `json:"quote"`
	Resolved   bool   `json:"resolved"`
	CreatedAt  string `json:"createdAt"`
	RevisionID string `json:"revisionId"`
	Anchored   bool   `json:"anchored"`
	PeerID     string `json:"peerId"`
	Reason     string `json:"reason"`
}

type DeskProject struct {
	ID             string      `json:"id"`
	Title          string      `json:"title"`
	Artwork        string      `json:"artwork"`
	Format         string      `json:"format"`
	Pinned         bool        `json:"pinned"`
	Archived       bool        `json:"archived"`
	Unfiled        bool        `json:"unfiled"`
	Generation     int         `json:"generation"`
	UpdatedAt      string      `json:"updatedAt"`
	Words          int         `json:"words"`
	OpenNotes      int         `json:"openNotes"`
	Status         string      `json:"status"`
	Pieces         []DeskPiece `json:"pieces"`
	MatchedPieceID string      `json:"matchedPieceId"`
}

type DeskPage struct {
	Projects   []DeskProject `json:"projects"`
	NextCursor string        `json:"nextCursor"`
	Total      int           `json:"total"`
	Formats    []string      `json:"formats"`
}

type DeskMatch struct {
	ProjectID  string `json:"projectId"`
	PieceID    string `json:"pieceId"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Text       string `json:"text"`
	RevisionID string `json:"revisionId"`
}

type DeskNewPiece struct {
	Title     string `json:"title"`
	Text      string `json:"text"`
	Format    string `json:"format"`
	RunID     string `json:"runId"`
	Version   int    `json:"version"`
	Brief     string `json:"brief"`
	Voice     string `json:"voice"`
	Situation string `json:"situation"`
	Source    string `json:"source"`
}

type DeskNewProject struct {
	Title   string         `json:"title"`
	Artwork string         `json:"artwork"`
	Format  string         `json:"format"`
	Pieces  []DeskNewPiece `json:"pieces"`
}

type DeskProjectChange struct {
	Pieces   []DeskNewPiece `json:"pieces"`
	Title    *string        `json:"title"`
	Artwork  *string        `json:"artwork"`
	Format   *string        `json:"format"`
	Pinned   *bool          `json:"pinned"`
	Archived *bool          `json:"archived"`
	Order    []string       `json:"order"`
}

type DeskEdit struct {
	Title      *string `json:"title"`
	Text       *string `json:"text"`
	Format     *string `json:"format"`
	Cut        *bool   `json:"cut"`
	Session    string  `json:"session"`
	Reviewed   *bool   `json:"reviewed"`
	Brief      *string `json:"brief"`
	Voice      *string `json:"voice"`
	Situation  *string `json:"situation"`
	Source     *string `json:"source"`
	ReviewNote *string `json:"reviewNote"`
}

type DeskAnnotation struct {
	PeerGeneration *int   `json:"peerGeneration,omitempty"`
	Text           string `json:"text"`
	Quote          string `json:"quote"`
	PeerID         string `json:"peerId"`
}

type DeskResolution struct {
	PeerGeneration *int   `json:"peerGeneration,omitempty"`
	Resolved       *bool  `json:"resolved"`
	Reason         string `json:"reason"`
}

type DeskSnapshot struct {
	Label string `json:"label"`
}

type DeskRestore struct {
	RevisionID string `json:"revisionId"`
}

func deskPiece(ctx context.Context, tx *sql.Tx, id string) (DeskPiece, error) {
	var p DeskPiece
	err := tx.QueryRowContext(ctx, `SELECT id,project_id,title,format,position,cut,generation,head_id,words,updated_at,run_id,version,text,brief,voice,situation,source,review_note,reviewed_id!='' AND reviewed_generation=generation,`+deskStatus+` FROM desk_pieces p WHERE owner=? AND id=?`, deskOwner, id).Scan(&p.ID, &p.ProjectID, &p.Title, &p.Format, &p.Position, &p.Cut, &p.Generation, &p.HeadID, &p.Words, &p.UpdatedAt, &p.RunID, &p.Version, &p.Text, &p.Brief, &p.Voice, &p.Situation, &p.Source, &p.ReviewNote, &p.Reviewed, &p.Status)
	if err != nil {
		return p, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,piece_id,text,quote,resolved,created_at,revision_id,peer_id,reason FROM desk_notes WHERE owner=? AND (piece_id=? OR peer_id=?) ORDER BY rowid DESC`, deskOwner, id, id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	p.Notes = []DeskNote{}
	for rows.Next() {
		var n DeskNote
		if err = rows.Scan(&n.ID, &n.PieceID, &n.Text, &n.Quote, &n.Resolved, &n.CreatedAt, &n.RevisionID, &n.PeerID, &n.Reason); err != nil {
			return p, err
		}
		n.Anchored = n.PieceID == id && n.Quote != "" && strings.Index(p.Text, n.Quote) >= 0 && strings.Index(p.Text, n.Quote) == strings.LastIndex(p.Text, n.Quote)
		if !n.Resolved {
			p.OpenNotes++
		}
		p.Notes = append(p.Notes, n)
	}
	p.applyOpenNotes()
	return p, rows.Err()
}

func (p *DeskPiece) applyOpenNotes() {
	if (p.Status == "reviewed" || p.Status == "unreviewed") && p.OpenNotes > 0 {
		p.Status = "open"
	}
}

const deskStatus = `CASE
 WHEN p.reviewed_id!='' AND p.reviewed_generation!=p.generation THEN 'changed'
 WHEN EXISTS(SELECT 1 FROM desk_requests r WHERE r.owner=p.owner AND r.piece_id=p.id AND (r.status='available' OR r.status='pending' AND EXISTS(SELECT 1 FROM studio_runs job WHERE job.id=r.run_id AND job.status IN ('queued','running','done')))) THEN 'pending'
 WHEN p.reviewed_id='' THEN 'unreviewed' ELSE 'reviewed' END`

func writeDeskVersion(ctx context.Context, tx *sql.Tx, p *DeskPiece, label, actor, restoreID string) error {
	id := deskID()
	_, err := tx.ExecContext(ctx, `INSERT INTO desk_versions(owner,id,piece_id,title,format,text,label,actor,created_at,parent_id,restore_id,run_id,version,brief,voice,situation,source)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, deskOwner, id, p.ID, p.Title, p.Format, p.Text, label, actor, p.UpdatedAt, p.HeadID, restoreID, p.RunID, p.Version, p.Brief, p.Voice, p.Situation, p.Source)
	p.HeadID = id
	return err
}

func saveDeskRevision(ctx context.Context, tx *sql.Tx, p DeskPiece, label, actor, restoreID string) (DeskPiece, error) {
	p.UpdatedAt = deskNow()
	if err := writeDeskVersion(ctx, tx, &p, label, actor, restoreID); err != nil {
		return p, err
	}
	return persistDeskPiece(ctx, tx, p, true)
}

func persistDeskPiece(ctx context.Context, tx *sql.Tx, p DeskPiece, invalidate bool) (DeskPiece, error) {
	res, err := tx.ExecContext(ctx, `UPDATE desk_pieces SET generation=generation+1,head_id=?,title=?,format=?,text=?,words=?,run_id=?,version=?,updated_at=?,brief=?,voice=?,situation=?,source=?,cut=?,reviewed_generation=CASE WHEN ?=0 AND reviewed_generation=generation THEN generation+1 ELSE reviewed_generation END WHERE owner=? AND id=? AND generation=?`, p.HeadID, p.Title, p.Format, p.Text, len(strings.Fields(p.Text)), p.RunID, p.Version, p.UpdatedAt, p.Brief, p.Voice, p.Situation, p.Source, p.Cut, invalidate, deskOwner, p.ID, p.Generation)
	if err != nil {
		return p, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return p, ErrDeskStale
	}
	if _, err = tx.ExecContext(ctx, `UPDATE desk_projects SET updated_at=? WHERE owner=? AND id=?`, p.UpdatedAt, deskOwner, p.ProjectID); err != nil {
		return p, err
	}
	return deskPiece(ctx, tx, p.ID)
}

func deskVersions(ctx context.Context, tx *sql.Tx, id string) ([]DeskVersion, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,piece_id,title,format,label,actor,created_at,parent_id,restore_id,text,run_id,version,brief,voice,situation,source FROM desk_versions WHERE owner=? AND piece_id=? ORDER BY rowid DESC`, deskOwner, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeskVersion{}
	for rows.Next() {
		var v DeskVersion
		if err = rows.Scan(&v.ID, &v.PieceID, &v.Title, &v.Format, &v.Label, &v.Actor, &v.CreatedAt, &v.ParentID, &v.RestoreID, &v.Text, &v.RunID, &v.Version, &v.Brief, &v.Voice, &v.Situation, &v.Source); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func snapshotDirty(ctx context.Context, tx *sql.Tx, p *DeskPiece, label string) error {
	var dirty bool
	if err := tx.QueryRowContext(ctx, `SELECT text!=? OR title!=? OR format!=? OR brief!=? OR voice!=? OR situation!=? OR source!=? FROM desk_versions WHERE owner=? AND piece_id=? AND id=?`, p.Text, p.Title, p.Format, p.Brief, p.Voice, p.Situation, p.Source, deskOwner, p.ID, p.HeadID).Scan(&dirty); err != nil {
		return err
	}
	if !dirty {
		return nil
	}
	return writeDeskVersion(ctx, tx, p, label, "writer", "")
}
