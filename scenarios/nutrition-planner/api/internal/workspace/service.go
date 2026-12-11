package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

type Service interface {
	Create(context.Context, CreateInput) (Workspace, error)
	List(context.Context, string) ([]Workspace, error)
	Get(context.Context, string, string) (Workspace, error)
}

// RecoveryReader is a deliberately separate, read-only escape hatch for
// inspecting a preserved legacy dataset. Normal application code receives
// Service only and cannot use this method to select an operating dataset.
type RecoveryReader interface {
	GetLegacyForRecovery(context.Context, string) (Workspace, error)
}
type service struct{ repo Repository }

func NewService(repo Repository) Service { return &service{repo} }

// NewLocalService exposes one implicit personal dataset to the application.
// Workspace IDs remain an internal persistence key for existing databases,
// but callers cannot create or select additional datasets through the API.
// Demo data stays available only to internal seed/fixture code.
func NewLocalService(ctx context.Context, repo Repository) (Service, error) {
	return NewLocalServiceForRecovery(ctx, repo, "")
}

// NewLocalServiceForRecovery binds normal application operations to the
// configured local dataset. A non-empty ID is accepted only by the operator
// recovery path after verifying it belongs to this local installation.
func NewLocalServiceForRecovery(ctx context.Context, repo Repository, requestedID string) (Service, error) {
	items, err := repo.List(ctx, LocalOwnerSubject)
	if err != nil {
		return nil, err
	}
	active := ""
	requestedID = strings.TrimSpace(requestedID)
	if requestedID != "" {
		for _, item := range items {
			if item.ID == requestedID && item.ID != "nooch-demo" {
				active = item.ID
				break
			}
		}
		if active == "" {
			return nil, fmt.Errorf("configured recovery dataset is unavailable in this local installation")
		}
		return &localService{base: NewService(repo), repo: repo, activeID: active}, nil
	}
	// The SQLite repository returns newest first. Keeping the newest existing
	// non-demo dataset preserves the UI's historical default after restart.
	for _, item := range items {
		if item.ID != "nooch-demo" {
			active = item.ID
			break
		}
	}
	return &localService{base: NewService(repo), repo: repo, activeID: active}, nil
}

type localService struct {
	base     Service
	repo     Repository
	mu       sync.Mutex
	activeID string
}

func (s *localService) Create(ctx context.Context, in CreateInput) (Workspace, error) {
	if database.IsTestMode(ctx) {
		return s.base.Create(ctx, in)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeID != "" {
		return s.base.Get(ctx, s.activeID, LocalOwnerSubject)
	}
	in.OwnerSubject = LocalOwnerSubject
	w, err := s.base.Create(ctx, in)
	if err != nil {
		return Workspace{}, err
	}
	s.activeID = w.ID
	return w, nil
}

func (s *localService) List(ctx context.Context, owner string) ([]Workspace, error) {
	if database.IsTestMode(ctx) {
		return s.base.List(ctx, owner)
	}
	if owner != LocalOwnerSubject || s.activeID == "" {
		return []Workspace{}, nil
	}
	w, err := s.base.Get(ctx, s.activeID, LocalOwnerSubject)
	if err != nil {
		return nil, err
	}
	return []Workspace{w}, nil
}

func (s *localService) Get(ctx context.Context, id, owner string) (Workspace, error) {
	if database.IsTestMode(ctx) {
		return s.base.Get(ctx, id, owner)
	}
	if owner != LocalOwnerSubject || id == "" || id != s.activeID {
		return Workspace{}, ErrNotFound{id}
	}
	return s.base.Get(ctx, id, LocalOwnerSubject)
}

// GetLegacyForRecovery permits explicit read-only inspection of a preserved
// non-active dataset. It is intentionally absent from Service so business
// handlers cannot turn a caller-supplied legacy ID into an operating scope.
func (s *localService) GetLegacyForRecovery(ctx context.Context, id string) (Workspace, error) {
	if id == "" || id == s.activeID || id == "nooch-demo" {
		return Workspace{}, ErrNotFound{id}
	}
	return s.repo.Get(ctx, id, LocalOwnerSubject)
}

func (s *service) Create(ctx context.Context, in CreateInput) (Workspace, error) {
	if err := ValidateName(in.Name); err != nil {
		return Workspace{}, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if strings.TrimSpace(in.OwnerSubject) == "" {
		return Workspace{}, fmt.Errorf("owner subject is required")
	}
	return s.repo.Create(ctx, Workspace{ID: uuid.NewString(), Name: in.Name, OwnerSubject: in.OwnerSubject, IdempotencyKey: strings.TrimSpace(in.IdempotencyKey), RequestHash: RequestHash(in.Name)})
}

func (s *service) List(ctx context.Context, owner string) ([]Workspace, error) {
	if owner == "" {
		return nil, fmt.Errorf("owner subject is required")
	}
	return s.repo.List(ctx, owner)
}

func (s *service) Get(ctx context.Context, id, owner string) (Workspace, error) {
	if id == "" {
		return Workspace{}, ErrNotFound{id}
	}
	return s.repo.Get(ctx, id, owner)
}

func RequestHash(name string) string {
	h := sha256.Sum256([]byte(strings.TrimSpace(name)))
	return hex.EncodeToString(h[:])
}
