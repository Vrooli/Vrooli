package files

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
)

// Keep old hashes until replacements are in place. A vector belongs to the
// content and can still serve another file, feed or unchanged section.
type chunkUpdate struct {
	*sql.Tx
	retired []string
}

func (s *Service) beginUpdate(ctx context.Context) (*chunkUpdate, error) {
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &chunkUpdate{Tx: tx}, nil
}

func (tx *chunkUpdate) publish(ctx context.Context, index *vectorIndex) error {
	var removed []string
	for len(tx.retired) > 0 {
		n := min(256, len(tx.retired))
		args := make([]any, n)
		for i, h := range tx.retired[:n] {
			args[i] = h
		}
		tx.retired = tx.retired[n:]
		rows, err := tx.QueryContext(ctx, `DELETE FROM vectors WHERE hash IN (?`+strings.Repeat(",?", n-1)+`)
    AND NOT EXISTS (SELECT 1 FROM chunks c WHERE c.hash=vectors.hash AND `+prose+`) RETURNING hash`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				rows.Close()
				return err
			}
			removed = append(removed, h)
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(removed) > 0 {
		index.remove(removed)
	}
	return nil
}

func (x *vectorIndex) remove(hashes []string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, h := range hashes {
		i, ok := x.pos[h]
		if !ok {
			continue
		}
		last := len(x.hashes) - 1
		x.hashes[i] = x.hashes[last]
		x.pos[x.hashes[i]] = i
		delete(x.pos, h)
		copy(x.data[i*x.dim:], x.data[last*x.dim:])
		x.hashes[last] = ""
		x.hashes = x.hashes[:last]
		x.data = x.data[:last*x.dim]
	}
	if len(x.hashes) == 0 {
		x.dim = 0
		x.data = nil
		x.hashes = nil
		x.pos = map[string]int{}
	}
}

func validVector[T float32 | float64](v []T) bool {
	nonzero := false
	for _, f := range v {
		if math.IsNaN(float64(f)) || math.Abs(float64(f)) > math.MaxFloat32 {
			return false
		}
		nonzero = nonzero || float32(f) != 0
	}
	return nonzero
}

func (x *vectorIndex) compatible(dim int) bool {
	x.mu.RLock()
	defer x.mu.RUnlock()
	return x.dim == 0 || dim == x.dim
}

// Only publication shares the sync slot. Inference may run while files
// change. The transaction checks live references again before accepting a
// reply, and only committed rows enter the in-memory index.
func (s *Service) publishVectors(ctx context.Context, batch [][2]string, vecs [][]float64, dim int) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case s.syncSlot <- struct{}{}:
		defer func() { <-s.syncSlot }()
	}
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.store.checkRecipe(ctx, tx); err != nil {
		return err
	}
	if dim > 0 {
		var width int
		if err := tx.QueryRowContext(ctx, "SELECT coalesce((SELECT length(vec) FROM vectors WHERE recipe_id=? AND length(vec)>0 LIMIT 1),0)", s.store.recipe).Scan(&width); err != nil {
			return err
		}
		if width != 0 && width != dim*4 {
			return fmt.Errorf("incompatible document embedding dimension %d", dim)
		}
	}
	written := make([]int, 0, len(batch))
	for i, item := range batch {
		res, err := tx.ExecContext(ctx, `INSERT INTO vectors(hash,vec,recipe_id)
   SELECT ?,?,? WHERE EXISTS(SELECT 1 FROM chunks c WHERE c.hash=? AND `+prose+`)
   ON CONFLICT(hash) DO UPDATE SET vec=excluded.vec,recipe_id=excluded.recipe_id WHERE vectors.recipe_id IS NOT excluded.recipe_id`, item[0], encodeVector(vecs[i]), s.store.recipe, item[0])
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n > 0 && len(vecs[i]) > 0 {
			written = append(written, i)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Never hold the vector lock across database I/O. The initial load
	// streams rows while holding this lock and may need the same connection.
	s.vectors.mu.Lock()
	defer s.vectors.mu.Unlock()
	for _, i := range written {
		s.vectors.add(batch[i][0], vecs[i])
	}
	return nil
}

func (s *store) checkRecipe(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) error {
	var active bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM file_vector_space WHERE slot=1 AND recipe_id=? AND generation=?)", s.recipe, s.generation).Scan(&active); err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("file embedding recipe superseded")
	}
	return nil
}
