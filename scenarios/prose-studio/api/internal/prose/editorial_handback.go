package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type HandbackPiece struct {
	ID         string `json:"id"`
	Generation int    `json:"generation"`
}
type HandbackInput struct {
	Pieces []HandbackPiece `json:"pieces"`
}
type Manuscript struct {
	ProjectID string     `json:"projectId"`
	Title     string     `json:"title"`
	Pieces    []Handback `json:"pieces"`
}

func (s *Studio) CleanHandback(ctx context.Context, id string, generation int, key string) (Handback, error) {
	book, err := s.freezeManuscript(ctx, "", 0, key, HandbackInput{Pieces: []HandbackPiece{{id, generation}}})
	if err != nil {
		return Handback{}, err
	}
	return book.Pieces[0], nil
}

func (s *Studio) ProjectHandback(ctx context.Context, id string, generation int, key string, in HandbackInput) (Manuscript, error) {
	if id == "" || len(in.Pieces) == 0 {
		return Manuscript{}, errors.New("select a project with at least one uncut piece")
	}
	return s.freezeManuscript(ctx, id, generation, key, in)
}

// One transaction freezes all visible pieces in outline order. A failed export
// rolls back every checkpoint. Retries follow immutable IDs even after edits.
func (s *Studio) freezeManuscript(ctx context.Context, id string, generation int, key string, in HandbackInput) (Manuscript, error) {
	out := Manuscript{ProjectID: id}
	digest := editorialDigest("handback", id, generation, in)
	tx, err := s.service.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	ref, err := editorialReplay(ctx, tx, key, digest)
	if err != nil {
		return out, err
	}
	if ref != "" {
		return replayHandback(ctx, tx, ref, len(in.Pieces))
	}
	if id != "" {
		out.Title, err = validateOutline(ctx, tx, id, generation, in)
		if err != nil {
			return out, err
		}
	}
	receipt, err := out.freezePieces(ctx, tx, in)
	if err != nil {
		return out, err
	}
	b, err := json.Marshal(receipt)
	if err != nil {
		return out, err
	}
	if err = recordEditorial(ctx, tx, key, digest, string(b)); err != nil {
		return out, err
	}
	return out, tx.Commit()
}

func replayHandback(ctx context.Context, tx *sql.Tx, ref string, count int) (Manuscript, error) {
	var out Manuscript
	if err := json.Unmarshal([]byte(ref), &out); err != nil {
		return out, err
	}
	if len(out.Pieces) != count {
		return out, errors.New("incomplete export receipt")
	}
	for i := range out.Pieces {
		h := &out.Pieces[i]
		err := tx.QueryRowContext(ctx, `SELECT title,format,text FROM desk_versions WHERE owner=? AND piece_id=? AND id=?`, deskOwner, h.PieceID, h.RevisionID).Scan(&h.Title, &h.Format, &h.Text)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func validateOutline(ctx context.Context, tx *sql.Tx, id string, generation int, in HandbackInput) (string, error) {
	project, err := deskProject(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if project.Generation != generation {
		return "", ErrDeskStale
	}

	i := 0
	for _, p := range project.Pieces {
		if p.Cut {
			continue
		}
		if i >= len(in.Pieces) || in.Pieces[i].ID != p.ID || in.Pieces[i].Generation != p.Generation {
			return "", ErrDeskStale
		}
		i++
	}
	if i != len(in.Pieces) {
		return "", ErrDeskStale
	}
	return project.Title, nil
}
func (out *Manuscript) freezePieces(ctx context.Context, tx *sql.Tx, in HandbackInput) (Manuscript, error) {
	receipt := Manuscript{ProjectID: out.ProjectID, Title: out.Title}
	for _, want := range in.Pieces {
		p, err := editorialPiece(ctx, tx, want.ID, want.Generation)
		if err != nil {
			return receipt, err
		}
		p, err = editorialSnapshot(ctx, tx, p, "Export")
		if err != nil {
			return receipt, err
		}
		out.Pieces = append(out.Pieces, Handback{p.ID, p.HeadID, p.Title, p.Format, p.Text, p.Generation})
		receipt.Pieces = append(receipt.Pieces, Handback{PieceID: p.ID, RevisionID: p.HeadID, Generation: p.Generation})
	}
	return receipt, nil
}
