package access

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"tunnel-manager/internal/httpc"
)

// maxAnswer is how much of an answer is read to compare it.
const maxAnswer = 256 << 10

// answer is what one request got.
type answer struct {
	status   int
	location *url.URL
	kind     string
	body     []byte
	ray      string
	// passedOn says that Cloudflare got the answer from what lies behind it,
	// and didn't make it itself: a challenge, a block and an error page of its
	// own lack the mark that it puts on everything it passes on.
	passedOn bool
}

// StrangerOptions wires the look from outside. Everything but the timeout is
// empty except in tests.
type StrangerOptions struct {
	Timeout time.Duration
	// Resolvers are asked in turn.
	Resolvers []Resolver
	// ResolverDoer carries the questions to them.
	ResolverDoer httpc.Doer
	// Dial opens the connection to the address the resolver named.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Roots are the certificate authorities; nil means the system's.
	Roots *x509.CertPool
	// OwnNetworks lists the networks this computer is in.
	OwnNetworks func() []netip.Prefix
}

// Resolver is a public resolver that answers over HTTPS. Its URL names it by
// IP address, so that finding it needs no resolver and the certificate proves
// that nobody in this network answers in its place.
type Resolver struct{ Name, URL string }

func publicResolvers() []Resolver {
	return []Resolver{
		{"1.1.1.1", "https://1.1.1.1/dns-query"},
		{"8.8.8.8", "https://8.8.8.8/resolve"},
	}
}

// Stranger makes requests the way somebody without any tie to this computer or
// this account would.
type Stranger struct{ o StrangerOptions }

// NewStranger builds it.
func NewStranger(o StrangerOptions) *Stranger {
	if o.Timeout == 0 {
		o.Timeout = 6 * time.Second
	}
	if o.Dial == nil {
		o.Dial = (&net.Dialer{Timeout: o.Timeout}).DialContext
	}
	if len(o.Resolvers) == 0 {
		o.Resolvers = publicResolvers()
	}
	if o.OwnNetworks == nil {
		o.OwnNetworks = ownNetworks
	}
	if o.ResolverDoer == nil {
		o.ResolverDoer = plainClient(o.Timeout, o.Dial, nil)
	}
	return &Stranger{o}
}

// plainClient brings no cookies, no credentials and no proxy, and follows no
// redirect, because where the first answer leads is the answer.
func plainClient(timeout time.Duration, dial func(context.Context, string, string) (net.Conn, error), roots *x509.CertPool) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         dial,
			TLSClientConfig:     &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: timeout,
			IdleConnTimeout:     timeout,
		},
	}
}

// NewLocal is the client that asks the apps on this computer.
func NewLocal(timeout time.Duration) httpc.Doer {
	return plainClient(timeout, (&net.Dialer{Timeout: timeout}).DialContext, nil)
}

// visit is one stranger at one host: a client used for nothing else, whose
// every connection goes to the address the public resolver named.
type visit struct {
	host   string
	client *http.Client
	proof  Proof
	// unreachable is why no request can be made at all.
	unreachable error
}

// arrive looks the host up and asks Cloudflare itself how the connection
// looks from its side.
func (s *Stranger) arrive(ctx context.Context, host string) *visit {
	v := &visit{host: host}
	address, err := s.resolve(ctx, host, &v.proof)
	if err != nil {
		v.unreachable = err
		v.proof.Missing = err.Error()
		return v
	}
	v.proof.Address = address.String()
	to := net.JoinHostPort(address.String(), "443")
	v.client = plainClient(s.o.Timeout, func(ctx context.Context, network, _ string) (net.Conn, error) {
		return s.o.Dial(ctx, network, to)
	}, s.o.Roots)

	trace, err := v.get(ctx, "/cdn-cgi/trace")
	switch {
	case err != nil:
		v.proof.Missing = fmt.Sprintf("Cloudflare doesn't say how this connection looks to it: %v", err)
		return v
	case trace.status != http.StatusOK || trace.ray == "":
		v.proof.Missing = "Cloudflare doesn't say how this connection looks to it"
		return v
	}
	for line := range strings.Lines(string(trace.body)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch key {
		case "warp":
			v.proof.Warp = value
		case "gateway":
			v.proof.Gateway = value
		}
	}
	if v.proof.Warp != "off" || v.proof.Gateway != "off" {
		v.proof.Missing = fmt.Sprintf("this computer isn't a stranger to Cloudflare (warp=%s, gateway=%s)", orNothing(v.proof.Warp), orNothing(v.proof.Gateway))
	}
	return v
}

