package brands

import (
	"context"
	"errors"
	"strings"
)

// Only an absent ID authorizes fallback. Resolve aliases independently of the
// public List page size and ordering. SQLite NOCASE only folds ASCII.
func (s *service) ResolveReference(ctx context.Context, ref string) (Brand, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Brand{}, ErrInvalidBrand{Field: "style_reference_brand", Reason: "supply a brand ID, slug or name"}
	}
	b, err := s.repo.Get(ctx, ref)
	if _, missing := errors.AsType[ErrBrandNotFound](err); !missing {
		return b, err
	}
	var slugs, names referenceMatch
	if readErr := s.repo.VisitReferences(ctx, func(id, slug, name string) {
		if strings.EqualFold(slug, ref) {
			slugs.add(id)
		}
		if strings.EqualFold(name, ref) {
			names.add(id)
		}
	}); readErr != nil {
		return Brand{}, readErr
	}
	match := slugs
	if match.id == "" {
		match = names
	}
	if match.id == "" {
		return Brand{}, err
	}
	if match.ambiguous {
		return Brand{}, ErrInvalidBrand{Field: "style_reference_brand", Reason: "multiple brands match this reference. Use the brand ID."}
	}
	b, err = s.repo.Get(ctx, match.id)
	if err != nil {
		return Brand{}, err
	}
	// A rename between the projection and the full read must not bind a
	// reference to a brand which no longer owns that slug or name.
	if (slugs.id != "" && !strings.EqualFold(b.Slug, ref)) || (slugs.id == "" && !strings.EqualFold(b.Name, ref)) {
		return Brand{}, ErrBrandNotFound{ID: ref}
	}
	return b, nil
}

type referenceMatch struct {
	id        string
	ambiguous bool
}

func (m *referenceMatch) add(id string) {
	if m.id != "" && m.id != id {
		m.ambiguous = true
	}
	m.id = id
}
