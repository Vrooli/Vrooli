package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access/access_v1connect"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type phoneAccessManagerTransport struct{ base http.RoundTripper }

func (t phoneAccessManagerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_AUTHZ_ENFORCED"))) {
	case "1", "true", "yes":
		token := strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_OPERATOR_TOKEN"))

		if token != "" {
			clone.Header.Set("Authorization", "Bearer "+token)
		}
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

var phoneDomain = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

type phonePortReview struct {
	Saved   int32  `json:"saved"`
	Current int32  `json:"current"`
	Review  string `json:"review"`
}

// Only a disabled, unclaimed Web Console address can follow a desktop
// restart. Bind the confirmation to the instance, route revision and both ports.
func phonePortChange(route *routesv1.Route, owner string, port int) *phonePortReview {
	if os.Getenv("VROOLI_DESKTOP_MODE") != "true" || route == nil || route.Id == "" || route.LeaseId != "" || route.Enabled || !route.UpdatedAt.IsValid() {
		return nil
	}
	if route.Scenario != "web-console" || route.Source != routesv1.RouteSource_ROUTE_SOURCE_SCENARIO || route.Tier != routesv1.Tier_TIER_LEASED || route.ServiceTarget != "" {
		return nil
	}
	host := route.Subdomain + "." + route.Domain
	if !phoneDomain.MatchString(host) || route.PublicUrl != "https://"+host || port < 1 || port > 65535 || int(route.LocalPort) == port {
		return nil
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("repair:%q:%q:%q:%s:%d:%d", owner, route.Id, host, route.UpdatedAt.AsTime().Format(time.RFC3339Nano), route.LocalPort, port)))
	return &phonePortReview{Saved: route.LocalPort, Current: int32(port), Review: hex.EncodeToString(digest[:])}
}

type phoneAccessResponse struct {
	PortChange     *phonePortReview `json:"portChange,omitempty"`
	ExpiresAt      string           `json:"expiresAt,omitempty"`
	UntilStopped   bool             `json:"untilStopped,omitempty"`
	CleanupPending bool             `json:"cleanupPending,omitempty"`
	Policies       []string         `json:"policies,omitempty"`
	Review         string           `json:"review,omitempty"`
	Address        string           `json:"address,omitempty"`
	CanRegister    bool             `json:"canRegister,omitempty"`
	Protected      bool             `json:"protected"`
	Exposed        bool             `json:"exposed"`
	PublicURL      string           `json:"publicUrl"`
	ManagerURL     string           `json:"managerUrl,omitempty"`
	LeaseID        string           `json:"leaseId,omitempty"`
}

func (s *Server) phoneAccessHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	subject, ok := localOperator(r)
	actor, _ := identity.PrincipalFromContext(r.Context())
	if !ok || actor.Source == identity.SourceUIFailOpen {
		http.Error(w, "local protected access required", http.StatusUnauthorized)
		return
	}
	resolveManager := discovery.ResolveScenarioURLDefault
	resolvePort := discovery.ResolveScenarioPort
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		runtime := discovery.NewResolver(discovery.ResolverConfig{NoCLI: true, CacheTTL: -1, NegativeCacheTTL: -1})
		resolveManager = runtime.ResolveScenarioURLDefault
		resolvePort = runtime.ResolveScenarioPort
	}
	base, err := resolveManager(r.Context(), "tunnel-manager")
	if err != nil {
		http.Error(w, "tunnel manager unavailable", http.StatusServiceUnavailable)
		return
	}
	httpClient := phoneManagerHTTP()
	client := exposureconnect.NewExposureServiceClient(httpClient, base)
	config := configconnect.NewConfigServiceClient(httpClient, base)
	managerURL, _ := discovery.ResolveExternalURL(r.Context(), "tunnel-manager", "localhost")
	s.servePhoneAccess(w, r, subject, managerURL, client, config, routesconnect.NewRoutesServiceClient(httpClient, base), accessconnect.NewAccessServiceClient(httpClient, base), func(ctx context.Context) (int, error) {
		return resolvePort(ctx, "web-console", discovery.UIPortKey)
	})
}

