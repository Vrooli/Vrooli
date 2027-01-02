package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestAuditReportsObservedIndexabilityAndRawHTML(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/page", http.StatusFound)
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Robots-Tag", "googlebot: noindex, nofollow")
		w.Write([]byte(`<!doctype html><html><head>
			<TITLE>Café &amp; Tea</TITLE>
			<meta CONTENT="A &quot;description&quot;" NAME="DESCRIPTION">
			<meta content="nofollow" name="robots">
			<meta name="keywords" content="café, tea">
			<link href="/page" rel="Canonical">
			<link href="https://example.test/duplicate" rel="canonical">
			</head><body>
			<h1>Actual <em>heading</em></h1>
			<script>"fake caption"</script><template><h1>fake title</h1></template>
			<p hidden>fake text</p>
			<img alt="" src="decorative.png"><img src="unlabeled.png">
			<a href="/next">Next</a><a href="https://example.test/e">External</a>
			<a href="mailto:a@example.test">Contact</a>
			</body></html>`))
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		http.Error(w, "missing", http.StatusNotFound)
	})
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	processor := &SEOProcessor{httpClient: server.Client()}
	result, err := processor.PerformSEOAudit(context.Background(), server.URL+"/redirect", 1)
	if err != nil {
		t.Fatal(err)
	}
	technical := result.TechnicalAudit
	if technical.FinalURL != server.URL+"/page" || !technical.HasHTTPS ||
		technical.MetaTags.Title != "Café & Tea" || technical.MetaTags.TitleLength != 10 ||
		technical.MetaTags.Description != `A "description"` || technical.MetaTags.Keywords != "café, tea" ||
		!slices.Equal(technical.CanonicalURLs, []string{server.URL + "/page", "https://example.test/duplicate"}) ||
		!slices.Equal(technical.RobotsMeta, []string{"robots: nofollow"}) {
		t.Fatalf("unexpected technical evidence: %+v", technical)
	}
	response, err := server.Client().Get(server.URL + "/page")
	if err != nil {
		t.Fatal(err)
	}
	served, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(served)
	if technical.ResponseBodySHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("audit response digest does not match independently fetched input: %q", technical.ResponseBodySHA256)
	}
	content := result.ContentAudit
	if content.WordCount != 5 || content.InternalLinks != 1 || content.ExternalLinks != 1 ||
		content.Images != 2 || content.ImagesWithAlt != 1 || !slices.Equal(content.Headers, []string{"H1: Actual heading"}) {
		t.Fatalf("unexpected raw HTML evidence: %+v", content)
	}
	codes := issueCodes(result)
	for _, code := range []string{"multiple_canonicals", "noindex_declared", "missing_image_alt"} {
		if !slices.Contains(codes, code) {
			t.Errorf("missing issue %q in %v", code, codes)
		}
	}
	missing, err := processor.PerformSEOAudit(context.Background(), server.URL+"/missing", 1)
	if err != nil {
		t.Fatal(err)
	}
	if missing.Score != nil || !slices.Equal(issueCodes(missing), []string{"unexpected_http_status", "non_html_response"}) {
		t.Fatalf("non-HTML error was scored or reported as an HTML diagnosis: %+v", missing)
	}
}

func issueCodes(audit *SEOAuditResponse) []string {
	codes := make([]string, 0, len(audit.Issues))
	for _, issue := range audit.Issues {
		codes = append(codes, issue.Code)
	}
	return codes
}
