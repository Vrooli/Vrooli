package routes

import (
	"cmp"
	"context"
	"net/url"
	"os"
	"regexp"
	"strings"
)

// dnsLabel matches a single valid DNS label (RFC 1123): 1-63 chars,
// lowercase alphanumerics and hyphens, not starting or ending with a
// hyphen. Subdomains must be valid labels or Cloudflare ingress rejects
// them.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Service is the application-layer surface the routes handlers depend on.
// Owns validation, default substitution, and cross-handler policy. The
// handler is intentionally thin around it: decode → call service →
// translate errors.
type Service interface {
	// Create validates in and persists a route. Subdomain (valid DNS
	// label), scenario, and local_port (1-65535) are required; domain
	// defaults to VROOLI_TUNNEL_DOMAIN, health_path to DefaultHealthPath, tier
	// to TierLeased, enabled to true. Returns ErrInvalidRoute on
	// validation failure or ErrRouteConflict when the subdomain is taken.
	Create(ctx context.Context, in CreateInput) (Route, error)

	// Get is a thin pass-through; ErrRouteNotFound propagates verbatim.
	Get(ctx context.Context, id string) (Route, error)

	// GetBySubdomain returns the route for a subdomain or ErrRouteNotFound.
	// Used by adopt to detect a collision / known scenario before creating.
	GetBySubdomain(ctx context.Context, subdomain string) (Route, error)

	// List returns routes ordered by subdomain, optionally filtered by tier.
	List(ctx context.Context, tier Tier) ([]Route, error)

	// Update applies a partial update to the route with the given ID.
	Update(ctx context.Context, id string, in UpdateInput) (Route, error)

	// Delete removes a route by ID; returns false when the ID did not exist.
	Delete(ctx context.Context, id string) (bool, error)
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

func (s *service) Create(ctx context.Context, in CreateInput) (Route, error) {
	subdomain := strings.TrimSpace(in.Subdomain)
	if subdomain == "" {
		return Route{}, ErrInvalidRoute{Field: "subdomain", Reason: "required"}
	}
	if !dnsLabel.MatchString(subdomain) {
		return Route{}, ErrInvalidRoute{Field: "subdomain", Reason: "must be a valid DNS label (lowercase alphanumerics and hyphens, 1-63 chars)"}
	}

	r := Route{
		Subdomain:      subdomain,
		Domain:         cmp.Or(strings.TrimSpace(in.Domain), strings.TrimSpace(os.Getenv("VROOLI_TUNNEL_DOMAIN"))),
		Scenario:       strings.TrimSpace(in.Scenario),
		Tier:           cmp.Or(in.Tier, TierLeased),
		LeaseID:        strings.TrimSpace(in.LeaseID),
		HealthPath:     orDefault(in.HealthPath, DefaultHealthPath),
		Source:         cmp.Or(in.Source, SourceScenario),
		PublicExposure: NormalizePublicExposure(in.PublicExposure),
		Enabled:        in.Enabled == nil || *in.Enabled,
	}
	if err := setDestination(&r, in); err != nil {
		return Route{}, err
	}
	if r.Domain == "" {
		return Route{}, ErrInvalidRoute{Field: "domain", Reason: "required (set the route domain or VROOLI_TUNNEL_DOMAIN)"}
	}
	return s.repo.Create(ctx, r)
}

// A saved scenario can defer port assignment until the broker starts access.
// External apps use an explicit URL and need no scenario port.
func setDestination(r *Route, in CreateInput) error {
	if r.Source == SourceExternal {
		r.ServiceTarget = strings.TrimSpace(in.ServiceTarget)
		return validateTarget(r.ServiceTarget)
	}
	if r.Scenario == "" {
		return ErrInvalidRoute{Field: "scenario", Reason: "required"}
	}
	if in.LocalPort == 0 && !r.Enabled {
		return nil
	}
	r.LocalPort = in.LocalPort
	return validatePort(r.LocalPort)
}

func validatePort(port int) error {
	if port < 1 || port > 65535 {
		return ErrInvalidRoute{Field: "local_port", Reason: "must be between 1 and 65535"}
	}
	return nil
}

func validateTarget(target string) error {
	if !validServiceTarget(target) {
		return ErrInvalidRoute{Field: "service_target", Reason: "must be an absolute http(s) URL (e.g. http://127.0.0.1:9000)"}
	}
	return nil
}

func (s *service) Get(ctx context.Context, id string) (Route, error) {
	return s.repo.Get(ctx, id)
}

func (s *service) GetBySubdomain(ctx context.Context, subdomain string) (Route, error) {
	return s.repo.GetBySubdomain(ctx, subdomain)
}

func (s *service) List(ctx context.Context, tier Tier) ([]Route, error) {
	return s.repo.List(ctx, tier)
}

func (s *service) Update(ctx context.Context, id string, in UpdateInput) (Route, error) {
	existing, err := s.repo.Get(ctx, id)
	if err != nil {
		return Route{}, err
	}

	if in.ExpectedUpdatedAt != nil && !existing.UpdatedAt.Equal(*in.ExpectedUpdatedAt) {
		return Route{}, ErrInvalidRoute{Field: "expected_updated_at", Reason: "address changed since review"}
	}
	if err := applyOwnership(&existing, in); err != nil {
		return Route{}, err
	}
	if err := applyAddress(&existing, in); err != nil {
		return Route{}, err
	}
	if err := applyDestination(&existing, in); err != nil {
		return Route{}, err
	}
	return s.repo.Update(ctx, existing)
}

// Only the broker supplies LeaseID. An empty ID releases the address after
// withdrawal, while a different nonempty ID must never replace its owner.
func applyOwnership(r *Route, in UpdateInput) error {
	if in.LeaseID != nil {
		next := *in.LeaseID
		if r.LeaseID != "" && next != "" && next != r.LeaseID {
			return ErrInvalidRoute{Field: "lease_id", Reason: "another grant owns this address"}
		}
		r.LeaseID = next
		return nil
	}
	if needsOwnerProof(*r, in) {
		return ErrInvalidRoute{Field: "enabled", Reason: "verify the local app owner through Expose before sharing this address"}
	}
	if r.LeaseID != "" {
		return ErrInvalidRoute{Field: "lease_id", Reason: "stop remote access before changing the address"}
	}
	return nil
}

func needsOwnerProof(r Route, in UpdateInput) bool {
	if r.Source != SourceExternal && in.Source != SourceExternal {
		return false
	}
	enable := in.Enabled != nil && *in.Enabled
	retarget := r.Enabled && in.ServiceTarget != "" && in.ServiceTarget != r.ServiceTarget
	return enable || retarget
}

func applyAddress(r *Route, in UpdateInput) error {
	if v := strings.TrimSpace(in.Subdomain); v != "" {
		if !dnsLabel.MatchString(v) {
			return ErrInvalidRoute{Field: "subdomain", Reason: "must be a valid DNS label"}
		}
		r.Subdomain = v
	}
	r.Scenario = cmp.Or(strings.TrimSpace(in.Scenario), r.Scenario)
	r.Domain = cmp.Or(strings.TrimSpace(in.Domain), r.Domain)
	r.HealthPath = cmp.Or(strings.TrimSpace(in.HealthPath), r.HealthPath)
	r.Tier = cmp.Or(in.Tier, r.Tier)
	if in.PublicExposure != "" {
		r.PublicExposure = NormalizePublicExposure(in.PublicExposure)
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	return nil
}

func applyDestination(r *Route, in UpdateInput) error {
	if in.LocalPort != 0 {
		if err := validatePort(in.LocalPort); err != nil {
			return err
		}
		r.LocalPort = in.LocalPort
	}
	r.Source = cmp.Or(in.Source, r.Source)
	if v := strings.TrimSpace(in.ServiceTarget); v != "" {
		if err := validateTarget(v); err != nil {
			return err
		}
		r.ServiceTarget = v
	}
	if r.Source == SourceExternal {
		if !validServiceTarget(r.ServiceTarget) {
			return ErrInvalidRoute{Field: "service_target", Reason: "external routes require an absolute http(s) URL target"}
		}
	} else if r.Enabled && r.LocalPort == 0 {
		return ErrInvalidRoute{Field: "local_port", Reason: "resolve a port before publishing"}
	}
	return nil
}

// validServiceTarget reports whether target is an absolute http(s) URL with a
// host — the shape an external route forwards to.
func validServiceTarget(target string) bool {
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (s *service) Delete(ctx context.Context, id string) (bool, error) {
	return s.repo.Delete(ctx, id)
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}
