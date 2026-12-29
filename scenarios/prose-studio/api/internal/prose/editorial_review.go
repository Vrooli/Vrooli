package prose

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
)

type ReviewCopy struct {
	ID      string `json:"deliverable_id"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Text    string `json:"copy"`
	SHA256  string `json:"sha256"`
	Binding string `json:"review_binding"`
}

type ReviewLink struct {
	PieceID string `json:"pieceId"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Changed bool   `json:"changed"`
}

// Keep the original ledger authoritative. Opening its verified version again
// reuses the private working copy without overwriting any changes or verdicts.
func (s *Studio) OpenReviewCopy(ctx context.Context, owner string, copy ReviewCopy) (ReviewLink, error) {
	out := ReviewLink{Version: copy.Version, SHA256: copy.SHA256}
	if owner == "" || !copy.valid() {
		return out, errors.New("the review source is unavailable or changed. Reopen the verified original")
	}
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	source := editorialDigest(owner, copy.ID)
	part := editorialDigest(copy.Version, copy.SHA256)
	err = tx.QueryRowContext(ctx, `SELECT p.id,p.text!=? FROM desk_origins o JOIN desk_pieces p ON o.owner=p.owner AND o.piece_id=p.id WHERE o.owner=? AND o.kind='review' AND o.source_id=? AND o.part=?`, copy.Text, deskOwner, source, part).Scan(&out.PieceID, &out.Changed)
	if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if copy.Title == "" {
		copy.Title = copy.ID
	}
	project, err := createDeskProject(ctx, tx, DeskNewProject{Title: copy.Title, Format: "article"}, deskNow(), true)
	if err != nil {
		return out, err
	}
	piece, err := insertDeskPiece(ctx, tx, project, DeskNewPiece{Title: copy.Title, Text: copy.Text, Source: "review:" + copy.ID + "@" + copy.Version}, 0, deskNow())
	if err != nil {
		return out, err
	}
	out.PieceID = piece.ID
	_, err = tx.ExecContext(ctx, `INSERT INTO desk_origins(owner,kind,source_id,part,piece_id) VALUES(?,'review',?,?,?)`, deskOwner, source, part, piece.ID)
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func (c ReviewCopy) valid() bool {
	return c.ID != "" && c.Version != "" && c.Kind == "copy" && c.Text != "" && c.Binding != "" && fmt.Sprintf("%x", sha256.Sum256([]byte(c.Text))) == c.SHA256
}
