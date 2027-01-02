package main

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/websocket"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
	exposurev1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure"
	exposureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/exposure/exposure_v1connect"
)

// A tunnel can disappear while an upgraded HTTP connection continues to
// carry terminal input. Only track those viewers, never the shared PTY.
type remoteStreams struct {
	mu      sync.Mutex
	viewers map[*remoteViewer]struct{}
	stopped string
	resolve func(context.Context, string, identity.Principal) grantLookup
}

type remoteViewer struct {
	lease  string
	cancel context.CancelFunc
}

type grantLookup func(context.Context) (*exposurev1.Exposure, error)

func phoneManagerHTTP() *http.Client {
	return &http.Client{Transport: phoneAccessManagerTransport{base: http.DefaultTransport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Resolve once per connection. Rechecks stay pinned to this manager even if
// desktop discovery later selects a different installation.
func resolveStreamGrant(ctx context.Context, host string, actor identity.Principal) grantLookup {
	base, err := discovery.ResolveScenarioURLDefault(ctx, "tunnel-manager")
	if err != nil {
		return nil
	}
	port, err := discovery.ResolveScenarioPort(ctx, "web-console", discovery.UIPortKey)
	if err != nil || port <= 0 || port > 65535 {
		return nil
	}
	httpClient := phoneManagerHTTP()
	config := configconnect.NewConfigServiceClient(httpClient, base)
	binding, err := config.GetAuthenticationBinding(ctx, connect.NewRequest(&configv1.GetAuthenticationBindingRequest{Scenario: "web-console", Hostname: host}))
	if err != nil || binding.Msg.Binding.GetAudience() == "" || binding.Msg.Binding.GetTeamDomain() == "" {
		return nil
	}
	if actor.Audience != binding.Msg.Binding.Audience || !strings.EqualFold(strings.TrimSuffix(actor.Issuer, "/"), strings.TrimSuffix(binding.Msg.Binding.TeamDomain, "/")) {
		return nil
	}
	client := exposureconnect.NewExposureServiceClient(httpClient, base)
	return func(ctx context.Context) (*exposurev1.Exposure, error) {
		result, err := client.ListExposures(ctx, connect.NewRequest(&exposurev1.ListExposuresRequest{}))
		if err != nil {
			return nil, err
		}
		for _, entry := range result.Msg.Exposures {
			if entry.Scenario == "web-console" && entry.PublicUrl == "https://"+host && int(entry.LocalPort) == port {
				return entry, nil
			}
		}
		return nil, nil
	}
}

func streamExpiry(e *exposurev1.Exposure, authExpiry time.Time) (time.Time, bool) {
	if !e.GetEnabled() || e.GetScenario() != "web-console" {
		return time.Time{}, false
	}
	switch e.Tier {
	case "core":
	// Permanent routes do not acquire a phone lease.
	case "leased":
		l := e.GetLease()
		if l.GetId() == "" || l.GetScenario() != e.Scenario || l.GetStatus() != exposurev1.LeaseStatus_LEASE_STATUS_ACTIVE {
			return time.Time{}, false
		}
		if !l.UntilStopped && !l.ExpiresAt.IsValid() {
			return time.Time{}, false
		}
		if !l.UntilStopped && l.ExpiresAt.AsTime().Before(authExpiry) {
			authExpiry = l.ExpiresAt.AsTime()
		}
	default:
		return time.Time{}, false
	}
	return authExpiry, authExpiry.After(time.Now())
}

// stop also fences handshakes already resolving the same lease. A failed
// upstream cleanup must not let that lease reconnect to this process.
func (s *remoteStreams) stop(lease string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = lease
	for v := range s.viewers {
		if v.lease == lease {
			v.cancel()
		}
	}
}

func (s *remoteStreams) stopping(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return id != "" && s.stopped == id
}

func (s *remoteStreams) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws := websocket.IsWebSocketUpgrade(r)
		if !ws && r.URL.Path != "/api/v1/events/stream" {
			next.ServeHTTP(w, r)
			return
		}
		actor, _ := identity.PrincipalFromContext(r.Context())
		verified := actor.Source == identity.SourceCloudflareAccess || slices.Contains(actor.Sources, identity.SourceCloudflareAccess)
		if !verified && len(r.Header.Values("Cf-Access-Jwt-Assertion")) == 0 && len(r.Header.Values("Cf-Connecting-Ip")) == 0 && len(r.Header.Values("Cf-Ray")) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		host := strings.ToLower(discovery.ExternalHost(r))
		if actor.Source != identity.SourceCloudflareAccess || !authn.ProvenOwner(actor, "web-console:write") || !actor.ExpiresAt.After(time.Now()) || !phoneDomain.MatchString(host) {
			http.Error(w, "verified remote sign-in required", http.StatusForbidden)
			return
		}
		resolve := s.resolve
		if resolve == nil {
			resolve = resolveStreamGrant
		}
		check, done := context.WithTimeout(r.Context(), 5*time.Second)
		lookup := resolve(check, host, actor)
		var exposure *exposurev1.Exposure
		if lookup != nil {
			var err error
			exposure, err = lookup(check)
			if err != nil {
				exposure = nil
			}
		}
		done()
		deadline, ok := streamExpiry(exposure, actor.ExpiresAt)
		if !ok || exposure.PublicUrl != "https://"+host {
			http.Error(w, "remote access unavailable", http.StatusForbidden)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		v := &remoteViewer{lease: exposure.GetLease().GetId(), cancel: cancel}
		s.mu.Lock()
		if v.lease != "" && v.lease == s.stopped {
			s.mu.Unlock()
			http.Error(w, "remote access stopped", http.StatusForbidden)
			return
		}
		if s.viewers == nil {
			s.viewers = make(map[*remoteViewer]struct{})
		}
		s.viewers[v] = struct{}{}
		s.mu.Unlock()
		defer func() { s.mu.Lock(); delete(s.viewers, v); s.mu.Unlock() }()
		go v.watch(ctx, deadline, actor.ExpiresAt, lookup)
		if ws {
			w = streamWriter{w, ctx}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Independently enforce the known deadline even if the next manager call
// stalls. A changed grant cannot silently take over an existing connection.
func (v *remoteViewer) watch(ctx context.Context, deadline, authExpiry time.Time, lookup grantLookup) {
	defer v.cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(time.Until(deadline), 2*time.Second)):
		}
		if !time.Now().Before(deadline) {
			return
		}
		check, done := context.WithTimeout(ctx, min(time.Until(deadline), 2*time.Second))
		current, err := lookup(check)
		done()
		if err != nil || current.GetLease().GetId() != v.lease || !time.Now().Before(deadline) {
			return
		}
		var ok bool
		deadline, ok = streamExpiry(current, authExpiry)
		if !ok {
			return
		}
	}
}

// Request cancellation alone cannot interrupt ReadMessage after Hijack.
type streamWriter struct {
	http.ResponseWriter
	ctx context.Context
}

func (w streamWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err == nil {
		context.AfterFunc(w.ctx, func() { _ = conn.Close() })
	}
	return conn, rw, err
}
