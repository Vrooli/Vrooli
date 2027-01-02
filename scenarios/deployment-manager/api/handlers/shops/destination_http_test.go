package shops

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestOwnerOriginRequiresLocalDiscovery(t *testing.T) {
	for _, raw := range []string{
		"http://localhost", "http://127.0.0.1:0", "http://127.0.0.1:65536",
		"http://localhost.invalid:4321", "https://example.org:443", "http://10.0.0.1:4000",
		"http://0.0.0.0:4321", "http://[::]:4321", "ssh://127.0.0.1:4000",
		"http://user:pass@127.0.0.1:4321", "http://127.0.0.1:4321/other",
		"http://127.0.0.1:4321?x", "http://127.0.0.1:4321#x", "//127.0.0.1:4321",
	} {
		if _, err := ownerOrigin(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for raw, want := range map[string]string{
		"http://localhost:4321/": "http://127.0.0.1:4321",
		"http://127.0.0.1:4321":  "http://127.0.0.1:4321",
		"https://[::1]:443":      "https://[::1]:443",
	} {
		u, err := ownerOrigin(raw)
		if err != nil || u.String() != want {
			t.Errorf("%s: got %v, %v", raw, u.String(), err)
		}
	}
	a := Destination{Resolve: func(context.Context, string) (string, error) {
		t.Fatal("looked up an unsupported owner")
		return "", nil
	}}
	if _, err := a.ownerAPI(t.Context(), "example", "Bearer fixture"); err == nil {
		t.Fatal("accepted unsupported owner")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func stubRedirect(r *http.Request, target string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusTemporaryRedirect, Request: r,
		Header: http.Header{"Location": {target}}, Body: http.NoBody,
	}
}

func TestOwnerRoutingAndRedirects(t *testing.T) {
	const address = "http://127.0.0.1:4343"
	for _, test := range []struct{ service, wantAuth string }{
		{"scenario-to-plugin", "Bearer session"},
		{"scenario-to-extension", ""},
	} {
		t.Run(test.service, func(t *testing.T) {
			calls := 0
			base := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Scheme+"://"+r.URL.Host != address || r.Host != r.URL.Host || r.Header.Get("Authorization") != test.wantAuth {
					t.Fatal("request escaped its owner or used the wrong credentials")
				}
				if r.Method == http.MethodPost && (r.URL.Query().Get("profile") != "local&x=1" || len(r.URL.Query()) != 1) {
					t.Fatalf("unexpected query %s", r.URL.RawQuery)
				}
				return stubRedirect(r, "http://127.0.0.1:4444/other"), nil
			})}
			a := Destination{client: base, Resolve: func(_ context.Context, service string) (string, error) {
				if service != test.service {
					t.Fatalf("resolved %q", service)
				}
				return address, nil
			}}
			api, err := a.ownerAPI(t.Context(), test.service, "Bearer session")
			if err != nil {
				t.Fatal(err)
			}
			params := url.Values{"profile": {"local&x=1"}}
			if err := api.request(t.Context(), "POST", "/api/v1/private", params, "application/json", []byte("{}"), nil); err == nil {
				t.Fatal("accepted a redirect")
			}
			if test.service == "scenario-to-extension" {
				_, err = api.downloadExtension(t.Context(), destinationConfig{Build: "fixture"}, 3)
			} else {
				_, err = api.pluginBytes(t.Context(), "vega", params, "")
			}
			if err == nil {
				t.Fatal("accepted a redirected archive")
			}
			if calls != 2 || base.CheckRedirect != nil {
				t.Fatalf("got %d calls, changed injected client: %v", calls, base.CheckRedirect != nil)
			}
		})
	}
}

func TestChromeRequestRejectsRouteSubstitutionAndRedirects(t *testing.T) {
	calls := 0
	a := Destination{client: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://chromewebstore.googleapis.com/v2/items/abc:publish" || r.Header.Get("Authorization") != "Bearer publisher" {
			t.Fatal("unexpected Chrome request")
		}
		return stubRedirect(r, "https://other.invalid/collect"), nil
	})}}
	api := a.chromeAPI("publisher")
	for _, path := range []string{"https://other.invalid", "//other.invalid", "/x/../y", "/x%2fy", "/x#y", "/x?y", "/x\\y", ""} {
		if err := api.request(t.Context(), "GET", path, nil, "", nil, nil); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	if calls != 0 {
		t.Fatal("sent a request for an invalid path")
	}
	if err := api.request(t.Context(), "POST", "/v2/items/abc:publish", nil, "application/json", []byte("{}"), nil); err == nil {
		t.Fatal("accepted a redirect")
	}
	if calls != 1 {
		t.Fatalf("got %d requests", calls)
	}
}

func TestChromeAnonymousListingRedirects(t *testing.T) {
	item := strings.Repeat("a", 32)
	path := "/detail/slug/" + item
	for _, test := range []struct {
		location string
		allowed  bool
	}{
		{path, true}, {"https://other.invalid" + path, false}, {"http://chromewebstore.google.com" + path, false},
		{"https://chromewebstore.google.com:444" + path, false}, {"https://user@chromewebstore.google.com" + path, false},
	} {
		calls := 0
		a := Destination{public: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Header.Get("Authorization") != "" {
				t.Fatal("unexpected Chrome credentials")
			}
			if calls == 1 {
				return stubRedirect(r, test.location), nil
			}
			if !test.allowed {
				t.Fatal("sent an off-origin or credentialed request")
			}
			html := fmt.Sprintf("<link rel='canonical' href='https://chromewebstore.google.com%s'>", path)
			return &http.Response{StatusCode: 200, Request: r, Body: io.NopCloser(strings.NewReader(html))}, nil
		})}}
		if a.publicItem(t.Context(), item) != test.allowed {
			t.Errorf("wrong redirect result for %s", test.location)
		}
	}
}
