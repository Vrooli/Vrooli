package shops

import (
	"context"
	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	owner "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
)

// Public observations never confer publishing access. Server identity comes
// from Scenario to Cloud, and sales require separate customer journey evidence.
type publicWebsite struct {
	Domain     string     `json:"domain"`
	CheckedAt  time.Time  `json:"checked_at"`
	Live       bool       `json:"live"`
	Homepage   int        `json:"homepage"`
	UI         siteHealth `json:"ui"`
	API        siteHealth `json:"api"`
	Build      string     `json:"build,omitempty"`
	LocalBuild string     `json:"local_build,omitempty"`
	Catalog    string     `json:"catalog,omitempty"`
	Plans      int        `json:"plans"`
	Downloads  int        `json:"downloads,omitempty"`
	SignIn     int        `json:"sign_in,omitempty"`
	Mode       string     `json:"mode"`
}
type siteHealth struct {
	HTTP         int             `json:"http"`
	Ready        bool            `json:"ready"`
	Build        string          `json:"build,omitempty"`
	Dependencies map[string]bool `json:"dependencies,omitempty"`
}

var siteName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
var buildIdentity = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func siteDomain(input string) (string, error) {
	// Accept only a DNS name with an optional HTTPS prefix and trailing slash.
	// No URL authority, path, query or fragment survives into the transport.
	host := strings.ToLower(strings.TrimSpace(input))
	host = strings.TrimSuffix(strings.TrimPrefix(host, "https://"), "/")
	if !validWebsiteHost(host) {
		return "", errors.New("Enter a public HTTPS domain without a port, path or credentials.")
	}
	return host, nil
}

func validWebsiteHost(host string) bool {
	return len(host) <= 253 && siteName.MatchString(host)
}

// The public dialer resolves each hostname once and dials only a public IP
// literal. Restrict the client further to a single HTTPS origin. Anonymous
// GET probes use fixed relative paths. Connect constructs absolute RPC URLs.
type websiteOrigin struct {
	host      string
	transport http.RoundTripper
}

func (o websiteOrigin) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL
	if !validWebsiteHost(o.host) || u.User != nil || u.Opaque != "" || !strings.HasPrefix(u.Path, "/") {
		return nil, errors.New("invalid website request")
	}
	if u.IsAbs() {
		if u.Scheme != "https" || u.Host != o.host {
			return nil, errors.New("wrong website origin")
		}
	} else if u.Host != "" || r.Method != http.MethodGet {
		return nil, errors.New("expected a relative website probe")
	}
	out := r.Clone(r.Context())
	out.URL.Scheme, out.URL.Host, out.Host = "https", o.host, o.host
	return o.transport.RoundTrip(out)
}

func websiteClient(host string) *http.Client {
	c := publicClient()
	c.Transport = websiteOrigin{host, c.Transport}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c
}

func websiteStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if authz.RequireRead(r.Context()) != nil {
		shared.JSONError(w, "Website status requires read access.", http.StatusForbidden)
		return
	}
	input := r.URL.Query().Get("domain")
	if input == "" {
		input = "vrooli.com"
	}
	domain, err := siteDomain(input)
	if err != nil {
		shared.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	client := websiteClient(domain)
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	site := inspectPublicAndLocal(ctx, client, domain)
	if r.URL.Query().Get("checks") == "customer" && site.Live {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); site.SignIn = siteRead(ctx, client, "/api/v1/auth/me", nil) }()
		go func() {
			defer wg.Done()
			site.Downloads = siteRead(ctx, client, "/api/v1/downloads?app=web-console&platform=linux", nil)
		}()
		wg.Wait()
	}
	shared.JSONOK(w, site)
}

func websiteCatalog(ctx context.Context, c *http.Client, base string) (string, int) {
	pricing := owner.NewPricingServiceClient(c, base, connect.WithProtoJSON(), connect.WithReadMaxBytes(512<<10))
	res, err := pricing.GetPricing(ctx, connect.NewRequest(&lpbs.GetPricingRequest{}))
	if err != nil {
		return "", 0
	}
	catalog := res.Msg.GetPricing()
	env := catalog.GetBundle().GetEnvironment()
	if env != "live" && env != "test" {
		env = ""
	}
	return env, len(catalog.GetMonthly()) + len(catalog.GetYearly())
}

