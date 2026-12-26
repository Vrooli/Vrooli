package main

import (
	"context"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/cloudflareaccess"
	"github.com/vrooli/api-core/discovery"
	configv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config"
	configconnect "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/config/config_v1connect"
)

// The UI relay overwrites Host, X-Forwarded-Host and the client address.
// A loopback peer alone might be the relay serving an outside caller.
func personalOriginAllowed(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || !personalLocalHost(r.Host, "API_PORT") {
		return false
	}
	for _, name := range []string{"Origin", "Sec-Fetch-Site", "Content-Type", "X-Forwarded-Host", "X-Forwarded-For", "Cf-Access-Jwt-Assertion"} {
		if len(r.Header.Values(name)) > 1 {
			return false
		}
	}
	site := r.Header.Get("Sec-Fetch-Site")
	if site != "" && site != "same-origin" {
		return false
	}
	origin := r.Header.Get("Origin")
	switch r.Method {
	case http.MethodGet:
		if origin == "" && site != "same-origin" {
			return false
		}
	case http.MethodPost:
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" || origin == "" {
			return false
		}
	default:
		return false
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host != "" && !personalLocalHost(host, "UI_PORT") {
		// An Access application may cover multiple hosts. Resolve this exact
		// hostname for this scenario before accepting the signed assertion.
		return !strings.ContainsAny(host, " /?#@:,\\\t\n\r") && (origin == "" || origin == "https://"+host) && r.Header.Get("Cf-Access-Jwt-Assertion") != "" &&
			verifiedPersonalOwner(r, host)
	}
	for _, name := range []string{"Forwarded", "X-Real-IP", "X-Forwarded-Proto", "Cf-Connecting-Ip", "Cf-Ray", "Cf-Access-Jwt-Assertion", "X-Agent-Identity-Token", "X-Machine-Principal-Token"} {
		if len(r.Header.Values(name)) != 0 {
			return false
		}
	}
	if host == "" {
		if len(r.Header.Values("X-Forwarded-For")) != 0 {
			return false
		}
		host = r.Host
	} else if !net.ParseIP(r.Header.Get("X-Forwarded-For")).IsLoopback() {
		return false
	}
	return origin == "" || origin == "http://"+host
}

func personalLocalHost(host, portName string) bool {
	name, port, err := net.SplitHostPort(host)
	return err == nil && port != "" && port == getEnv(portName) && (name == "localhost" || name == "127.0.0.1" || name == "::1")
}

var personalAccess struct {
	sync.Mutex
	host     string
	until    time.Time
	verifier *cloudflareaccess.Verifier
}

// Cache only the single managed host. Never build a network destination
// from the request, even when the Access assertion looks well formed.
func personalVerifier(ctx context.Context, host string) (*cloudflareaccess.Verifier, error) {
	personalAccess.Lock()
	defer personalAccess.Unlock()
	if personalAccess.host == host && time.Now().Before(personalAccess.until) {
		return personalAccess.verifier, nil
	}
	base, err := discovery.ResolveScenarioURLDefault(ctx, "tunnel-manager")
	if err != nil {
		return nil, err
	}
	client := configconnect.NewConfigServiceClient(&http.Client{Timeout: 5 * time.Second}, base)
	response, err := client.GetAuthenticationBinding(ctx, connect.NewRequest(&configv1.GetAuthenticationBindingRequest{Scenario: "secrets-manager", Hostname: host}))
	if err != nil {
		return nil, err
	}
	binding := response.Msg.GetBinding()
	verifier, err := cloudflareaccess.NewVerifier(cloudflareaccess.Config{TeamDomain: binding.GetTeamDomain(), Audience: binding.GetAudience(), RequireUser: true})
	if err != nil {
		return nil, err
	}
	personalAccess.host, personalAccess.verifier, personalAccess.until = host, verifier, time.Now().Add(5*time.Minute)
	return verifier, nil
}

func verifiedPersonalOwner(r *http.Request, host string) bool {
	verifier, err := personalVerifier(r.Context(), host)
	if err != nil {
		return false
	}
	policy, err := authn.FromEnvironment(getEnv)
	if err != nil {
		return false
	}
	policy.Providers = []authn.Provider{verifier}
	// A browser may already have a vault session when it confirms a password.
	// Evaluate only the gateway assertion here. Leave the original request intact.
	gateway := r.Clone(r.Context())
	gateway.Header.Del("Authorization")
	principal, err := policy.Authenticate(r.Context(), gateway)
	return err == nil && authn.ProvenOwner(principal, "secrets-manager:write")
}
