package access

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

var (
	ErrIdentityRequired = errors.New("verified corpus identity required")
	ErrDenied           = errors.New("corpus access denied")
	ErrExpired          = errors.New("corpus authorization expired")
	ErrInvalid          = errors.New("invalid corpus access policy")
)

type Service struct {
	repository Repository
	now        func() time.Time
}

func NewService(repository Repository, now func() time.Time) *Service {
	return &Service{repository: repository, now: now}
}

func (p Policy) validate() error {
	if !validID(p.Owner) || len(p.Grants) > 256 {
		return fmt.Errorf("%w: owner or grant count", ErrInvalid)
	}
	switch p.Mode {
	case Local:
		if p.Tenant != "" || p.Owner != LocalOwner || p.OwnerProvider != "" || p.OwnerIssuer != "" || p.OwnerRealm != "" || !p.ValidUntil.IsZero() {
			return fmt.Errorf("%w: local policy requires the installation owner, without a tenant or snapshot expiry", ErrInvalid)
		}
	case Team:
		if !validID(p.Tenant) || p.Owner == LocalOwner || !validHumanBinding(p.OwnerProvider, p.OwnerIssuer, p.OwnerRealm) || p.ValidUntil.IsZero() {
			return fmt.Errorf("%w: team policy requires a tenant, verified owner, and snapshot expiry", ErrInvalid)
		}
	default:
		return fmt.Errorf("%w: unknown access mode", ErrInvalid)
	}
	seen := make(map[[5]string]struct{}, len(p.Grants))
	for _, g := range p.Grants {
		if !validID(g.Subject) || len(g.Permissions) == 0 || len(g.Permissions) > 4 {
			return fmt.Errorf("%w: invalid grantee or permission count", ErrInvalid)
		}
		switch identity.ActorKind(g.Kind) {
		case identity.ActorHuman:
			if !validHumanBinding(g.Provider, g.Issuer, g.Realm) {
				return fmt.Errorf("%w: unsupported human identity provider", ErrInvalid)
			}
		case identity.ActorAgent:
			if g.Provider != string(identity.SourceAgentProvenance) || g.Issuer != "" || g.Realm != "" {
				return fmt.Errorf("%w: agent grants require Agent Manager provenance", ErrInvalid)
			}
		default:
			return fmt.Errorf("%w: unsupported grant principal kind", ErrInvalid)
		}
		key := [5]string{g.Kind, g.Provider, g.Issuer, g.Realm, g.Subject}
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("%w: duplicate grantee", ErrInvalid)
		}
		seen[key] = struct{}{}
		for _, permission := range g.Permissions {
			switch permission {
			case Read, Append, Manage, Audit:
			default:
				return fmt.Errorf("%w: unknown corpus permission", ErrInvalid)
			}
		}
	}
	return nil
}

func validHumanBinding(provider, issuer, realm string) bool {
	return (provider == string(identity.SourceScenarioAuthenticator) || provider == string(identity.SourceCloudflareAccess)) &&
		validID(issuer) && (realm == "" || validID(realm))
}

func validID(value string) bool {
	return value != "" && len(value) <= 256 && strings.TrimSpace(value) == value && !strings.ContainsAny(value, "\r\n\x00")
}

func (s *Service) Current(ctx context.Context, scope string) (Snapshot, error) {
	return s.repository.Current(ctx, scope)
}

// Replace records a full operator policy revision using optimistic concurrency.
func (s *Service) Replace(ctx context.Context, scope string, next Policy, expected int64, actor, reason string) (int64, error) {
	if !validID(scope) || !validID(actor) || strings.TrimSpace(reason) == "" || len(reason) > 1024 || expected < 0 || expected == 1<<63-1 {
		return 0, fmt.Errorf("%w: scope, actor, revision and reason are required", ErrInvalid)
	}
	if err := next.validate(); err != nil {
		return 0, err
	}
	now := s.now()
	if next.Mode == Team && !now.Before(next.ValidUntil) {
		return 0, fmt.Errorf("%w: team snapshot must expire in the future", ErrInvalid)
	}
	current, err := s.repository.Current(ctx, scope)
	if err != nil {
		return 0, err
	}
	if current.Revision != expected {
		return 0, ErrConflict
	}
	// A corpus remains in its original tenant for the lifetime of its evidence.
	// Share evidence across tenants by publishing or importing a new artifact.
	if current.Mode == Team && (next.Mode != Team || current.Tenant != next.Tenant) {
		return 0, fmt.Errorf("%w: team corpus tenancy is immutable", ErrInvalid)
	}
	return s.repository.Replace(ctx, scope, next, expected, actor, reason, now)
}

