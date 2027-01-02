package verification

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/verification/verificationtest"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
	_ "modernc.org/sqlite"
)

type verifierFunc func(context.Context, string) (identity.Principal, error)

func (v verifierFunc) Verify(c context.Context, s string) (identity.Principal, error) { return v(c, s) }

const fixtureBearer = "verification-journey-only"

func fixtureService(t *testing.T) (service, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "checks.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	w := newWorker(environment.OSReader{})
	return service{
		policy: policyFor(environment.MapReader{}, nil, time.Now()),
		pool:   func(context.Context) (*sql.DB, error) { return db, nil },
		verifier: verifierFunc(func(_ context.Context, token string) (identity.Principal, error) {
			if token != fixtureBearer {
				return identity.Principal{}, errors.New("fixture identity rejected")
			}
			return identity.Principal{
				Kind: identity.ActorService, Verified: true, Subject: checkoutauth.Role.Principal(commerce),
				Audience: checkoutauth.Role.Audience, Scopes: []string{checkoutauth.Role.Scope},
			}, nil
		}),
		execute: w.execute, provisioned: w.provisioned,
	}, db
}

func router(s service) http.Handler {
	r := mux.NewRouter()
	s.module().Mount(r)
	if s.dedicated {
		return r
	}
	return operator.Open(r)
}

