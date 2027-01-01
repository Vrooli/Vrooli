package capture

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var privateQuery = regexp.MustCompile("(?i)(token|secret|password|passwd|credential|authorization|auth|session|cookie|key|signature|assertion|ticket|^sig$|^jwt$|^bearer$|^code$)")

func PublicURL(raw string) (*url.URL, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || len(raw) > 2048 || u.User != nil || !strings.Contains(u.Hostname(), ".") || net.ParseIP(u.Hostname()) != nil || u.Port() != "" || strings.ContainsAny(raw, "\\\x00\r\n") || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("Enter a public HTTP or HTTPS page without credentials or a custom port.")
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return nil, errors.New("Check the query in this address.")
	}
	for k := range q {
		if privateQuery.MatchString(k) {
			return nil, errors.New("Remove sign-in or secret parameters before capturing.")
		}
	}
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.RawFragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u, nil
}

var reserved = []netip.Prefix{}

func init() {
	for _, block := range strings.Fields("0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.31.196.0/24 192.52.193.0/24 192.88.99.0/24 192.175.48.0/24 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 2001::/23 2001:db8::/32 2002::/16 3fff::/20") {
		reserved = append(reserved, netip.MustParsePrefix(block))
	}
}
func publicAnswers(ips []netip.Addr) bool {
	for _, ip := range ips {
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
			return false
		}
		for _, r := range reserved {
			if r.Contains(ip) {
				return false
			}
		}
	}
	return len(ips) > 0
}
func resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil || !publicAnswers(ips) {
		return nil, errors.New("The host must resolve only to public addresses.")
	}
	return ips, nil
}

// Source reads never follow redirects or use a proxy. Resolve every address
// before connecting to any, and pin the dial to the validated IPs.
func Fetch(ctx context.Context, u *url.URL) (*http.Response, []byte, error) {
	return fetch(ctx, u, "text/html,application/xhtml+xml", 4<<20)
}

func fetch(ctx context.Context, u *url.URL, accept string, limit int64) (*http.Response, []byte, error) {
	ips, e := resolve(ctx, u.Hostname())
	if e != nil {
		return nil, nil, e
	}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		d := net.Dialer{Timeout: 4 * time.Second}
		for _, ip := range ips {
			var conn net.Conn
			conn, err = d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, err
	}}
	client := &http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if e != nil {
		return nil, nil, e
	}
	req.Header.Set("Accept", accept)
	res, e := client.Do(req)
	if e != nil {
		return nil, nil, errors.New("Could not read the public page. Check the address and retry.")
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		return res, nil, errors.New("The address redirects. Capture its final public address instead.")
	}
	if res.StatusCode != 200 {
		return res, nil, errors.New("The server did not return a successful page.")
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind == "" || !strings.Contains(","+accept+",", ","+kind+",") {
		return res, nil, errors.New("Unexpected media type for this address.")
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || len(raw) == 0 || int64(len(raw)) > limit {
		return res, nil, errors.New("The response was empty, incomplete or too large.")
	}
	return res, raw, nil
}
