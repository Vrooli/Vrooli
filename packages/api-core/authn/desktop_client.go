package authn

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/scopecatalog"
)

// LocalClient relays a verified caller's proof to one local service.
// Construct it per request, using a service-discovered address. The recipient
// independently authenticates the proof. Never use a server token here.
type LocalClient struct {
	client                   http.Client
	origin                   url.URL
	header, token, procedure string
}

func NewDesktopClient(client *http.Client, address, proof string) (*LocalClient, error) {
	return localClient(client, address, "X-Vrooli-Local-Session", proof)
}

func localClient(client *http.Client, address, header, proof string) (*LocalClient, error) {
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(proof) == "" {
		return nil, errors.New("a local endpoint and caller proof are required")
	}
	if u.Hostname() == "localhost" && u.Port() != "" {
		u.Host = net.JoinHostPort("127.0.0.1", u.Port())
	}
	if !net.ParseIP(u.Hostname()).IsLoopback() {
		return nil, errors.New("local session requires a loopback IP address")
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &LocalClient{header: header, origin: *u, token: proof, client: http.Client{
		Transport: client.Transport, Timeout: client.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *LocalClient) BaseURL() string { return c.origin.String() }

// PostBound invokes a bodyless read without accepting a URL from the caller.
// The loopback origin and exact procedure were fixed during authentication.
// Like Do, this returns redirects to the caller without following them.
func (c *LocalClient) PostBound(ctx context.Context) (*http.Response, error) {
	if c.procedure == "" || !strings.HasPrefix(c.procedure, "/") {
		return nil, errors.New("no local procedure bound")
	}
	endpoint := c.origin
	endpoint.Path = c.procedure
	endpoint.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

func (c *LocalClient) Do(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != c.origin.Scheme || r.URL.Host != c.origin.Host || r.URL.User != nil || (r.Host != "" && r.Host != c.origin.Host) {
		return nil, errors.New("local session destination changed")
	}
	if c.procedure != "" && (r.Method != http.MethodPost || r.URL.Path != c.procedure || r.URL.RawPath != "" || r.URL.RawQuery != "") {
		return nil, errors.New("unexpected local read procedure")
	}
	req := r.Clone(r.Context())
	for _, key := range []string{"Cookie", "Authorization", "Cf-Access-Jwt-Assertion", "X-Agent-Identity-Token", "X-Vrooli-Local-Session"} {
		if len(req.Header.Values(key)) != 0 {
			return nil, errors.New("local request already has credentials")
		}
	}
	req.Header.Set(c.header, c.token)
	return c.client.Do(req)
}

// LocalReadClient binds one verified human request to one Connect read on a
// discovered loopback service. A native token must already authorize both the
// caller and recipient. Never exchange it for ambient machine authority.
func (cfg Config) LocalReadClient(r *http.Request, target, procedure string, resolve func(context.Context, string) (string, error)) (*LocalClient, error) {
	return cfg.LocalClientFor(r, target, procedure, target+":read", resolve)
}

// LocalClientFor binds one verified human request to one exact procedure on a
// discovered loopback service, requiring the named capability when the caller
// authenticates with a native token. The recipient still verifies the forwarded
// proof independently and applies its own domain authorization. Desktop
// sessions are forwarded as presented; no server credential is substituted.
func (cfg Config) LocalClientFor(r *http.Request, target, procedure, capability string, resolve func(context.Context, string) (string, error)) (*LocalClient, error) {
	return cfg.localClientFor(r, target, procedure, capability, false, resolve)
}

// localClientFor is LocalClientFor. With ownerOnly a granted capability does
// not count.
func (cfg Config) localClientFor(r *http.Request, target, procedure, capability string, ownerOnly bool, resolve func(context.Context, string) (string, error)) (*LocalClient, error) {
	may := func(p identity.Principal) bool {
		return ProvenOwner(p, capability) || !ownerOnly && scopecatalog.Resolve(p.Scopes, capability)
	}
	if r == nil || resolve == nil || target == "" || capability == "" || !strings.HasPrefix(procedure, "/") || len(cfg.Providers) == 0 ||
		len(r.Header.Values("Authorization")) > 1 || len(r.Header.Values("X-Agent-Identity-Token")) != 0 ||
		provenance.FromContext(r.Context()).IsAgent() {
		return nil, ErrHumanRequired
	}
	var header, proof string
	if len(cfg.Providers) != 1 {
		verified, err := cfg.Authenticate(r.Context(), r)
		if err != nil || !verified.Verified || !verified.IsHuman() {
			return nil, ErrHumanRequired
		}
		if !may(verified) {
			return nil, ErrCapability
		}
		header, proof = forwardProof(r, verified.Source, cfg.Providers)
		if proof == "" {
			return nil, ErrHumanRequired
		}
	} else {
		switch v := cfg.Providers[0].(type) {
		case *JWTVerifier:
			if v == nil || v.Source() != identity.SourceScenarioAuthenticator || len(r.Header.Values("X-Vrooli-Local-Session")) != 0 {
				return nil, ErrHumanRequired
			}
			cookies := r.CookiesNamed(v.cfg.CookieName)
			if len(cookies) > 1 || (len(cookies) == 1 && len(r.Header.Values("Authorization")) != 0) {
				return nil, ErrHumanRequired
			}
			raw := v.requestToken(r)
			p, err := v.verify(r.Context(), raw, func(aud json.RawMessage) bool {
				return containsAudience(aud, "scenario-authenticator:default") || containsAudience(aud, "scenario-authenticator:"+target)
			})
			// A missing or expired sign-in can be put right by signing in; one
			// that lacks the capability cannot.
			if err != nil || !p.IsHuman() || !time.Now().Before(p.ExpiresAt) {
				return nil, ErrHumanRequired
			}
			if !may(p) {
				return nil, ErrCapability
			}
			header, proof = "Authorization", "Bearer "+raw
		default:
			// Behind Cloudflare Access every request carries its assertion. It is
			// for the app it was issued to and is never passed on.
			if len(r.Header.Values("X-Vrooli-Local-Session")) > 1 || len(r.Header.Values("Cf-Access-Jwt-Assertion")) != 0 {
				return nil, ErrHumanRequired
			}
			header, proof = "X-Vrooli-Local-Session", cfg.VerifiedDesktopSession(r)
		}
	}
	if proof == "" {
		return nil, ErrHumanRequired
	}
	address, err := resolve(r.Context(), target)
	if err != nil {
		return nil, err
	}
	c, err := localClient(nil, address, header, proof)
	if err != nil {
		return nil, err
	}
	c.procedure = strings.TrimRight(c.origin.Path, "/") + procedure
	return c, nil
}

// forwardProof returns exactly one presented credential matching the verified
// source. Multiple simultaneous credential channels are refused so a caller
// cannot smuggle ambient authority into the downstream request.
func forwardProof(r *http.Request, source identity.AuthSource, providers []Provider) (string, string) {
	local := len(r.Header.Values("X-Vrooli-Local-Session"))
	cf := len(r.Header.Values("Cf-Access-Jwt-Assertion"))
	consumer := len(r.Header.Values("X-Vrooli-Consumer-Access-Token"))
	bearer := len(r.Header.Values("Authorization"))
	channels := 0
	for _, count := range []int{local, cf, consumer, bearer} {
		if count > 0 {
			channels++
		}
	}
	if channels > 1 {
		return "", ""
	}
	switch source {
	case identity.SourcePersonalLocal:
		if local != 1 {
			return "", ""
		}
		return "X-Vrooli-Local-Session", strings.TrimSpace(r.Header.Get("X-Vrooli-Local-Session"))
	case identity.SourceCloudflareAccess:
		if cf != 1 {
			return "", ""
		}
		return "Cf-Access-Jwt-Assertion", strings.TrimSpace(r.Header.Get("Cf-Access-Jwt-Assertion"))
	case identity.SourceConsumerAccessToken:
		if consumer != 1 {
			return "", ""
		}
		return ConsumerAccessTokenHeader, strings.TrimSpace(r.Header.Get(ConsumerAccessTokenHeader))
	case identity.SourceScenarioAuthenticator:
		if bearer == 1 {
			value := strings.TrimSpace(r.Header.Get("Authorization"))
			if !strings.HasPrefix(strings.ToLower(value), "bearer ") {
				return "", ""
			}
			return "Authorization", value
		}
		for _, provider := range providers {
			verifier, ok := provider.(*JWTVerifier)
			if !ok || verifier == nil || verifier.Source() != identity.SourceScenarioAuthenticator {
				continue
			}
			if raw := strings.TrimSpace(verifier.requestToken(r)); raw != "" {
				return "Authorization", "Bearer " + raw
			}
		}
	}
	return "", ""
}