// Locally orchestrated by the LPBS delivery test. Never linked into production.
// The isolated test database and service principal can only run local fixtures.
func TestWebsiteVerificationJourneyServer(t *testing.T) {
	if os.Getenv("VROOLI_VERIFICATION_JOURNEY") != "1" {
		t.Skip("LPBS journey harness only")
	}
	s, _ := fixtureService(t)
	s.policy = policyFor(environment.OSReader{}, nil, time.Now())
	if os.Getenv("VROOLI_RUNTIME_RELEASE_ID") != "" {
		s.policy = loadPolicy(environment.OSReader{})
	}
	if os.Getenv("VROOLI_VERIFICATION_JOURNEY_TLS_SITE") == "1" {
		dir := os.Getenv("VROOLI_VERIFICATION_JOURNEY_SITE_DIR")
		if !filepath.IsAbs(dir) {
			t.Fatal("site grants require a disposable absolute directory")
		}
		s.origins = []string{"https://example.com"}
		s.connect = siteTLS(t, strings.Replace(string(healthy), "</head>", `<link rel="stylesheet" href="/theme.css"></head>`, 1), dir)
	}
	server := httptest.NewServer(router(s))
	defer server.Close()
	fmt.Printf("VERIFICATION_URL=%s\n", server.URL)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func call(h http.Handler, method, path, key string, body []byte) *httptest.ResponseRecorder {
	return boundCall(h, method, path, key, body, "")
}

func boundCall(h http.Handler, method, path, key string, body []byte, binding string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if path != contract.CapacityPath {
		owner, _ := contract.OwnerFor(contract.Digest([]byte("buyer")))
		req.Header.Set(contract.OwnerHeader, owner)
	}
	if binding != "" {
		req.Header.Set(contract.SiteBindingHeader, binding)
	}
	req.Header.Set("Authorization", "Bearer "+fixtureBearer)
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestChromiumVerification(t *testing.T) { // [REQ:DVC-P0-029]
	if testing.Short() {
		t.Skip("real Chromium fixture")
	}
	s, _ := fixtureService(t)
	h := router(s)
	for _, name := range []string{"healthy", "broken"} {
		t.Run(name, func(t *testing.T) {
			input := contract.Input{
				URL: "fixture://" + name, Profile: "standard", ExpectText: "Ready",
				Interaction: &contract.Interaction{Click: "Show details", ExpectText: "Details"},
			}
			body, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			res := call(h, "POST", contract.Path, name, body)
			var result contract.Report
			t.Log(res.Body.String())
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &result) != nil {
				t.Fatalf("request returned %d", res.Code)
			}
			want := contract.Passed
			if name == "broken" {
				want = contract.Failed
			}
			if result.Status != want || result.DurationMS <= 0 || result.DurationMS > contract.MaxExecution.Milliseconds() ||
				len(result.Checks) != 14 || len(result.Evidence) != 2 || result.Requests < 2 || result.ResponseBytes == 0 {
				t.Fatalf("expected complete %s report", want)
			}
			if bytes.Contains(res.Body.Bytes(), []byte("private fixture diagnostic")) {
				t.Fatal("leaked a page diagnostic")
			}
			for _, check := range result.Checks {
				expected := want
				if check.Name == "page" {
					expected = contract.Passed
				}
				if check.Status != expected {
					t.Errorf("%s %s: %s, wanted %s", check.Viewport, check.Name, check.Status, expected)
				}
				if check.Name == "accessibility" && !strings.HasPrefix(check.Detail, "axe "+assets.AxeVersion+" ") {
					t.Errorf("expected axe %s observation, got %q", assets.AxeVersion, check.Detail)
				}
				if name == "healthy" && check.Name == "network" && !strings.Contains(check.Detail, "1 request,") {
					t.Errorf("expected one page request on %s, got %q", check.Viewport, check.Detail)
				}
				if name == "broken" && check.Name == "accessibility" && !strings.Contains(check.Detail, "image-alt (1 element)") {
					t.Errorf("missing affected rule and element count on %s, got %q", check.Viewport, check.Detail)
				}
			}
			for _, e := range result.Evidence {
				pixels := call(h, "GET", e.Path, "", nil)
				if pixels.Code != 200 || pixels.Header().Get("Content-Type") != "image/jpeg" ||
					pixels.Body.Len() != e.Bytes || contract.Digest(pixels.Body.Bytes()) != e.SHA256 {
					t.Fatal("evidence mismatch")
				}
				if out := os.Getenv("VROOLI_VERIFICATION_FIXTURE_OUTPUT"); out != "" {
					if err := os.WriteFile(filepath.Join(out, name+"-"+e.Viewport+".jpg"), pixels.Body.Bytes(), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			replay := call(router(s), "POST", contract.Path, name, body)
			if !bytes.Equal(replay.Body.Bytes(), res.Body.Bytes()) {
				t.Fatal("restart replay changed the receipt")
			}
			if result.EvidenceExpiresAt.Sub(result.StartedAt) != handoffLifetime {
				t.Fatal("unexpected retention")
			}
		})
	}
}

// Only this test transport can reach the disposable server. Keep HTTPS host
// checks, certificate verification, redirect refusal, headers and browser
// policy intact. Production never admits loopback as a website target.
func fixtureTLS(t *testing.T, body string) source {
	return siteTLS(t, body, "")
}

func siteTLS(t *testing.T, body, dir string) source {
	t.Helper()
	server := verificationtest.NewSite(t, body, dir)
	return func(ctx context.Context, in contract.Input) (*broker, error) {
		if in.Fixture() {
			return openBroker(ctx, in)
		}
		target, err := url.Parse(in.URL)
		if err != nil || target.Host != "example.com" {
			return nil, contract.ErrPrivate
		}
		client := contract.BrokerClient(server.Dial)
		transport := client.Transport.(*http.Transport)
		transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		return &broker{target: target, client: client}, nil
	}
}

func TestApprovedOriginJourney(t *testing.T) {
	if testing.Short() {
		t.Skip("real Chromium and disposable TLS server")
	}
	s, db := fixtureService(t)
	s.origins = []string{"https://example.com"}
	input := contract.Input{URL: "https://example.com/release", Profile: "standard", ExpectText: "Ready", Interaction: &contract.Interaction{Click: "Show details", ExpectText: "Details"}}
	body, _ := json.Marshal(input)
	binding, err := contract.SiteBinding(contract.Digest([]byte("buyer")), input)
	if err != nil {
		t.Fatal(err)
	}
	g, err := contract.SiteGrantFor(binding, input, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, g.Path())
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	proof, _ := json.Marshal(g)
	if err = os.WriteFile(path, proof, 0o600); err != nil {
		t.Fatal(err)
	}
	var baseline, defect contract.Report
	// A target can contain a preview frame with the same name used by local
	// UI Health smoke checks. Only the authorized top-level page counts.
	withPreview := strings.Replace(string(broken), "</body>",
		`<iframe id="ui-smoke-frame" title="Preview" width="180" height="70" srcdoc="<p>Preview</p>"></iframe></body>`, 1)
	for _, tc := range []struct{ name, body, status, reason string }{
		{"asset", strings.Replace(string(healthy), "</head>", `<link rel="stylesheet" href="/theme.css"></head>`, 1), contract.Passed, ""},
		{"regression", withPreview, contract.Failed, "product_defect"},
		{"private", strings.Replace(string(healthy), "</body>", `<img alt="" src="https://127.0.0.1/pixel"></body>`, 1), contract.Unavailable, "request_blocked"},
		{"cross", strings.Replace(string(healthy), "</body>", `<img alt="" src="https://other.invalid/pixel"></body>`, 1), contract.Unavailable, "request_blocked"},
		{"form", strings.Replace(string(healthy), "<button ", `<form><button `, 1), contract.Unavailable, "interaction_blocked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.connect = siteTLS(t, tc.body, dir)
			res := boundCall(router(s), "POST", contract.Path, tc.name, body, binding)
			var r contract.Report
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &r) != nil || r.Status != tc.status || r.Reason != tc.reason {
				t.Fatal(res.Body.String())
			}
			t.Logf("HTTPS %s %s %s, requests=%d checks=%d images=%d", tc.name, r.Status, r.Reason, r.Requests, len(r.Checks), len(r.Evidence))
			if tc.status == contract.Unavailable {
				if len(r.Evidence) > 0 || r.ValidFor(input, r.Key) {
					t.Fatal("unavailable verification was deliverable")
				}
				return
			}
			if r.Requests != 4 || !r.ValidFor(input, tc.name) || r.SiteGrant == nil || *r.SiteGrant != g {
				t.Fatal("missing asset or receipt")
			}
			if tc.status == contract.Passed {
				baseline = r
			} else {
				defect = r
				for _, check := range r.Checks {
					if check.Name == "layout" && check.Status != contract.Failed {
						t.Errorf("missed overflow outside preview frame on %s: %s", check.Viewport, check.Detail)
					}
				}
			}
			saveExample(t, tc.name+".json", res.Body.Bytes())
			for _, e := range r.Evidence {
				image := call(router(s), "GET", e.Path, "", nil)
				if !e.ValidJPEG(image.Body.Bytes()) {
					t.Fatal("invalid image")
				}
				saveExample(t, tc.name+"-"+e.Viewport+".jpg", image.Body.Bytes())
			}
		})
	}
	if t.Failed() || baseline.ID == "" || defect.ID == "" {
		return
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.connect = siteTLS(t, string(healthy), dir)
	h := router(s)
	replay := boundCall(h, "POST", contract.Path, "asset", body, binding)
	if replay.Code != 200 || !strings.Contains(replay.Body.String(), baseline.ID) ||
		boundCall(h, "POST", contract.Path, "asset", body, contract.Digest([]byte("other"))).Code != 403 ||
		boundCall(h, "POST", contract.Path, "after-revocation", body, binding).Code != 403 {
		t.Fatal("revocation or replay check failed")
	}
	compare := contract.Path + "/" + defect.ID + "/compare/"
	res := call(router(s), "GET", compare+baseline.ID, "", nil)
	var diff contract.Comparison
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &diff) != nil || diff.Regressions != 12 || diff.Fixes != 0 || diff.Unchanged != 2 ||
		len(diff.Changes) != 12 || len(diff.Evidence) != 2 || !diff.Evidence[1].Changed {
		t.Fatal(res.Body.String())
	}
	saveExample(t, "regressions.json", res.Body.Bytes())
	t.Logf("verified %d regressions across %d viewports", diff.Regressions, len(diff.Evidence))
	other, _, err := (store{db, "other-owner"}).claim(t.Context(), "isolated", input, time.Now(), nil, maxConcurrentJobs)
	if err != nil || call(router(s), "GET", compare+other.ID, "", nil).Code != 404 ||
		call(router(s), "GET", compare+defect.ID, "", nil).Code != 409 {
		t.Fatal("comparison did not enforce scope and ordering")
	}
}

func saveExample(t *testing.T, name string, data []byte) {
	t.Helper()
	if out := os.Getenv("VROOLI_VERIFICATION_FIXTURE_OUTPUT"); out != "" {
		if err := os.WriteFile(filepath.Join(out, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
