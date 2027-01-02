// Package looks projects the LooksService contract onto named step revisions.
package looks

import (
	"context"
	"errors"
	"fmt"
	"image-tools/internal/steps"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"

	looksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/looks"
	"google.golang.org/protobuf/proto"
)

// Store errors. Callers map these to Connect codes (NotFound, InvalidArgument,
// FailedPrecondition) for actionable messages.
var (
	ErrNotFound        = errors.New("looks: no such Look")
	ErrBuiltinReadOnly = errors.New("looks: built-in Looks are read-only")
	ErrIDCollision     = errors.New("looks: id already exists")
	ErrInvalid         = errors.New("looks: invalid Look")
)

// Store persists custom Looks and merges them with the read-only built-ins.
type Store struct {
	engine   *steps.Engine
	clock    schedule.Clock
	builtins map[string]*looksv1.Look
	order    []string // built-in ids in seed order
}

func NewStore(db steps.Database) *Store { return ToolStore(&steps.Engine{DB: db}) }

func ToolStore(e *steps.Engine) *Store {
	s := &Store{engine: e, clock: schedule.System(), builtins: map[string]*looksv1.Look{}}
	for _, b := range BuiltinLooks() {
		s.builtins[b.GetId()] = b
		s.order = append(s.order, b.GetId())
	}
	return s
}

