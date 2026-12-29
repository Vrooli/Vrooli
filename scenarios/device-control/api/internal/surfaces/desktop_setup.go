package surfaces

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

func localAuthority(authority string) bool {
	host, _, err := net.SplitHostPort(authority)
	if err != nil {
		host = authority
	}
	return strings.EqualFold(host, "localhost") || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}

// The normal workspace may be reached through a tunnel. Enrollment is
// narrower, with a direct local browser origin AND a separate native prompt.
func localEnrollmentRequest(r *http.Request) bool {
	if !operator.Local(r.Context()) || coredb.IsTestMode(r.Context()) {
		return false
	}
	if _, err := authn.RequireIndependentHuman(r.Context()); err != nil {
		return false
	}
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || !localAuthority(r.Host) {
		return false
	}
	for _, h := range []string{"Forwarded", "X-Forwarded-Proto", "X-Real-IP", "Cf-Connecting-IP", "Cf-Access-Jwt-Assertion", "Authorization", "X-Vrooli-Local-Session", "X-Vrooli-Local-HTTP-Role"} {
		if len(r.Header.Values(h)) != 0 {
			return false
		}
	}
	// The scenario UI replaces any offered client address. An origin
	// forwarded by a generic proxy without a peer must not be accepted.
	forwarded, clients := r.Header.Values("X-Forwarded-Host"), r.Header.Values("X-Forwarded-For")
	if len(forwarded) != len(clients) || len(forwarded) > 1 || len(forwarded) == 1 && (!localAuthority(forwarded[0]) || !net.ParseIP(clients[0]).IsLoopback()) {
		return false
	}
	if len(r.Header.Values("Sec-Fetch-Site")) != 1 || r.Header.Get("Sec-Fetch-Site") != "same-origin" ||
		r.Header.Get("Sec-Fetch-Dest") != "empty" || r.Header.Get("X-Surface-Client") != "studio" {
		return false
	}
	return (r.Method == http.MethodGet && len(r.Header.Values("Origin")) == 0) || apihttp.MatchesWebSocketOrigin(r)
}

func (s *service) configureDesktop(w http.ResponseWriter, q request) (any, error) {
	confirmed := q.Method == http.MethodPost
	if !localEnrollmentRequest(q.Request) {
		if confirmed {
			fail(w, http.StatusForbidden, "desktop_local_only", "Connect from Device Control on this computer.")
			return nil, nil
		}
		return desktophelper.EnrollmentStatus{State: "unavailable", Reason: "local"}, nil
	}
	if q.URL.RawQuery != "" || q.token != "" {
		return nil, errInvalid
	}
	if confirmed {
		var body struct {
			Confirmed bool `json:"confirmed"`
		}
		if decode(q, &body) != nil || !body.Confirmed {
			return nil, errInvalid
		}
	} else if q.ContentLength != 0 {
		return nil, errInvalid
	}
	if desktop := s.native.LocalDesktop(q.Context()); desktop != nil {
		if desktop.State(q.Context()).Availability != "ready" {
			return desktophelper.EnrollmentStatus{State: "unavailable", Reason: "helper"}, nil
		}
		return desktophelper.EnrollmentStatus{State: "ready", SurfaceID: desktop.ID()}, nil
	}
	if s.desktopSetup == nil {
		return desktophelper.EnrollmentStatus{State: "unavailable", Reason: "runtime"}, nil
	}
	status := s.desktopSetup(q.Context(), confirmed)
	if status.State != "starting" {
		return status, nil
	}
	// Activation is asynchronous. Offer Open only after this helper has
	// registered, without requesting a frame or acquiring an input lease.
	ctx, cancel := context.WithTimeout(q.Context(), 6*time.Second)
	defer cancel()
	timer := time.NewTicker(250 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return desktophelper.EnrollmentStatus{State: "unavailable", Reason: "helper"}, nil
		case <-timer.C:
			if desktop := s.native.LocalDesktop(ctx); desktop != nil && desktop.State(ctx).Availability == "ready" {
				status.State, status.SurfaceID = "ready", desktop.ID()
				return status, nil
			}
		}
	}
}

