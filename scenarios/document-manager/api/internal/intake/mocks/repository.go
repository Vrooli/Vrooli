package mocks

import (
	"context"
	"document-manager/internal/intake"
)

type Repository struct{ Documents []intake.Document }

func (r *Repository) Create(_ context.Context, d intake.Document) (intake.Document, error) {
	r.Documents = append(r.Documents, d)
	return d, nil
}

func (r *Repository) Get(_ context.Context, id string) (intake.Document, error) {
	for _, d := range r.Documents {
		if d.ID == id {
			return d, nil
		}
	}
	return intake.Document{}, intake.ErrNotFound{Key: id}
}

func (r *Repository) List(_ context.Context, limit int) ([]intake.Document, error) {
	if limit <= 0 || limit > len(r.Documents) {
		limit = len(r.Documents)
	}
	return r.Documents[:limit], nil
}
func (r *Repository) ListSources(_ context.Context) ([]string, error) { return nil, nil }
func (r *Repository) FindByHash(_ context.Context, hash string) (intake.Document, error) {
	for _, d := range r.Documents {
		if d.ContentSHA256 == hash {
			return d, nil
		}
	}
	return intake.Document{}, intake.ErrNotFound{Key: hash}
}
