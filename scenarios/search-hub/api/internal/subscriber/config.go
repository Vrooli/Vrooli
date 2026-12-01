package subscriber

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/consumeridentity"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing/routing_v1connect"
)

const (
	feature       = ID
	appKey        = "search-hub"
	defaultBudget = 750 * time.Millisecond
)

// FromEnvironment opts the provider into hosted or relay mode. An absent
// configuration returns nil and allocates no HTTP transport.
func FromEnvironment(getenv func(string) string) (*Provider, error) {
	corpusPath := strings.TrimSpace(getenv("SEARCH_HUB_SUBSCRIBER_CORPUS_FILE"))
	authority := strings.TrimSpace(getenv("SEARCH_HUB_SUBSCRIBER_LPBS_URL"))
	upstream := strings.TrimSpace(getenv("SEARCH_HUB_SUBSCRIBER_HOST_URL"))
	if corpusPath == "" && authority == "" && upstream == "" {
		return nil, nil
	}
	budget := defaultBudget
	if raw := strings.TrimSpace(getenv("SEARCH_HUB_SUBSCRIBER_TIMEOUT")); raw != "" {
		var err error
		budget, err = time.ParseDuration(raw)
		if err != nil || budget < 25*time.Millisecond || budget > 2*time.Second {
			return nil, errors.New("SEARCH_HUB_SUBSCRIBER_TIMEOUT must be between 25ms and 2s")
		}
	}
	p := &Provider{budget: budget, slots: make(chan struct{}, capacity)}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{}).DialContext,
		MaxIdleConns:        capacity,
		MaxIdleConnsPerHost: capacity,
		IdleConnTimeout:     90 * time.Second,
		ForceAttemptHTTP2:   true,
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	if upstream != "" {
		if corpusPath != "" || authority != "" {
			return nil, errors.New("subscriber provider must select either hosting or relay configuration")
		}
		baseURL, err := trustedBaseURL(upstream)
		if err != nil {
			return nil, errors.New("SEARCH_HUB_SUBSCRIBER_HOST_URL must use HTTPS or a loopback HTTP origin")
		}
		p.relay = true
		p.query = remoteSearch(routingconnect.NewRoutingServiceClient(client, baseURL, connect.WithReadMaxBytes(512*1024)))
		return p, nil
	}
	if corpusPath == "" || authority == "" {
		return nil, errors.New("hosting requires SEARCH_HUB_SUBSCRIBER_CORPUS_FILE and SEARCH_HUB_SUBSCRIBER_LPBS_URL")
	}
	baseURL, err := trustedBaseURL(authority)
	if err != nil {
		return nil, errors.New("SEARCH_HUB_SUBSCRIBER_LPBS_URL must use HTTPS or a loopback HTTP origin")
	}
	index, err := loadCorpus(corpusPath)
	if err != nil {
		return nil, err
	}
	issuer := strings.TrimSpace(getenv("SEARCH_HUB_SUBSCRIBER_LPBS_ISSUER"))
	if issuer == "" {
		issuer = "landing-page-business-suite"
	}
	proof := consumeridentity.NewCache(issuer, 0, consumeridentity.DefaultCacheTTL, fetchJWKS(client, baseURL))
	p.query = hostedSearch(index, proof, client, baseURL)
	return p, nil
}

func trustedBaseURL(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(value, "#") || (u.Path != "" && u.Path != "/") || u.RawPath != "" {
		return "", errUnavailable
	}
	if u.Scheme == "https" {
		return strings.TrimSuffix(u.String(), "/"), nil
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme == "http" && (u.Hostname() == "localhost" || ip.IsLoopback()) {
		return strings.TrimSuffix(u.String(), "/"), nil
	}
	return "", errUnavailable
}
