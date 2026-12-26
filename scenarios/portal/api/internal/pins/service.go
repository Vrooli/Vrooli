package pins

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

var scenarioIdentity = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

var ErrInvalidPin = errors.New("invalid application pin")

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{repo: repo, now: now}
}

func (s *Service) List(ctx context.Context, owner string) ([]string, error) {
	if !validOwner(owner) {
		return nil, ErrInvalidPin
	}
	return s.repo.List(ctx, owner)
}

func (s *Service) Set(ctx context.Context, owner, scenario string, pinned bool) ([]string, error) {
	if !validOwner(owner) || strings.TrimSpace(scenario) != scenario || scenario == "portal" || !scenarioIdentity.MatchString(scenario) {
		return nil, ErrInvalidPin
	}
	if err := s.repo.Set(ctx, owner, scenario, pinned, s.now().UTC()); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, owner)
}

func validOwner(owner string) bool {
	return strings.TrimSpace(owner) == owner && owner != "" && len(owner) <= 256
}
