package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	routesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes"
	routesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/routes/routes_v1connect"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
)

const phoneAccessTTL = time.Hour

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

type phoneAccessResponse struct {
	Address     string `json:"address,omitempty"`
	CanRegister bool   `json:"canRegister,omitempty"`
	Protected   bool   `json:"protected"`
	Exposed     bool   `json:"exposed"`
	PublicURL   string `json:"publicUrl"`
	ManagerURL  string `json:"managerUrl,omitempty"`
	LeaseID     string `json:"leaseId,omitempty"`
}

// Authentication is established by Web Console's shared auth middleware. The
// loopback peer check keeps this operator action on the local proxy boundary.
func phoneAccessAuthorization(r *http.Request) (string, bool) {
	principal, ok := identity.PrincipalFromContext(r.Context())
	if !ok || !principal.IsHuman() || r.TLS != nil {
		return "", false
	}
	remote, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || net.ParseIP(remote) == nil || !net.ParseIP(remote).IsLoopback() {
		return "", false
	}
	for _, header := range []string{"Forwarded", "Cf-Access-Jwt-Assertion", "CF-Connecting-IP", "X-Forwarded-For"} {
		for _, value := range r.Header.Values(header) {
			if header != "X-Forwarded-For" || !net.ParseIP(strings.TrimSpace(value)).IsLoopback() {
				return "", false
			}
		}
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) {
			return "", false
		}
	}
	if strings.TrimSpace(principal.Subject) == "" {
		return "", false
	}
	return principal.Subject, true
}

func (s *Server) phoneAccessHandler(w http.ResponseWriter, r *http.Request) {
	subject, ok := phoneAccessAuthorization(r)
	if !ok {
		http.Error(w, "local protected access required", http.StatusUnauthorized)
		return
	}
	base, err := discovery.ResolveScenarioURLDefault(r.Context(), "tunnel-manager")
	if err != nil {
		http.Error(w, "tunnel manager unavailable", http.StatusServiceUnavailable)
		return
	}
	httpClient := &http.Client{Transport: phoneAccessManagerTransport{base: http.DefaultTransport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	client := exposureconnect.NewExposureServiceClient(httpClient, base)
	config := configconnect.NewConfigServiceClient(httpClient, base)
	managerURL, _ := discovery.ResolveExternalURL(r.Context(), "tunnel-manager", "localhost")
	servePhoneAccess(w, r, subject, managerURL, client, config, routesconnect.NewRoutesServiceClient(httpClient, base), func(ctx context.Context) (int, error) {
		return discovery.ResolveScenarioPort(ctx, "web-console", discovery.UIPortKey)
	})
}

func servePhoneAccess(w http.ResponseWriter, r *http.Request, subject, managerURL string, client exposureconnect.ExposureServiceClient, config configconnect.ConfigServiceClient, routes routesconnect.RoutesServiceClient, uiPort func(context.Context) (int, error)) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	owner := sha256.Sum256([]byte(subject))
	ownerID := "web-console:" + hex.EncodeToString(owner[:])
	// A lease enables ingress. Verify a Cloudflare Access application exists
	// for the configured route before inviting a phone or requesting a lease.
	protected := func(preview bool) bool {
		resp, err := config.GetAuthenticationBinding(ctx, connect.NewRequest(&configv1.GetAuthenticationBindingRequest{Scenario: "web-console", PreviewLease: preview}))
		return err == nil && resp.Msg.GetBinding().GetAudience() != "" && resp.Msg.GetBinding().GetTeamDomain() != ""
	}
	var result phoneAccessResponse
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
	if r.Method == http.MethodGet {
		resp, callErr := client.IsExposed(ctx, connect.NewRequest(&exposurev1.IsExposedRequest{Scenario: "web-console"}))
		if callErr != nil {
			http.Error(w, "tunnel manager query failed", http.StatusBadGateway)
			return
		}
		if resp.Msg.GetExposed() {
			result.Protected = protected(false)
		} else if route, err := savedRoute(); err == nil {
			result.CanRegister = route == nil
			if route != nil {
				result.Address = route.PublicUrl
				result.Protected = protected(true)
			}
		}
		result.Exposed, result.PublicURL, result.ManagerURL = resp.Msg.GetExposed(), resp.Msg.GetPublicUrl(), managerURL
		leases, callErr := client.ListLeases(ctx, connect.NewRequest(&exposurev1.ListLeasesRequest{Status: exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE}))
		if callErr == nil {
			for _, lease := range leases.Msg.GetLeases() {
				if lease.GetScenario() == "web-console" && lease.GetRequestedBy() == ownerID {
					result.LeaseID = lease.GetId()
					break
				}
			}
		}
	} else {
		var body struct {
			Action  string `json:"action"`
			Domain  string `json:"domain,omitempty"`
			LeaseID string `json:"leaseId,omitempty"`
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
		case "enable":
			if !protected(true) {
				http.Error(w, "configure a protected Web Console route first", http.StatusPreconditionFailed)
				return
			}
			current, err := client.IsExposed(ctx, connect.NewRequest(&exposurev1.IsExposedRequest{Scenario: "web-console"}))
			if err != nil || current.Msg.GetExposed() {
				http.Error(w, "refresh phone access before continuing", http.StatusConflict)
				return
			}
			resp, callErr := client.Expose(ctx, connect.NewRequest(&exposurev1.ExposeRequest{Scenario: "web-console", TtlSeconds: int64(phoneAccessTTL.Seconds()), RequestedBy: ownerID}))
			if callErr != nil {
				http.Error(w, "exposure request failed", http.StatusBadGateway)
				return
			}
			result = phoneAccessResponse{Protected: true, Exposed: true, PublicURL: resp.Msg.GetPublicUrl(), ManagerURL: managerURL}
			if resp.Msg.GetLease() != nil {
				result.LeaseID = resp.Msg.GetLease().GetId()
			}
		case "disable":
			if body.LeaseID == "" {
				http.Error(w, "leaseId required", http.StatusBadRequest)
				return
			}
			leases, callErr := client.ListLeases(ctx, connect.NewRequest(&exposurev1.ListLeasesRequest{Status: exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE}))
			if callErr != nil {
				http.Error(w, "lease lookup failed", http.StatusBadGateway)
				return
			}
			owned := false
			for _, lease := range leases.Msg.GetLeases() {
				if lease.GetId() == body.LeaseID && lease.GetScenario() == "web-console" && lease.GetRequestedBy() == ownerID {
					owned = true
					break
				}
			}
			if !owned {
				http.Error(w, "owned lease not found", http.StatusNotFound)
				return
			}
			if _, callErr = client.RevokeLease(ctx, connect.NewRequest(&exposurev1.RevokeLeaseRequest{LeaseId: body.LeaseID})); callErr != nil {
				http.Error(w, "lease revoke failed", http.StatusBadGateway)
				return
			}
			result = phoneAccessResponse{ManagerURL: managerURL}
		default:
			http.Error(w, "action must be register, enable or disable", http.StatusBadRequest)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(result); err != nil && !errors.Is(err, context.Canceled) {
		return
	}
}
