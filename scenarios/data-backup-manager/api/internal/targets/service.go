package targets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"data-backup-manager/internal/listcursor"
	"data-backup-manager/internal/sources"
	repocontract "github.com/vrooli/repo-contract-go"
)

// defaultListLimit caps List when the caller passes 0.
const defaultListLimit = 100

// Service is the application surface the targets handlers depend on. It owns
// validation and the idempotent-upsert decision (OT-P0-001): a re-register
// with an identical spec is a no-op (UpdatedAt unchanged); a changed spec
// updates in place; an absent key creates. The catalog is therefore
// reconstructable — scenarios re-register on boot and converge to the same
// rows.
type Service interface {
	// Register upserts a target keyed by (owner, name). Returns the resulting
	// target. ErrInvalidTarget on validation failure.
	Register(ctx context.Context, in RegisterInput) (Target, error)

	// Deregister removes a target by (owner, name). Returns whether a row was
	// removed.
	Deregister(ctx context.Context, owner, name string) (bool, error)

	// Refused reports whether somebody deregistered a part with this locator and
	// has not registered it again.
	Refused(ctx context.Context, owner, locator string) (bool, error)

	// Get returns a target by id. ErrTargetNotFound propagates verbatim.
	Get(ctx context.Context, id string) (Target, error)

	// List returns targets, optionally filtered by owner. limit <= 0 uses the
	// default.
	List(ctx context.Context, owner string, limit int) ([]Target, error)
}

// PageService is the cursor-aware read surface used by the list RPC.
type PageService interface {
	ListPage(context.Context, string, int, string) ([]Target, string, error)
}

type service struct {
	repo Repository
}

// NewService constructs the production Service.
func NewService(repo Repository) Service {
	return &service{repo: repo}
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) Register(ctx context.Context, in RegisterInput) (Target, error) {
	owner := strings.TrimSpace(in.Owner)
	if owner == "" {
		return Target{}, ErrInvalidTarget{Field: "owner", Reason: "required"}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Target{}, ErrInvalidTarget{Field: "name", Reason: "required"}
	}
	if !in.SourceKind.Valid() {
		return Target{}, ErrInvalidTarget{Field: "source_kind", Reason: "must be one of filesystem, workspace-checkpoint, sqlite, postgres, redis, qdrant, object-storage"}
	}
	locator := strings.TrimSpace(in.Locator)
	if locator == "" {
		return Target{}, ErrInvalidTarget{Field: "locator", Reason: "required"}
	}
	if recoveryBundlePath, ok := recordedRecoveryBundlePath(); ok && sameTargetPath(locator, recoveryBundlePath) {
		return Target{}, ErrInvalidTarget{Field: "locator", Reason: "recorded credential recovery bundle cannot be registered as a backup target; import it through vrooli credentials recovery restore"}
	}

	if in.SourceKind == sources.KindWorkspace && !filepath.IsAbs(locator) {
		return Target{}, ErrInvalidTarget{Field: "locator", Reason: "workspace checkpoint requires an absolute directory path"}
	}
	desired := Target{Owner: owner, Name: name, SourceKind: in.SourceKind, Locator: locator}

	existing, err := s.repo.GetByOwnerName(ctx, owner, name)
	if err != nil {
		var notFound ErrTargetNotFound
		if errors.As(err, &notFound) {
			if in.PartOf != "" {
				whole, err := s.repo.GetByID(ctx, in.PartOf)
				if err != nil {
					return Target{}, fmt.Errorf("find what %s/%s is a part of: %w", owner, name, err)
				}
				desired.PartOf, desired.Critical = whole.ID, whole.Critical
			}
			return s.repo.Create(ctx, desired)
		}
		return Target{}, err
	}

	// Idempotent no-op: identical spec re-register leaves the row (and its
	// UpdatedAt) untouched.
	if existing.sameSpec(desired) {
		return existing, nil
	}

	// Changed spec: update in place, preserving identity and CreatedAt.
	existing.SourceKind = desired.SourceKind
	existing.Locator = desired.Locator
	return s.repo.Update(ctx, existing)
}

func (s *service) Refused(ctx context.Context, owner, locator string) (bool, error) {
	return s.repo.Refused(ctx, owner, locator)
}

var recoveryReceiptPath = recordedRecoveryReceiptPath

func recordedRecoveryBundlePath() (string, bool) {
	path, err := recoveryReceiptPath()
	if err != nil || path == "" {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var receipt struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(data, &receipt) != nil {
		return "", false
	}
	path = strings.TrimSpace(receipt.Path)
	return filepath.Clean(path), path != ""
}

func recordedRecoveryReceiptPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	state, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", err
	}
	return filepath.Join(state, "recovery-receipt.json"), nil
}

func sameTargetPath(left, right string) bool {
	left, right = filepath.Clean(strings.TrimSpace(left)), filepath.Clean(strings.TrimSpace(right))
	if absolute, err := filepath.Abs(left); err == nil {
		left = absolute
	}
	if absolute, err := filepath.Abs(right); err == nil {
		right = absolute
	}
	return left != "." && right != "." && left == right
}

func (s *service) Deregister(ctx context.Context, owner, name string) (bool, error) {
	owner = strings.TrimSpace(owner)
	name = strings.TrimSpace(name)
	if owner == "" {
		return false, ErrInvalidTarget{Field: "owner", Reason: "required"}
	}
	if name == "" {
		return false, ErrInvalidTarget{Field: "name", Reason: "required"}
	}
	return s.repo.DeleteByOwnerName(ctx, owner, name)
}

func (s *service) Get(ctx context.Context, id string) (Target, error) {
	if strings.TrimSpace(id) == "" {
		return Target{}, ErrInvalidTarget{Field: "id", Reason: "required"}
	}
	return s.repo.GetByID(ctx, id)
}

func (s *service) List(ctx context.Context, owner string, limit int) ([]Target, error) {
	if limit <= 0 {
		limit = defaultListLimit
	}
	return s.repo.List(ctx, strings.TrimSpace(owner), limit)
}

func (s *service) ListPage(ctx context.Context, owner string, limit int, token string) ([]Target, string, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	owner = strings.TrimSpace(owner)
	offset, err := listcursor.Decode("targets:"+owner, token)
	if err != nil {
		return nil, "", ErrInvalidTarget{Field: "page_token", Reason: "invalid cursor"}
	}
	repo, ok := s.repo.(interface {
		ListPage(context.Context, string, int, int) ([]Target, error)
	})
	if !ok {
		return nil, "", errors.New("target repository does not support pagination")
	}
	rows, err := repo.ListPage(ctx, owner, limit+1, offset)
	if err != nil {
		return nil, "", err
	}
	if len(rows) <= limit {
		return rows, "", nil
	}
	return rows[:limit], listcursor.Encode("targets:"+owner, offset+limit), nil
}
