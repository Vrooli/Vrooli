package prose

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

func (v *DeskAnnotation) validate(ctx context.Context, tx *sql.Tx, p DeskPiece) error {
	if strings.TrimSpace(v.Text) == "" {
		return errors.New("write a note")
	}
	if v.Quote != "" && (strings.Index(p.Text, v.Quote) < 0 || strings.Index(p.Text, v.Quote) != strings.LastIndex(p.Text, v.Quote)) {
		return errors.New("select a unique passage for this note")
	}
	if v.PeerID != "" {
		var project string
		if err := tx.QueryRowContext(ctx, `SELECT project_id FROM desk_pieces WHERE owner=? AND id=?`, deskOwner, v.PeerID).Scan(&project); err != nil {
			return err
		}
		if project != p.ProjectID || v.PeerID == p.ID {
			return errors.New("choose another piece in this project")
		}
	}

	return nil
}

func addAnnotation(ctx context.Context, tx *sql.Tx, p DeskPiece, v *DeskAnnotation) (any, error) {
	if err := v.validate(ctx, tx, p); err != nil {
		return nil, err
	}
	if err := snapshotDirty(ctx, tx, &p, "Annotated draft"); err != nil {
		return nil, err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO desk_notes(owner,id,piece_id,revision_id,text,quote,created_at,peer_id) VALUES(?,?,?,?,?,?,?,?)`, deskOwner, deskID(), p.ID, p.HeadID, v.Text, v.Quote, p.UpdatedAt, v.PeerID)
	if err != nil {
		return nil, err
	}
	if v.PeerID != "" || v.PeerGeneration != nil {
		if err = bumpPeer(ctx, tx, v.PeerID, v.PeerGeneration); err != nil {
			return nil, err
		}
	}
	return persistDeskPiece(ctx, tx, p, false)
}

func resolveAnnotation(ctx context.Context, tx *sql.Tx, p DeskPiece, noteID string, v *DeskResolution) (any, error) {
	if v.Resolved == nil {
		return nil, errors.New("set resolved to true or false")
	}
	var peer string
	err := tx.QueryRowContext(ctx, `UPDATE desk_notes SET resolved=?,reason=? WHERE owner=? AND id=? AND (piece_id=? OR peer_id=?) RETURNING CASE WHEN piece_id=? THEN peer_id ELSE piece_id END`, *v.Resolved, v.Reason, deskOwner, noteID, p.ID, p.ID, p.ID).Scan(&peer)
	if err != nil {
		return nil, err
	}
	if peer != "" || v.PeerGeneration != nil {
		if err = bumpPeer(ctx, tx, peer, v.PeerGeneration); err != nil {
			return nil, err
		}
	}
	return persistDeskPiece(ctx, tx, p, false)
}

// Compare both halves of a continuity finding in the transaction that
// records the note. A failed comparison rolls back the note change too.
func bumpPeer(ctx context.Context, tx *sql.Tx, id string, expected *int) error {
	result, err := tx.ExecContext(ctx, `UPDATE desk_pieces SET generation=generation+1,reviewed_generation=CASE WHEN generation=reviewed_generation THEN generation+1 ELSE reviewed_generation END WHERE owner=? AND id=? AND (? IS NULL OR (generation=? AND cut=0))`, deskOwner, id, expected, expected)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrDeskStale
	}
	return err
}