// List returns built-ins (in seed order) then custom Looks (by created_at),
// filtered to kind when kind != LOOK_KIND_UNSPECIFIED.
func (s *Store) List(ctx context.Context, kind looksv1.LookKind) ([]*looksv1.Look, error) {
	out := make([]*looksv1.Look, 0, len(s.order))
	for _, id := range s.order {
		b := s.builtins[id]
		if kind == looksv1.LookKind_LOOK_KIND_UNSPECIFIED || b.GetKind() == kind {
			out = append(out, proto.Clone(b).(*looksv1.Look))
		}
	}
	custom, err := s.listCustom(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range custom {
		if kind == looksv1.LookKind_LOOK_KIND_UNSPECIFIED || c.GetKind() == kind {
			out = append(out, c)
		}
	}
	return out, nil
}

// Get returns one Look (built-in or custom) by id.
func (s *Store) Get(ctx context.Context, id string) (*looksv1.Look, error) {
	if b, ok := s.builtins[id]; ok {
		return proto.Clone(b).(*looksv1.Look), nil
	}
	look, _, err := s.getCustom(ctx, id)
	if err != nil {
		return nil, err
	}
	return look, nil
}

// Create persists a new custom Look. The id is slugified from the name when
// empty; it must not collide with a built-in or an existing custom id.
func (s *Store) Create(ctx context.Context, look *looksv1.Look) (*looksv1.Look, error) {
	if look == nil {
		return nil, fmt.Errorf("%w: nil Look", ErrInvalid)
	}
	id := strings.TrimSpace(look.GetId())
	if id == "" {
		id = slugify(look.GetName())
	} else {
		id = slugify(id)
	}
	if id == "" {
		return nil, fmt.Errorf("%w: a name (or id) is required", ErrInvalid)
	}
	if _, ok := s.builtins[id]; ok {
		return nil, fmt.Errorf("%w: %q collides with a built-in Look", ErrIDCollision, id)
	}
	if _, _, err := s.getCustom(ctx, id); err == nil {
		return nil, fmt.Errorf("%w: %q", ErrIDCollision, id)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	// Server-controlled fields.
	now := s.clock.Now().UTC().Format(time.RFC3339)
	look = proto.Clone(look).(*looksv1.Look)
	look.Id = id
	look.Builtin = false
	look.ThumbnailRef = ""
	look.CreatedAt = now
	look.UpdatedAt = now
	if look.GetKind() == looksv1.LookKind_LOOK_KIND_UNSPECIFIED {
		look.Kind = looksv1.LookKind_LOOK_KIND_CUSTOM
	}
	if err := Validate(look); err != nil {
		return nil, err
	}
	if err := s.upsert(ctx, look); err != nil {
		return nil, err
	}
	return look, nil
}

// Update replaces a custom Look's mutable fields (name/description/kind/steps/
// prompt_template/params). Built-ins are read-only.
func (s *Store) Update(ctx context.Context, look *looksv1.Look) (*looksv1.Look, error) {
	if look == nil {
		return nil, fmt.Errorf("%w: nil Look", ErrInvalid)
	}
	id := look.GetId()
	if _, ok := s.builtins[id]; ok {
		return nil, fmt.Errorf("%w: %q", ErrBuiltinReadOnly, id)
	}
	existing, _, err := s.getCustom(ctx, id)
	if err != nil {
		return nil, err
	}
	merged := proto.Clone(look).(*looksv1.Look)
	merged.Builtin = false
	merged.ThumbnailRef = existing.GetThumbnailRef() // preserved; changed only by RenderPreview
	merged.CreatedAt = existing.GetCreatedAt()
	merged.UpdatedAt = s.clock.Now().UTC().Format(time.RFC3339)
	if merged.GetKind() == looksv1.LookKind_LOOK_KIND_UNSPECIFIED {
		merged.Kind = looksv1.LookKind_LOOK_KIND_CUSTOM
	}
	if err := Validate(merged); err != nil {
		return nil, err
	}
	if err := s.upsert(ctx, merged); err != nil {
		return nil, err
	}
	return merged, nil
}

// Delete removes a custom Look. Built-ins cannot be deleted.
func (s *Store) Delete(ctx context.Context, id string) error {
	if _, ok := s.builtins[id]; ok {
		return fmt.Errorf("%w: %q", ErrBuiltinReadOnly, id)
	}
	if err := s.engine.Archive(ctx, id); errors.Is(err, steps.ErrNotFound) {
		return ErrNotFound
	} else {
		return err
	}
}

// SetThumbnail records a rendered preview blob key on a custom Look. Built-ins
// are read-only — the caller returns the rendered ref without persisting it.
func (s *Store) SetThumbnail(ctx context.Context, id, ref string) error {
	if _, ok := s.builtins[id]; ok {
		return fmt.Errorf("%w: %q", ErrBuiltinReadOnly, id)
	}
	look, _, err := s.getCustom(ctx, id)
	if err != nil {
		return err
	}
	look.ThumbnailRef = ref
	look.UpdatedAt = s.clock.Now().UTC().Format(time.RFC3339)
	return s.upsert(ctx, look)
}

// IsBuiltin reports whether id names a built-in Look.
func (s *Store) IsBuiltin(id string) bool {
	_, ok := s.builtins[id]
	return ok
}

func (s *Store) upsert(ctx context.Context, look *looksv1.Look) error {
	input, err := declaration(look)
	if err != nil {
		return err
	}
	var id string
	prev, err := s.engine.Named(ctx, look.Id)
	if err == nil {
		id = prev.ID
		input.BaseRevision = prev.Revision
	} else if !errors.Is(err, steps.ErrNotFound) {
		return err
	}
	_, err = s.engine.Edit(ctx, id, input)
	return err
}

func (s *Store) listCustom(ctx context.Context) ([]*looksv1.Look, error) {
	items, err := s.engine.List(ctx, "", "tool")
	if err != nil {
		return nil, err
	}
	var out []*looksv1.Look
	for _, item := range items {
		if item.Builtin || item.Alias == "" {
			continue
		}
		look, err := fromRevision(item)
		if err != nil {
			return nil, err
		}
		out = append(out, look)
	}
	return out, nil
}

func (s *Store) getCustom(ctx context.Context, id string) (*looksv1.Look, bool, error) {
	p, err := s.engine.Named(ctx, id)
	if errors.Is(err, steps.ErrNotFound) {
		return nil, false, ErrNotFound
	}
	if err != nil {
		return nil, false, err
	}
	look, err := fromRevision(p)
	return look, err == nil, err
}

// slugify lowercases name and collapses non-alphanumeric runs to single
// hyphens, trimming leading/trailing hyphens — the id form for a custom Look.
func slugify(name string) string {
	var b strings.Builder
	lastHyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastHyphen = false
		default:
			if !lastHyphen && b.Len() > 0 {
				b.WriteByte('-')
				lastHyphen = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}
