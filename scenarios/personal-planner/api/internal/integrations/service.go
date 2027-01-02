package integrations

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

type Service interface {
	List(context.Context) ([]Connection, error)
	CreateFixture(context.Context, string) (Connection, error)
	Sync(context.Context, SyncInput) (Connection, error)
	Disconnect(context.Context, SyncInput) (Connection, error)
	RefreshIfDue(context.Context) error
}

type service struct {
	repo     Repository
	provider *ProviderConfig
}

func NewService(repo Repository) Service { return &service{repo: repo} }

func NewProviderService(repo Repository, provider ProviderConfig) Service {
	return &service{repo: repo, provider: &provider}
}

func (s *service) List(ctx context.Context) ([]Connection, error) {
	items, err := s.repo.List(ctx)
	if err != nil || s.provider == nil || !s.provider.Enabled(ctx) {
		return items, err
	}
	for _, item := range items {
		if item.ID == googleConnectionID {
			return items, nil
		}
	}
	return append(items, configuredGoogleConnection()), nil
}

func (s *service) CreateFixture(ctx context.Context, name string) (Connection, error) {
	if strings.TrimSpace(name) == "" {
		name = "Observatory sample calendar"
	}
	return s.repo.CreateFixture(ctx, strings.TrimSpace(name))
}

func (s *service) Sync(ctx context.Context, in SyncInput) (Connection, error) {
	if strings.TrimSpace(in.ID) == "" {
		return Connection{}, ErrInvalid{"id", "required"}
	}
	if in.ExpectedRevision <= 0 {
		return Connection{}, ErrInvalid{"expected_revision", "must be positive"}
	}
	row, err := s.repo.get(ctx, in.ID)
	if errors.As(err, new(ErrNotFound)) && in.ID == googleConnectionID && s.provider != nil && s.provider.Enabled(ctx) {
		row, err = configuredGoogleConnection(), nil
	}
	if err != nil {
		return Connection{}, err
	}
	if row.Revision != in.ExpectedRevision {
		return Connection{}, ErrConflict{in.ID}
	}
	if row.SourceKind == "provider" {
		return s.refreshProvider(ctx, in, row, false)
	}
	return s.repo.SyncFixture(ctx, in)
}

// RefreshIfDue is called only by the server-owned bound workspace worker.
func (s *service) RefreshIfDue(ctx context.Context) error {
	if database.IsTestMode(ctx) || s.provider == nil || !s.provider.Enabled(ctx) {
		return nil
	}
	row, err := s.repo.get(ctx, googleConnectionID)
	if errors.As(err, new(ErrNotFound)) {
		row, err = configuredGoogleConnection(), nil
	}
	if err != nil || row.SourceKind != "provider" || row.Status == "disconnected" || row.Status == "reauth_required" {
		return err
	}
	if row.Status == "synced" && !row.LastSyncAt.IsZero() && s.provider.Now().Before(row.LastSyncAt.Add(refreshInterval)) {
		return nil
	}
	_, err = s.refreshProvider(ctx, SyncInput{ID: row.ID, ExpectedRevision: row.Revision}, row, true)
	if errors.As(err, new(ErrConflict)) {
		return nil // A manual refresh or disconnect won the owner revision.
	}
	return err
}

func (s *service) refreshProvider(ctx context.Context, in SyncInput, row Connection, automatic bool) (Connection, error) {
	if in.ID != googleConnectionID || s.provider == nil || !s.provider.Enabled(ctx) || database.IsTestMode(ctx) {
		return Connection{}, ErrNotFound{in.ID}
	}
	lease, err := s.repo.claimProviderRefresh(ctx, automatic, s.provider.Now().Unix(), in.ExpectedRevision)
	if err != nil {
		return Connection{}, err
	}
	if lease.token == "" {
		if automatic {
			return Connection{}, nil
		}
		return Connection{}, ErrConflict{in.ID}
	}
	defer func() { _ = s.repo.releaseProviderRefresh(ctx, lease.token) }()
	lease.previousStatus = row.Status
	lease.previousFresh = row.Status == "synced" && s.provider.Now().Before(row.LastSyncAt.Add(2*refreshInterval))
	return s.syncProvider(ctx, in, row, lease)
}

const refreshInterval = 15 * time.Minute

func (s *service) Disconnect(ctx context.Context, in SyncInput) (Connection, error) {
	if strings.TrimSpace(in.ID) == "" {
		return Connection{}, ErrInvalid{"id", "required"}
	}
	if in.ExpectedRevision <= 0 {
		return Connection{}, ErrInvalid{"expected_revision", "must be positive"}
	}
	configuredProvider := in.ID == googleConnectionID && s.provider != nil && s.provider.Enabled(ctx) && !database.IsTestMode(ctx)
	return s.repo.Disconnect(ctx, in, configuredProvider)
}
