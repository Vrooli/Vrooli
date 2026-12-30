package verification

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBrokerOnlySendsApprovedAnonymousGET(t *testing.T) { // [REQ:DVC-P0-030]
	target, _ := url.Parse("https://fixture.invalid/release")
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: contract.RefuseRedirect}
	calls := 0
	client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Host != target.Host || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected request")
		}
		res := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}
		res.Header.Set("Content-Type", "text/plain")
		res.Header.Set("Set-Cookie", "private")
		switch r.URL.Path {
		case "/redirect":
			res.StatusCode = 302
			res.Header.Set("Location", "http://127.0.0.1/")
		case "/blocked":
			res.StatusCode = 403
		case "/oversize":
			res.ContentLength = maxResource + 1
		case "/bad":
			res.StatusCode = 502
		}
		return res, nil
	})
	b := broker{target: target, client: client}
	for _, q := range []fetch{
		{Method: "POST", URL: target.String()},
		{Method: "GET", URL: "https://fixture.invalid/admin", Kind: "document"},
		{Method: "GET", URL: "http://fixture.invalid/release"},
		{Method: "GET", URL: "https://user@fixture.invalid/"},
		{Method: "GET", URL: "https://fixture.invalid.attacker.org/app.js"},
		{Method: "GET", URL: "https://127.0.0.1/"},
		{Method: "GET", URL: "file:///etc/hosts"},
	} {
		if got := b.get(t.Context(), q); got.Error != "request_blocked" {
			t.Fatal("accepted a blocked resource")
		}
	}
	if calls != 0 {
		t.Fatal("blocked request reached transport")
	}
	for _, tc := range []struct {
		path   string
		code   int
		reason string
	}{
		{"/release", 200, ""},
		{"/asset.js?version=2", 200, ""},
		{"/bad", 502, ""},
		{"/redirect", 0, "redirect_blocked"},
		{"/blocked", 0, "access_refused"},
		{"/oversize", 0, "resource_too_large"},
	} {
		got := b.get(t.Context(), fetch{Method: "GET", URL: "https://fixture.invalid" + tc.path})
		if got.Error != tc.reason || got.Status != tc.code || got.Headers["set-cookie"] != "" {
			t.Errorf("unexpected result for %s: %+v", tc.path, got)
		}
	}
	if calls != 6 {
		t.Fatalf("unexpected redirect or retry: %d calls", calls)
	}
}

func TestTransferBudgetFailsClosed(t *testing.T) {
	e := exchange{bytes: maxTransfer - 1}
	count := 0
	send := func(any) error { count++; return nil }
	if !e.send(response{Body: []byte{1}}, send) || e.send(response{Body: []byte{2}}, send) || e.send(response{}, send) ||
		e.bytes != maxTransfer || e.failure != "transfer_limit" || count != 1 {
		t.Fatalf("unexpected transfer count %d", count)
	}
}
