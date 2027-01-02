// Package verificationtest supplies the single disposable HTTPS site used by
// browser and checkout tests. No scenario binary imports this helper.
package verificationtest

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

type Site struct {
	*httptest.Server
	pin contract.HTTPSPin
}

func NewSite(t *testing.T, body, dir string) Site {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.TLS.ServerName != "example.com" || r.Host != "example.com" || r.Method != "GET" ||
			r.Header.Get("Cookie") != "" || r.Header.Get(contract.OwnerHeader) != "" || r.Header.Get("Authorization") != "" || r.Header.Get(contract.SiteBindingHeader) != "" ||
			r.Header.Get("Referer") != "" || r.Header.Get("User-Agent") != "Device-Control-Verification/1.0" {
			t.Error("a forbidden request reached the fixture")
		}
		if dir != "" && strings.HasPrefix(r.URL.Path, "/.well-known/vrooli-website-verification/") {
			binding := strings.TrimSuffix(filepath.Base(r.URL.Path), ".json")
			if (contract.SiteGrant{Binding: binding}).Path() != r.URL.Path || r.URL.RawQuery != "" || r.Header.Get("Cache-Control") != "no-cache" {
				t.Error("unsafe grant request")
				http.NotFound(w, r)
				return
			}
			f, err := os.OpenInRoot(dir, r.URL.Path[1:])
			if err != nil {
				http.NotFound(w, r)
				return
			}
			defer f.Close()
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.Copy(w, io.LimitReader(f, contract.MaxSiteGrant+1))
			return
		}
		switch r.URL.Path {
		case "/theme.css":
			w.Header().Set("Content-Type", "text/css")
			_, _ = io.WriteString(w, "h1 { color: navy }")
		case "/release":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	// The test destination is never dialed. A private adapter only accepts
	// the reviewed authority and the one synthetic, public DNS answer.
	pin, err := contract.PinHTTPS("example.com", []netip.Addr{netip.MustParseAddr("93.184.216.34")})
	if err != nil {
		t.Fatal(err)
	}
	return Site{server, pin}
}

func (s Site) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	if destination, err := s.pin.Destination(address); err != nil || network != "tcp" || destination != "93.184.216.34:443" {
		return nil, contract.ErrPrivate
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", s.Listener.Addr().String())
}
