package verification

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func TestSiteAuthorizationPrecedesEveryNewCheckout(t *testing.T) {
	s, db := fixtureService(t)
	s.origins = []string{"https://example.com"}
	s.provisioned = func() bool { return true }
	in := contract.Input{URL: "https://example.com/release", Profile: "quick"}
	body, _ := json.Marshal(in)
	binding, err := contract.SiteBinding(contract.Digest([]byte("buyer")), in)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := contract.SiteGrantFor(binding, in, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(grant)
	valid := string(b)
	count := 0
	reply := valid
	code := http.StatusOK
	s.connect = func(_ context.Context, in contract.Input) (*broker, error) {
		target, _ := url.Parse(in.URL)
		client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: contract.RefuseRedirect, Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			count++
			if req.URL.String() != "https://example.com"+grant.Path() || req.Method != "GET" || req.Header.Get("Authorization") != "" || req.Header.Get(contract.SiteBindingHeader) != "" {
				t.Fatal("probe touched another endpoint or carried private authority")
			}
			h := http.Header{"Content-Type": {"application/json"}}
			if code == http.StatusFound {
				h.Set("Location", "https://example.com/release")
			}
			return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(reply))}, nil
		})}
		return &broker{target: target, client: client}, nil
	}
	s.execute = func(context.Context, contract.Input, *contract.Report, source) map[string][]byte {
		t.Fatal("browser launched for a probe or revoked grant")
		return nil
	}
	h := router(s)
	if call(h, "POST", contract.Path, "missing", body).Code != 403 || count != 0 {
		t.Fatal("missing binding touched site")
	}
	check := func(want string) {
		t.Helper()
		r := boundCall(h, "POST", contract.PreflightPath, "", body, binding)
		var p contract.Preflight
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil || !p.Valid() || p.Reason != want || strings.Contains(r.Body.String(), binding) {
			t.Fatalf("preflight %d %s", r.Code, r.Body)
		}
	}
	check("site_authorized")
	code = http.StatusFound
	check("site_grant_required")
	code = http.StatusOK
	for _, reply = range []string{
		valid + "{}", strings.Repeat(" ", contract.MaxSiteGrant) + valid,
		strings.Replace(valid, `"version":1`, `"version":1,"version":1`, 1),
		strings.Replace(valid, in.Fingerprint(), contract.Digest(nil), 1),
		strings.Replace(valid, grant.ExpiresAt.Format(time.RFC3339Nano), "2001-01-01T00:00:00Z", 1),
	} {
		check("site_grant_required")
	}
	if boundCall(h, "POST", contract.Path, "revoked", body, binding).Code != 403 || count != 8 {
		t.Fatalf("authorized stale grant or followed redirect, reads %d", count)
	}
	var rows int
	if db.QueryRow("SELECT count(*) FROM device_verifications").Scan(&rows) != nil || rows != 0 {
		t.Fatal("probe created a job")
	}
}

func TestSiteLimitsAreIsolatedAcrossOrigins(t *testing.T) {
	a := siteAdmission{limit: maxConcurrentJobs, origins: map[string]siteWindow{}}
	now := time.Now()
	first := a.acquire("one", now, true)
	second := a.acquire("two", now, true)
	if first == nil || second == nil || a.acquire("one", now, false) != nil || a.acquire("three", now, true) != nil {
		t.Fatal("unexpected concurrent probe limit")
	}
	first()
	second()
	for i := 1; i < maxSiteProbesPerMinute; i++ {
		a.acquire("one", now, true)()
	}
	if a.acquire("one", now, true) != nil {
		t.Fatal("free probes ate reserved headroom")
	}
	for i := maxSiteProbesPerMinute; i < maxSiteReadsPerMinute; i++ {
		a.acquire("one", now, false)()
	}
	if a.acquire("one", now, false) != nil {
		t.Fatal("unbounded website traffic")
	}
	a.acquire("two", now, false)()
	a.acquire("one", now.Add(time.Minute), true)()
}
