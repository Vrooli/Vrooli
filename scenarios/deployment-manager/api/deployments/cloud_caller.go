package deployments

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

type cloudCallerKey struct{}

// WithCloudCaller preserves only an independently verified human session for
// the immediate owner hop. A worker restored from storage cannot impersonate
// an operator. Reattachment must supply fresh proof on the original operation.
func WithCloudCaller(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inventory := r.Method == http.MethodGet && (r.URL.Path == "/api/v1/cloud/deployments" || r.URL.Path == "/api/v1/website/release")
		if inventory || (r.Method == http.MethodPost && isCloudCallerPath(r.URL.Path)) {
			if proof := cloudCallerProof(r); proof != nil {
				r = r.WithContext(context.WithValue(r.Context(), cloudCallerKey{}, proof))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isCloudCallerPath(path string) bool {
	return strings.HasPrefix(path, "/vrooli.deployment_manager.v1.releases.ReleasesService/") ||
		strings.HasPrefix(path, "/api/v1/release-operations/") ||
		strings.HasPrefix(path, "/api/v1/profiles/") ||
		path == "/api/v1/cloud/candidates/build"
}

// Select only the header corresponding to the verified authentication source.
func cloudCallerProof(r *http.Request) http.Header {
	actor, err := authn.RequireIndependentHuman(r.Context())
	if err != nil || !actor.IsVerified() {
		return nil
	}
	var name string
	switch actor.Source {
	case identity.SourceCloudflareAccess:
		name = "Cf-Access-Jwt-Assertion"
	case identity.SourcePersonalLocal:
		name = "X-Vrooli-Local-Session"
		if r.Header.Get(name) == "" {
			name = "Authorization"
		}
	case identity.SourceScenarioAuthenticator:
		name = "Authorization"
	default:
		return nil
	}
	if value := r.Header.Get(name); value != "" {
		return http.Header{name: {value}}
	}
	return nil
}

func cloudURLHasNoCredentialsOrQuery(u *url.URL) bool {
	return u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func isCloudLoopbackOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || !cloudURLHasNoCredentialsOrQuery(u) || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	address, err := netip.ParseAddr(u.Hostname())
	return err == nil && address.IsLoopback()
}

// Limit bearer proofs to the discovered, local S2C origin. Do not follow
// redirects or send headers to a domain from the deployment manifest.
func cloudOperatorClient(ctx context.Context, origin string, client *http.Client) (*http.Client, bool) {
	proof, ok := ctx.Value(cloudCallerKey{}).(http.Header)
	if !ok || len(proof) == 0 || !isCloudLoopbackOrigin(origin) {
		return client, false
	}
	actor, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !actor.IsVerified() {
		return client, false
	}
	clone := *client
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	clone.Transport = cloudCallerTransport{base: client.Transport, origin: normalizedOrigin(origin), proof: proof}
	return &clone, true
}

type cloudCallerTransport struct {
	base   http.RoundTripper
	origin string
	proof  http.Header
}

func (t cloudCallerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if normalizedOrigin(req.URL.String()) != t.origin {
		return nil, http.ErrNotSupported
	}
	out := req.Clone(req.Context())
	for name := range t.proof {
		out.Header.Set(name, t.proof.Get(name))
	}
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(out)
}
