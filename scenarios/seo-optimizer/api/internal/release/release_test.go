package release

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"seo-optimizer-api/internal/capture"
)

// [REQ:SEO-AUDIT-CORE]
func TestReleaseEvidence(t *testing.T) {
	now := time.Now().UTC()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 1200, 630))); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	hash := capture.Digest(out.Bytes())
	if err := os.WriteFile(filepath.Join(dir, hash), out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	route := Route{"https://example.test/", "Find a book", "https://example.test/#catalog", "library-6"}
	m := Manifest{Exposure: "public", Routes: []Route{route}}
	obs := func() Observation {
		e := capture.Evidence{Status: "ok", SHA256: strings.Repeat("a", 64), HTTPStatus: 200}
		p := capture.Report{URL: route.URL, ObservedAt: now.Format(time.RFC3339Nano), Status: "verified", Source: e, Browser: e, Mobile: e, H1: route.Heading, Canonical: route.URL, OGImage: "https://example.test/share.png", Links: []capture.Link{{Href: "#catalog", Status: "pass"}}}
		for _, key := range []string{"source", "browser", "title", "description", "h1", "canonical", "viewport", "ogImage", "indexable"} {
			p.Check(key, key, "pass", "")
		}
		return Observation{Page: p, Action: route.Action, Offer: route.Offer, ImageHash: hash, Assertions: map[string]string{"discovery": "pass", "alternates": "pass", "structuredData": "pass", "socialClaim": "pass", "imageAccessibility": "pass", "offer": "pass", "keyboard": "pass", "touch": "pass", "returnControl": "pass"}}
	}
	for _, tc := range []struct {
		name, want string
		edit       func(*Observation)
	}{
		{"complete", "pass", func(*Observation) {}},
		{"noindex", "fail", func(o *Observation) { o.Page.Checks[8].Status = "fail" }},
		{"duplicate canonical", "fail", func(o *Observation) { o.Page.Checks[5].Status = "fail" }},
		{"wrong host", "fail", func(o *Observation) { o.Page.Canonical = "https://other.test/" }},
		{"wrong offer", "fail", func(o *Observation) { o.Offer = "old" }},
		{"broken fragment", "fail", func(o *Observation) { o.Page.Links[0].Status = "fail" }},
		{"hidden return", "fail", func(o *Observation) { o.Assertions["returnControl"] = "fail" }},
		{"keyboard trap", "fail", func(o *Observation) { o.Assertions["keyboard"] = "fail" }},
		{"unavailable touch", "unknown", func(o *Observation) { delete(o.Assertions, "touch") }},
		{"misleading image", "fail", func(o *Observation) { o.Assertions["socialClaim"] = "fail" }},
		{"stale receipt", "unknown", func(o *Observation) { o.Page.ObservedAt = now.Add(-48 * time.Hour).Format(time.RFC3339Nano) }},
		{"missing image", "unknown", func(o *Observation) { o.ImageHash = strings.Repeat("b", 64) }},
		{"missing browser", "unknown", func(o *Observation) { o.Page.Mobile = capture.Evidence{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := obs()
			tc.edit(&o)
			result := evaluate(m, Receipt{Exposure: "public", Routes: []Observation{o}}, root, now)
			if result.State != tc.want {
				t.Fatalf("%+v", result)
			}
		})
	}
}