func phoneAccessOwner(subject string) string {
	owner := sha256.Sum256([]byte(subject + "\x00" + os.Getenv("APP_DATA_DIR")))
	return "web-console:" + hex.EncodeToString(owner[:])
}

func (s *Server) servePhoneAccess(w http.ResponseWriter, r *http.Request, subject, managerURL string, client exposureconnect.ExposureServiceClient, config configconnect.ConfigServiceClient, routes routesconnect.RoutesServiceClient, audit accessconnect.AccessServiceClient, uiPort func(context.Context) (int, error)) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	// Bind grants to the verified user and this desktop data directory. A port
	// can change between launches and must be checked separately on every use.
	ownerID := phoneAccessOwner(subject)
	// Prior one-hour grants had no instance identifier. Keep them stoppable
	// by the original local operator, without sharing or extending them.
	legacy := sha256.Sum256([]byte(subject))
	legacyID := "web-console:" + hex.EncodeToString(legacy[:])
	result := phoneAccessResponse{ManagerURL: managerURL}
	savedRoute := func() (*routesv1.Route, error) {
		entries, err := routes.ListRoutes(ctx, connect.NewRequest(&routesv1.ListRoutesRequest{}))
		if err != nil {
			return nil, err
		}
		var found *routesv1.Route
		for _, route := range entries.Msg.Routes {
			if route.Scenario != "web-console" {
				continue
			}
			if found != nil || route.Source == routesv1.RouteSource_ROUTE_SOURCE_EXTERNAL {
				return nil, errors.New("ambiguous route")
			}
			found = route
		}
		return found, nil
	}
	// A binding authenticates the gateway. It says nothing about bypass
	// rules, open subpaths, the intended recipients or the actual public origin.
	verify := func(route *routesv1.Route, published bool) {
		if route == nil || route.ServiceTarget != "" || route.Enabled != published || route.Tier != routesv1.Tier_TIER_LEASED || route.Source != routesv1.RouteSource_ROUTE_SOURCE_SCENARIO {
			return
		}
		port, err := uiPort(ctx)
		if err == nil && !published {
			if repair := phonePortChange(route, ownerID, port); repair != nil {
				result.PortChange = repair
				result.Address = route.PublicUrl
				return
			}
		}
		host := route.Subdomain + "." + route.Domain
		if err != nil || port < 1 || port > 65535 || int(route.LocalPort) != port || !phoneDomain.MatchString(host) || route.PublicUrl != "https://"+host {
			return
		}
		result.Address = route.PublicUrl
		binding, err := config.GetAuthenticationBinding(ctx, connect.NewRequest(&configv1.GetAuthenticationBindingRequest{Scenario: "web-console", Hostname: host, PreviewLease: !published}))
		if err != nil || binding.Msg.Binding.GetAudience() == "" || binding.Msg.Binding.GetTeamDomain() == "" {
			return
		}
		report, err := audit.AuditAccess(ctx, connect.NewRequest(&accessv1.AuditAccessRequest{}))
		if err != nil {
			return
		}
		const asks = accessv1.SignInState_SIGN_IN_STATE_ASKS
		for _, finding := range report.Msg.Findings {
			if finding.Hostname != host || finding.Scenario != "web-console" || !finding.InManifest || finding.Published != published {
				continue
			}
			setup := finding.GetSetup()
			if finding.State != asks || setup.GetState() != asks || len(setup.GetOpenPaths()) != 0 || finding.DeclaredPublic != nil || finding.Closure != nil || published && finding.Outside.GetState() != asks {
				return
			}
			result.Policies = setup.GetApplication().GetPolicies()
			if len(result.Policies) == 0 {
				return
			}
			result.Protected = true
			digest := sha256.Sum256([]byte(fmt.Sprintf("%q:%q:%d:%q:%q:%q", ownerID, host, port, binding.Msg.Binding.TeamDomain, binding.Msg.Binding.Audience, result.Policies)))
			result.Review = hex.EncodeToString(digest[:])
			return
		}
	}
	ownedLease := func(id string) (*exposurev1.Lease, error) {
		leases, err := client.ListLeases(ctx, connect.NewRequest(&exposurev1.ListLeasesRequest{}))
		if err != nil {
			return nil, err
		}
		for _, l := range leases.Msg.Leases {
			if l.Scenario == "web-console" && (l.RequestedBy == ownerID || l.RequestedBy == legacyID) && (id == "" || id == l.Id) && (l.Status == exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE || l.Status == exposurev1.LeaseStatus_LEASE_STATUS_CLOSING) {
				return l, nil
			}
		}
		return nil, nil
	}
	if r.Method == http.MethodGet {
		lease, err := ownedLease("")
		if err != nil {
			http.Error(w, "lease lookup failed", http.StatusBadGateway)
			return
		}
		if lease != nil {
			result.LeaseID = lease.Id
			result.UntilStopped = lease.UntilStopped
			if lease.ExpiresAt != nil {
				result.ExpiresAt = lease.ExpiresAt.AsTime().Format(time.RFC3339)
			}
			result.CleanupPending = s.remoteStreams.stopping(lease.Id) || lease.Status == exposurev1.LeaseStatus_LEASE_STATUS_CLOSING || !lease.UntilStopped && !lease.ExpiresAt.AsTime().After(time.Now())
		}
		current, err := client.IsExposed(ctx, connect.NewRequest(&exposurev1.IsExposedRequest{Scenario: "web-console"}))
		route, routeErr := savedRoute()
		if err != nil || routeErr != nil {
			if lease == nil {
				http.Error(w, "cannot confirm access", http.StatusBadGateway)
				return
			}
		} else {
			result.Exposed = current.Msg.Exposed || route.GetEnabled()
			result.CanRegister = route == nil && !result.Exposed && lease == nil
			if !result.Exposed && lease == nil {
				verify(route, false)
			} else if lease != nil && lease.RequestedBy == ownerID && !result.CleanupPending && current.Msg.Exposed && route != nil && route.PublicUrl == current.Msg.PublicUrl && route.LeaseId == lease.Id {
				verify(route, true)
				if result.Protected {
					result.PublicURL = route.PublicUrl
				}
			}
		}
	} else {
		var body struct {
			Review       string     `json:"review"`
			Hours        int        `json:"hours"`
			UntilStopped bool       `json:"untilStopped"`
			ExpiresAt    *time.Time `json:"expiresAt"`
			Action       string     `json:"action"`
			Domain       string     `json:"domain,omitempty"`
			LeaseID      string     `json:"leaseId,omitempty"`
		}
		dec := json.NewDecoder(io.LimitReader(r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		switch body.Action {
		case "repair":
			route, routeErr := savedRoute()
			current, exposedErr := client.IsExposed(ctx, connect.NewRequest(&exposurev1.IsExposedRequest{Scenario: "web-console"}))
			lease, leaseErr := ownedLease("")
			port, portErr := uiPort(ctx)
			repair := phonePortChange(route, ownerID, port)
			if routeErr != nil || exposedErr != nil || current.Msg.Exposed || leaseErr != nil || lease != nil || portErr != nil || repair == nil || body.Review != repair.Review {
				http.Error(w, "review the current address first", http.StatusConflict)
				return
			}
			updated, err := routes.UpdateRoute(ctx, connect.NewRequest(&routesv1.UpdateRouteRequest{Id: route.Id, LocalPort: repair.Current, ExpectedUpdatedAt: route.UpdatedAt}))
			if err != nil || updated.Msg.Route == nil || updated.Msg.Route.Enabled || updated.Msg.Route.PublicUrl != route.PublicUrl || updated.Msg.Route.LocalPort != repair.Current {
				http.Error(w, "refresh the saved address", http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case "register":
			domain := strings.ToLower(strings.TrimSpace(body.Domain))
			if len(domain) > 241 || !phoneDomain.MatchString(domain) {
				http.Error(w, "enter a domain without a protocol or path", http.StatusBadRequest)
				return
			}
			route, err := savedRoute()
			if err != nil || route != nil {
				http.Error(w, "check existing routes first", http.StatusConflict)
				return
			}
			port, err := uiPort(ctx)
			if err != nil || port < 1 || port > 65535 {
				http.Error(w, "cannot find Web Console port", http.StatusServiceUnavailable)
				return
			}
			disabled := false
			_, err = routes.CreateRoute(ctx, connect.NewRequest(&routesv1.CreateRouteRequest{
				Scenario: "web-console", Subdomain: "web-console", Domain: domain, LocalPort: int32(port),
				Tier: routesv1.Tier_TIER_LEASED, Source: routesv1.RouteSource_ROUTE_SOURCE_SCENARIO, Enabled: &disabled,
			}))
			if err != nil {
				http.Error(w, "could not save address", http.StatusBadGateway)
				return
			}
			result.Address = "https://web-console." + domain
			result.ManagerURL = managerURL
		case "disable", "edit", "enable":
			var lease *exposurev1.Lease
			if body.Action != "enable" {
				if body.LeaseID == "" {
					http.Error(w, "leaseId required", http.StatusBadRequest)
					return
				}
				var err error
				lease, err = ownedLease(body.LeaseID)
				if err != nil {
					http.Error(w, "lease lookup failed", http.StatusBadGateway)
					return
				}
				if lease == nil {
					http.Error(w, "owned lease not found", http.StatusNotFound)
					return
				}
			}
			if body.Action == "disable" {
				s.remoteStreams.stop(lease.Id)
				revoked, err := client.RevokeLease(ctx, connect.NewRequest(&exposurev1.RevokeLeaseRequest{LeaseId: lease.Id}))
				if err != nil || !revoked.Msg.Retracted {
					http.Error(w, "cleanup not confirmed", http.StatusBadGateway)
					return
				}
				break
			}
			editing := lease != nil
			current, err := client.IsExposed(ctx, connect.NewRequest(&exposurev1.IsExposedRequest{Scenario: "web-console"}))
			if err != nil || current.Msg.Exposed != editing {
				http.Error(w, "refresh access before continuing", http.StatusConflict)
				return
			}
			route, err := savedRoute()
			if err != nil || route == nil || editing && (s.remoteStreams.stopping(lease.Id) || lease.RequestedBy != ownerID || route.LeaseId != lease.Id || current.Msg.PublicUrl != route.PublicUrl || lease.Status != exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE) {
				http.Error(w, "refresh address", http.StatusConflict)
				return
			}
			verify(route, editing)
			if !result.Protected || result.Review != body.Review {
				http.Error(w, "review sign-in protection first", http.StatusPreconditionFailed)
				return
			}
			var end *timestamppb.Timestamp
			switch {
			case body.Hours == 0 && body.UntilStopped && body.ExpiresAt == nil:
			case body.Hours == 0 && !body.UntilStopped && body.ExpiresAt != nil && body.ExpiresAt.After(time.Now()):
				end = timestamppb.New(*body.ExpiresAt)
			case (body.Hours == 1 || body.Hours == 8 || body.Hours == 24) && !body.UntilStopped && body.ExpiresAt == nil:
			default:
				http.Error(w, "choose one duration", http.StatusBadRequest)
				return
			}
			ttl := int64(body.Hours) * 3600
			if editing {
				_, err = client.ExtendLease(ctx, connect.NewRequest(&exposurev1.ExtendLeaseRequest{LeaseId: lease.Id, TtlSeconds: ttl, ExpiresAt: end, UntilStopped: body.UntilStopped}))
			} else {
				_, err = client.Expose(ctx, connect.NewRequest(&exposurev1.ExposeRequest{Scenario: "web-console", TtlSeconds: ttl, RequestedBy: ownerID, ExpiresAt: end, UntilStopped: body.UntilStopped}))
			}
			if err != nil {
				http.Error(w, "access change failed", http.StatusBadGateway)
				return
			}
			// Never share an address from a write receipt. A fresh read must
			// confirm the published address from outside.
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			http.Error(w, "action must be register, repair, enable, edit or disable", http.StatusBadRequest)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil && !errors.Is(err, context.Canceled) {
		return
	}
}
