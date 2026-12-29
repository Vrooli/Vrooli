package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var (
	ErrUnsupportedScheme  = errors.New("url scheme is not supported")
	ErrBlockedDestination = errors.New("url destination is not allowed")
	ErrResponseTooLarge   = errors.New("url response exceeds configured limit")
	ErrFetchStatus        = errors.New("url did not return a successful response")
)

// requestUserAgent identifies this client to origin servers. Go's default
// "Go-http-client" agent is rejected by common bot-protection services (for
// example Cloudflare), which turns an otherwise readable recipe page into a
// fetch_failed import. An explicit descriptive agent keeps the client honest
// while remaining fetchable. It names no address: every recipe site keeps it,
// and an install's own address is nobody else's business.
const requestUserAgent = "Nooch/1.0 (recipe import)"

// requestAccept lists the recipe-source media types the importer understands.
const requestAccept = "text/html,application/xhtml+xml,application/ld+json,application/json;q=0.9,text/plain;q=0.8,*/*;q=0.5"

type lookupIP func(context.Context, string) ([]net.IP, error)

type URLFetchResult struct {
	URL       string
	FinalURL  string
	MediaType string
	Body      []byte
	Truncated bool
	FetchedAt time.Time
	Redirects int
}

type URLFetcher struct {
	client   *http.Client
	lookup   lookupIP
	maxBytes int64
	maxHops  int
	timeout  time.Duration
}

func NewURLFetcher(maxBytes int64, maxHops int, timeout time.Duration) *URLFetcher {
	return newURLFetcher(nil, nil, maxBytes, maxHops, timeout)
}

func newURLFetcher(client *http.Client, lookup lookupIP, maxBytes int64, maxHops int, timeout time.Duration) *URLFetcher {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host+".")
		}
	}
	if client == nil {
		// Resolve at the transport boundary and dial the validated IP literal.
		// The URL hostname still supplies the HTTP Host and TLS server name.
		transport := &http.Transport{
			DialContext:            publicDialer(lookup, (&net.Dialer{}).DialContext),
			MaxResponseHeaderBytes: 64 << 10,
			DisableKeepAlives:      true,
		}
		client = &http.Client{Transport: transport, Timeout: timeout}
	}
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024
	}
	if maxHops <= 0 {
		maxHops = 5
	}
	boundedClient := *client
	boundedClient.Jar = nil
	if boundedClient.Timeout <= 0 {
		boundedClient.Timeout = timeout
	}
	return &URLFetcher{client: &boundedClient, lookup: lookup, maxBytes: maxBytes, maxHops: maxHops, timeout: timeout}
}

func (f *URLFetcher) Fetch(ctx context.Context, rawURL string) (URLFetchResult, error) {
	requestCtx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	if err := f.validate(requestCtx, rawURL); err != nil {
		return URLFetchResult{}, err
	}
	hops := 0
	client := *f.client
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		hops++
		if hops > f.maxHops {
			return errors.New("url redirect limit exceeded")
		}
		// The source URL can contain private query parameters.
		req.Header.Del("Referer")
		return f.validate(requestCtx, req.URL.String())
	}
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return URLFetchResult{}, err
	}
	request.Header.Set("User-Agent", requestUserAgent)
	request.Header.Set("Accept", requestAccept)
	response, err := client.Do(request)
	if err != nil {
		return URLFetchResult{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 || response.StatusCode == http.StatusPartialContent {
		return URLFetchResult{}, ErrFetchStatus
	}
	limited := io.LimitReader(response.Body, f.maxBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return URLFetchResult{}, err
	}
	if int64(len(body)) > f.maxBytes {
		return URLFetchResult{}, ErrResponseTooLarge
	}
	return URLFetchResult{URL: rawURL, FinalURL: response.Request.URL.String(), MediaType: response.Header.Get("Content-Type"), Body: body, FetchedAt: time.Now().UTC(), Redirects: hops}, nil
}

func (f *URLFetcher) validate(ctx context.Context, rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.User != nil || parsed.Hostname() == "" || len(rawURL) > 2048 {
		return ErrBlockedDestination
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return ErrUnsupportedScheme
	}
	port := parsed.Port()
	if port != "" && !(parsed.Scheme == "http" && port == "80") && !(parsed.Scheme == "https" && port == "443") {
		return ErrBlockedDestination
	}
	_, err = publicAddresses(ctx, strings.TrimSuffix(strings.ToLower(parsed.Hostname()), "."), f.lookup)
	return err
}

func publicAddresses(ctx context.Context, host string, lookup lookupIP) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		if blockedIP(ip) {
			return nil, ErrBlockedDestination
		}
		return []net.IP{ip}, nil
	}
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.Contains(host, "%") {
		return nil, ErrBlockedDestination
	}
	ips, err := lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve url host: %w", err)
	}
	if len(ips) == 0 {
		return nil, errors.New("resolve url host: no addresses")
	}
	for _, ip := range ips {
		if blockedIP(ip) {
			return nil, ErrBlockedDestination
		}
	}
	return ips, nil
}

func blockedIP(ip net.IP) bool {
	addr, valid := netip.AddrFromSlice(ip)
	if !valid {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return true
	}
	if addr.Is6() && !publicIPv6.Contains(addr) {
		return true
	}
	for _, network := range nonPublicNetworks {
		if network.Contains(addr) {
			return true
		}
	}
	return false
}

var publicIPv6 = netip.MustParsePrefix("2000::/3")

var nonPublicNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

type dialContext func(context.Context, string, string) (net.Conn, error)

func publicDialer(lookup lookupIP, dial dialContext) dialContext {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, ErrBlockedDestination
		}
		ips, err := publicAddresses(ctx, strings.TrimSuffix(strings.ToLower(host), "."), lookup)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			conn, dialErr := dial(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			err = dialErr
		}
		return nil, err
	}
}