func orNothing(s string) string {
	if s == "" {
		return "not told"
	}
	return s
}

func (v *visit) leave() {
	if v.client != nil {
		v.client.CloseIdleConnections()
	}
}

func (v *visit) get(ctx context.Context, path string) (answer, error) {
	if v.unreachable != nil {
		return answer{}, v.unreachable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+v.host+path, nil)
	if err != nil {
		return answer{}, err
	}
	return fetch(v.client, req)
}

func fetch(doer httpc.Doer, req *http.Request) (answer, error) {
	// Access leads a browser to the sign-in and answers a program with a bare
	// refusal, which couldn't be told from the app's own.
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := doer.Do(req)
	if err != nil {
		return answer{}, withoutURL(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return answer{}, fmt.Errorf("the answer broke off: %w", err)
	}
	a := answer{status: resp.StatusCode, body: body, ray: resp.Header.Get("Cf-Ray"),
		passedOn: resp.Header.Get("Cf-Cache-Status") != "" && resp.Header.Get("Cf-Mitigated") == ""}
	a.kind, _, _ = strings.Cut(strings.ToLower(resp.Header.Get("Content-Type")), ";")
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		a.location, _ = resp.Location()
	}
	return a, nil
}

// sharedByCarriers is used behind a provider's own translation, and by private
// networks laid over the internet.
var sharedByCarriers = netip.MustParsePrefix("100.64.0.0/10")

// ownNetworks are the networks on this computer's interfaces, the loopback
// aside. In IPv6 a home's addresses are public ones.
func ownNetworks() []netip.Prefix {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []netip.Prefix
	for _, one := range interfaces {
		if one.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := one.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addresses {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out = append(out, p.Masked())
			}
		}
	}
	return out
}

// resolve asks the public resolvers, never this computer's own.
func (s *Stranger) resolve(ctx context.Context, host string, proof *Proof) (netip.Addr, error) {
	var last error
	for _, r := range s.o.Resolvers {
		for _, kind := range []string{"A", "AAAA"} {
			address, err := s.ask(ctx, r, host, kind)
			if err != nil {
				last = err
				continue
			}
			proof.Resolver = r.Name
			return address, nil
		}
	}
	return netip.Addr{}, last
}

func (s *Stranger) ask(ctx context.Context, r Resolver, host, kind string) (netip.Addr, error) {
	none := netip.Addr{}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL+"?"+url.Values{"name": {host}, "type": {kind}}.Encode(), nil)
	if err != nil {
		return none, err
	}
	req.Header.Set("Accept", "application/dns-json")
	resp, err := s.o.ResolverDoer.Do(req)
	if err != nil {
		return none, fmt.Errorf("the public resolver %s doesn't answer: %w", r.Name, withoutURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	var reply struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if resp.StatusCode != http.StatusOK {
		return none, fmt.Errorf("the public resolver %s refused (HTTP %d)", r.Name, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&reply); err != nil {
		return none, fmt.Errorf("the public resolver %s can't be understood: %w", r.Name, err)
	}
	for _, a := range reply.Answer {
		address, err := netip.ParseAddr(a.Data)
		if err != nil {
			continue
		}
		return s.publicAddress(address.Unmap())
	}
	return none, fmt.Errorf("the public resolver %s knows no address for this name", r.Name)
}

func (s *Stranger) publicAddress(address netip.Addr) (netip.Addr, error) {
	none := netip.Addr{}
	if !address.IsGlobalUnicast() || address.IsPrivate() || sharedByCarriers.Contains(address) {
		return none, errors.New("the name leads into a private network")
	}
	if slices.ContainsFunc(s.o.OwnNetworks(), func(p netip.Prefix) bool { return p.Contains(address) }) {
		return none, errors.New("the name leads into this computer's own network, not to Cloudflare")
	}
	return address, nil
}
