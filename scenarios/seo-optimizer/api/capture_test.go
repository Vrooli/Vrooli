package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"seo-optimizer-api/internal/capture"
)

type fixturePage string

func (f fixturePage) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(string(f))), Request: r}, nil
}

const sectionFixture = `<!DOCTYPE html><html><head><base target="_self"><base href="%s"><base href="/ignored"><title>Delivery instructions</title><meta name="viewport" content="width=device-width"><meta name="description" content="How to find your delivery"><link rel="canonical" href="https://example.com/en/download?lang=en"></head><body><h1>Delivery</h1><a aria-label="My files" href="#files">Go</a><h2 id="files">Find the download</h2></body></html>`

// [REQ:SEO-AUDIT-CORE]
func TestAuditRetainsFragmentAndDocumentIdentity(t *testing.T) {
	const page = "https://example.com/en/download?lang=en"
	for _, base := range []string{"/", "/en/download", "/en/download?lang=en"} {
		body := fmt.Sprintf(sectionFixture, base)
		proc := &SEOProcessor{httpClient: &http.Client{Transport: fixturePage(body)}}
		r, e := proc.PerformSEOAudit(t.Context(), page, 1)
		if e != nil || r.Score == nil || len(r.ContentAudit.Actions) != 1 || r.ContentAudit.InternalLinks != 1 {
			t.Fatal(r, e)
		}
		a := r.ContentAudit.Actions[0]
		if a.Href != "#files" || a.Label != "My files" || a.Base != "https://example.com"+base || a.Resolved != a.Base+"#files" {
			t.Fatal(a)
		}
		broken := base != "/en/download?lang=en"
		if broken != slices.Contains(issueCodes(r), "fragment_destination_mismatch") || broken && *r.Score >= 100 {
			t.Fatal(*r.Score, r.Issues)
		}
		u, _ := capture.PublicURL(page)
		imp, raw, e := capturePage(context.Background(), captureRequest{URL: page, HTML: &body}, u)
		if e != nil || string(raw) != body || imp.Status != "imported" || imp.Browser.Status != "skipped" || imp.Links[0].Status == "pass" || broken != (imp.Links[0].Status == "fail") {
			t.Fatal(imp, e)
		}
	}
}

func TestOnlyBothVisitorViewsCanVerifySection(t *testing.T) {
	key := capture.Digest([]byte("#section"))
	for _, tc := range []struct{ desktop, mobile, want string }{{"pass", "pass", "pass"}, {"pass", "", "unknown"}, {"fail", "pass", "fail"}, {"", "fail", "fail"}} {
		r := capture.Report{}
		doc := auditDocument{links: []capture.Link{{Href: "#section", Status: "unknown"}}}
		evaluateCapture(&r, doc, nil, capture.BrowserView{Actions: map[string]string{key: tc.desktop}}, capture.BrowserView{Actions: map[string]string{key: tc.mobile}})
		if got := r.Checks[len(r.Checks)-1]; got.ID != "navigation" || got.Status != tc.want || r.Links[0].Status != tc.want {
			t.Fatal(tc, got)
		}
	}
}

func TestPublicCaptureLive(t *testing.T) {
	raw := os.Getenv("SEO_CAPTURE_LIVE_URL")
	if raw == "" {
		t.Skip("set SEO_CAPTURE_LIVE_URL for public Device Control integration")
	}
	u, e := capture.PublicURL(raw)
	if e != nil {
		t.Fatal(e)
	}
	r, _, e := capturePage(t.Context(), captureRequest{URL: raw}, u)
	t.Log(r.Status, r.Source.Status, r.Title, r.Browser.Status, r.Browser.Detail, len(r.Browser.Screenshot), r.Mobile.Status, r.Mobile.Detail, len(r.Mobile.Screenshot), r.Checks)
	if e != nil || r.Source.Status != "ok" || r.Status != "verified" {
		t.Fatal("Incomplete public capture", e)
	}
}