func websiteBranding(ctx context.Context, c *http.Client, base string) string {
	branding := owner.NewBrandingServiceClient(c, base, connect.WithProtoJSON(), connect.WithReadMaxBytes(64<<10))
	res, err := branding.GetPublicBranding(ctx, connect.NewRequest(&lpbs.GetPublicBrandingRequest{}))
	if err != nil || res.Msg.Branding == nil || res.Msg.Branding.SiteName == "" {
		return "Unknown"
	}
	if res.Msg.Branding.ComingSoonEnabled {
		return "Waitlist"
	}
	return "Waitlist off"
}

func inspectWebsite(ctx context.Context, c *http.Client, domain string) publicWebsite {
	site := publicWebsite{Domain: domain, Mode: "Unknown"}
	base := "https://" + domain
	var wg sync.WaitGroup
	wg.Add(5)
	go func() {
		defer wg.Done()
		site.Catalog, site.Plans = websiteCatalog(ctx, c, base)
	}()
	go func() { defer wg.Done(); site.Homepage = siteRead(ctx, c, "/", nil) }()
	go func() {
		defer wg.Done()
		site.UI = readHealth(ctx, c, "/health", "landing-page-business-suite-ui")
	}()
	go func() {
		defer wg.Done()
		site.API = readHealth(ctx, c, "/api/v1/health", "landing-page-business-suite-api")
	}()
	go func() {
		defer wg.Done()
		site.Mode = websiteBranding(ctx, c, base)
	}()
	wg.Wait()
	if site.Mode == "Waitlist off" {
		switch site.Catalog {
		case "test":
			site.Mode = "Testing"
		case "live":
			site.Mode = "Live catalog"
		}
	}
	site.CheckedAt = time.Now().UTC()
	site.Live = site.Homepage >= 200 && site.Homepage < 300 && site.Homepage != 204
	if site.UI.Build == site.API.Build {
		site.Build = site.API.Build
	}
	return site
}

func siteRead(ctx context.Context, c *http.Client, path string, dst any) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return 0
	}
	res, err := c.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	if dst != nil && res.StatusCode == 200 {
		data, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if err == nil && json.Valid(data) {
			_ = json.Unmarshal(data, dst)
		}
	}
	return res.StatusCode
}

func readHealth(ctx context.Context, c *http.Client, path, service string) siteHealth {
	var body struct {
		Service      string `json:"service"`
		Ready        bool   `json:"readiness"`
		Build        string `json:"build_identity"`
		Dependencies map[string]struct {
			Connected bool `json:"connected"`
		} `json:"dependencies"`
	}
	result := siteHealth{HTTP: siteRead(ctx, c, path, &body)}
	if body.Service != service {
		return result
	}
	result.Ready = body.Ready
	if buildIdentity.MatchString(body.Build) {
		result.Build = strings.TrimPrefix(body.Build, "sha256:")
	}
	result.Dependencies = map[string]bool{}
	for _, key := range []string{"payments", "payments_credentials", "sign_in_email", "sign_in_email_dns", "sign_in_provider_credentials"} {
		if dep, ok := body.Dependencies[key]; ok {
			result.Dependencies[key] = dep.Connected
		}
	}
	return result
}

// Changing the public homepage is a human release decision. The owner
// additionally checks the remote administrator session for this exact site.
func (h *Handler) websiteMode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if authz.RequireReleaseDecision(r.Context()) != nil {
		shared.JSONError(w, "Confirm with a human release session.", http.StatusForbidden)
		return
	}
	var change struct {
		Domain  string `json:"domain"`
		Enabled *bool  `json:"enabled"`
		Confirm string `json:"confirm"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&change) != nil || decoder.Decode(&struct{}{}) != io.EOF || change.Enabled == nil || change.Confirm != "change-public-waitlist" {
		shared.JSONError(w, "Confirm the new waitlist setting.", 400)
		return
	}
	domain, err := siteDomain(change.Domain)
	if err != nil || domain != change.Domain {
		shared.JSONError(w, "Choose a public website.", 400)
		return
	}
	site, _ := h.Adapters["website"].(Website)
	owner, ok := site.Client.(interface {
		SetRemoteWaitlist(context.Context, string, bool) error
	})
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if !ok || owner.SetRemoteWaitlist(ctx, domain, *change.Enabled) != nil {
		shared.JSONError(w, "Couldn’t confirm this setting. Refresh the public site and check the remote administrator session.", 409)
		return
	}
	shared.JSONOK(w, change)
}