// Authorize uses one durable corpus snapshot, after principal verification at
// ingress. Any agent needs both a live platform operation grant and a corpus
// grant assigned to its exact run. Owner subjects never grant agent membership.
func (s *Service) Authorize(ctx context.Context, scope string, operation string, permission Permission, private bool) (Snapshot, error) {
	principal, authenticated := identity.PrincipalFromContext(ctx)
	verified := authenticated && principal.IsVerified() && principal.Source != identity.SourceUIFailOpen && principal.Source != identity.SourcePersonalLocal
	now := s.now()
	verified = verified && (principal.ExpiresAt.IsZero() || now.Before(principal.ExpiresAt))
	if !private && !verified {
		return Snapshot{}, ErrIdentityRequired
	}
	snap, err := s.repository.Current(ctx, scope)
	if errors.Is(err, ErrUnknownScope) {
		return Snapshot{}, ErrDenied
	}
	if err != nil {
		return Snapshot{}, err
	}
	if private && snap.Mode == Local {
		return snap, nil
	}
	if !verified {
		return Snapshot{}, ErrIdentityRequired
	}
	var boundGrantExpiry time.Time
	allowed := snap.Mode == Team && principal.IsHuman() && principal.Subject == snap.Owner && string(principal.Source) == snap.OwnerProvider && principal.Issuer == snap.OwnerIssuer && principal.Realm == snap.OwnerRealm
	if !allowed {
		for _, grant := range snap.Grants {
			if grant.Kind != string(principal.Kind) || grant.Provider != string(principal.Source) || grant.Issuer != principal.Issuer || grant.Realm != principal.Realm || grant.Subject != principal.Subject || (!grant.ExpiresAt.IsZero() && !now.Before(grant.ExpiresAt)) {
				continue
			}
			for _, granted := range grant.Permissions {
				if granted == permission {
					allowed = true
					boundGrantExpiry = grant.ExpiresAt
					break
				}
			}
		}
	}
	if !allowed {
		return Snapshot{}, ErrDenied
	}
	if !snap.ValidUntil.IsZero() && !now.Before(snap.ValidUntil) {
		return Snapshot{}, ErrExpired
	}
	capability := "source-ledger:read"
	switch permission {
	case Read:
		operation = "ledger.read"
	case Append:
		operation = "ledger.append"
		capability = "source-ledger:write"
	case Manage:
		capability = "source-ledger:write"
	}
	if permission == Manage && (operation == publicationPublish || operation == publicationWithdraw) {
		capability = "source-ledger:destructive"
	}
	_, operationGrant, err := authn.AdmitOperation(ctx, capability, operation, "source-ledger:corpus/"+scope)
	if err != nil {
		if errors.Is(err, authn.ErrOperation) {
			return Snapshot{}, err
		}
		return Snapshot{}, ErrDenied
	}
	snap.authorizationExpiresAt = earliestExpiry(snap.ValidUntil, principal.ExpiresAt, boundGrantExpiry)
	if operationGrant != nil {
		snap.authorizationExpiresAt = earliestExpiry(snap.authorizationExpiresAt, operationGrant.ExpiresAt)
	}
	return snap, nil
}

func earliestExpiry(values ...time.Time) time.Time {
	var earliest time.Time
	for _, value := range values {
		if !value.IsZero() && (earliest.IsZero() || value.Before(earliest)) {
			earliest = value
		}
	}
	return earliest
}
