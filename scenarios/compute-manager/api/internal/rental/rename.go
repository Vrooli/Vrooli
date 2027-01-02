package rental

import (
	"context"
	"errors"
)

// Rename gives a rental the name a person chose. The record holds it, so every
// list and receipt shows the same one.
func (e *Engine) Rename(ctx context.Context, id, name string) error {
	for range 4 {
		r, err := e.load(ctx, e.DB, id)
		if err != nil {
			return err
		}
		r.Name = name
		if err := e.commit(ctx, r, change{}); !errors.Is(err, errChanged) {
			return err
		}
	}
	return errChanged
}