// The random tab ID carries no authority. Only a direct local Studio viewer
// can keep its own explicitly approved desktop turn alive.
func desktopTab(r *http.Request) string {
	tabs := r.Header.Values("X-Surface-Viewer")
	if len(tabs) != 1 || !validID(tabs[0]) || !localEnrollmentRequest(r) {
		return ""
	}
	return tabs[0]
}

type linkedComputer struct {
	ID         string                  `json:"id"`
	Name       string                  `json:"name"`
	OS         string                  `json:"os"`
	Online     bool                    `json:"online"`
	Readiness  string                  `json:"readiness"`
	Screen     control.FleetHostScreen `json:"screen"`
	CanView    bool                    `json:"can_view"`
	CanControl bool                    `json:"can_control"`
	Reason     string                  `json:"reason,omitempty"`
	Recovery   string                  `json:"recovery,omitempty"`
	LastSeenAt string                  `json:"last_seen_at,omitempty"`
}

// Other scenarios ask this before linking to the screen of the computer this
// service runs on. An empty surface_id means there is no page to open.
func (s *service) localComputer(_ http.ResponseWriter, q request) (any, error) {
	if q.URL.RawQuery != "" || q.ContentLength != 0 || q.token != "" {
		return nil, errInvalid
	}
	ctx, cancel := context.WithTimeout(q.Context(), 3*time.Second)
	defer cancel()
	var out struct {
		NodeID    string `json:"node_id,omitempty"`
		SurfaceID string `json:"surface_id,omitempty"`
	}
	if coredb.IsTestMode(ctx) {
		return out, nil
	}
	out.NodeID = s.native.ControlPlaneNodeID(ctx)
	if desktop := s.native.LocalDesktop(ctx); desktop != nil {
		out.SurfaceID = desktop.ID()
	}
	return out, nil
}

// The Bridge roster has its own refresh cycle. A sleeping or unreachable
// computer must not delay opening an isolated browser.
func (s *service) computers(_ http.ResponseWriter, q request) (any, error) {
	if q.URL.RawQuery != "" || q.ContentLength != 0 || q.token != "" {
		return nil, errInvalid
	}
	if _, err := authn.RequireIndependentHuman(q.Context()); err != nil || coredb.IsTestMode(q.Context()) {
		return nil, errUnsupported
	}
	ctx, cancel := context.WithTimeout(q.Context(), 3*time.Second)
	defer cancel()
	type roster struct {
		Computers   []linkedComputer `json:"computers"`
		Origin      string           `json:"origin,omitempty"`
		Unavailable bool             `json:"unavailable,omitempty"`
	}
	hosts := s.native.FleetHosts(ctx)
	out := roster{Computers: make([]linkedComputer, 0, len(hosts.Hosts)), Unavailable: hosts.Unavailable}
	for _, host := range hosts.Hosts {
		computer := linkedComputer{
			ID: host.ID, Name: host.Name, OS: host.OS, Online: host.Reachable,
			Readiness: host.State, Screen: host.Screen,
			CanView: host.CanView, CanControl: host.CanControl,
			Reason: host.Reason, Recovery: host.Recovery,
		}
		if host.LastSeenAt != nil {
			computer.LastSeenAt = host.LastSeenAt.UTC().Format(time.RFC3339)
		}
		out.Computers = append(out.Computers, computer)
	}
	if port, err := discovery.DefaultResolver().ResolveScenarioPort(ctx, "web-console", discovery.UIPortKey); err == nil && port > 0 {
		out.Origin = discovery.BrowserURLForHost(discovery.ExternalHost(q.Request), "web-console", port)
	}
	return out, nil
}
