package settings

import (
	"context"
	"errors"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

var ErrDenied = errors.New("Mail settings access denied")

type Service struct{ Repository Repository }

func authorize(ctx context.Context, capability string) error {
	human, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !human.IsHuman() || human.Source == "" || human.Source == identity.SourceUnknown || human.Source == identity.SourceUIFailOpen || (!human.ExpiresAt.IsZero() && !time.Now().Before(human.ExpiresAt)) {
		return ErrDenied
	}
	actor, err := authn.RequireCapability(ctx, capability)
	if err != nil || actor.Kind != human.Kind || actor.Source != human.Source || actor.Subject != human.Subject || actor.Issuer != human.Issuer {
		return ErrDenied
	}
	return nil
}
func (s Service) Get(ctx context.Context) (Policy, error) {
	if s.Repository == nil || authorize(ctx, "vrooli-mail:read") != nil {
		return Policy{}, ErrDenied
	}
	p, err := s.Repository.Read(ctx)
	if err != nil {
		return Policy{}, err
	}
	if authorize(ctx, "vrooli-mail:read") != nil {
		return Policy{}, ErrDenied
	}
	return p, nil
}
func (s Service) Update(ctx context.Context, p Policy, revision int64) (Policy, error) {
	if s.Repository == nil || authorize(ctx, "vrooli-mail:destructive") != nil {
		return Policy{}, ErrDenied
	}
	return s.Repository.Update(ctx, p, revision)
}
