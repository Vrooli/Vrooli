package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/browsercapture"
	"seo-optimizer-api/internal/capture"
	"seo-optimizer-api/internal/settings"
	"seo-optimizer-api/internal/workspace"
)

type captureArtifacts struct {
	desktop, mobile capture.BrowserView
	image           []byte
}
type captureRequest struct {
	retain    *captureArtifacts
	URL       string  `json:"url"`
	ProjectID string  `json:"projectId"`
	HTML      *string `json:"html"`
	Marker    string  `json:"marker"`
	Refresh   bool    `json:"refresh"`
}

// One pair of probes per origin, including parallel requests from other tabs.
var origins sync.Map
var captureSlots = make(chan struct{}, 3)

func registerCaptureRoutes(db *sql.DB) {
	http.HandleFunc("POST /api/capture", requireSameOrigin(func(w http.ResponseWriter, r *http.Request) {
		actor, ok := workspaceActor(w, r)
		if !ok {
			return
		}
		var in captureRequest
		if e := workspaceInput(w, r, &in); e != nil {
			workspaceReply(w, nil, e)
			return
		}
		fail := func(code int, msg string) { workspaceJSON(w, code, map[string]string{"error": msg}) }
		u, e := capture.PublicURL(in.URL)
		if e != nil {
			fail(400, e.Error())
			return
		}
		if len(in.Marker) > 180 {
			fail(400, "Use a short text marker.")
			return
		}
		if in.HTML != nil && (strings.TrimSpace(*in.HTML) == "" || len(*in.HTML) > 2<<20) {
			fail(400, "Choose a nonempty HTML file up to 2 MiB.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
		defer cancel()
		if in.ProjectID == "" {
			fail(400, "Choose a project before capturing a page.")
			return
		}
		var revision int64
		var primary bool
		// Check access again after network I/O. The same transaction binds the
		// observation to the unchanged project and appends its immutable record.
		authorized := func(report *capture.Report) bool {
			tx, p, e := workspace.Begin(ctx, db, actor, in.ProjectID)
			if e != nil {
				workspaceReply(w, nil, e)
				return false
			}
			defer tx.Rollback()
			if report == nil {
				revision = p.Revision
				primary = p.URL == in.URL
			} else if revision != p.Revision {
				workspaceReply(w, nil, workspace.ErrConflict)
				return false
			}
			if in.HTML == nil {
				policy, _, e := settings.ReadPolicy(ctx, tx, p)
				if e != nil {
					workspaceReply(w, nil, e)
					return false
				}
				if !policy.Allows(settings.Browser) || policy.Exposure != "public" {
					fail(403, "Public browser checks are off for this project. Review Settings or import HTML.")
					return false
				}
			}
			if report != nil && primary {
				data, e := json.Marshal(report)
				if e == nil {
					_, e = workspace.Put(ctx, tx, p, workspace.Record{Kind: "capture", Key: report.ID, Data: data})
				}
				if e == nil {
					e = tx.Commit()
				}
				if e != nil {
					workspaceReply(w, nil, e)
					return false
				}
			}
			return true
		}
		if !authorized(nil) {
			return
		}
		if in.HTML == nil {
			if !in.Refresh && in.Marker == "" {
				if fresh, ok := capture.Fresh(actor, in.ProjectID, in.URL); ok {
					workspaceReply(w, fresh, nil)
					return
				}
			}
			if _, busy := origins.LoadOrStore(u.Host, true); busy {
				fail(429, "Another capture is reading this website. Try again after it finishes.")
				return
			}
			defer origins.Delete(u.Host)
			select {
			case captureSlots <- struct{}{}:
				defer func() { <-captureSlots }()
			default:
				fail(429, "The browser is busy. Retry shortly.")
				return
			}
		}
		report, raw, e := capturePage(ctx, in, u)
		if e != nil {
			fail(422, e.Error())
			return
		}
		report.ID = rand.Text()
		report.Actor = actor
		if !authorized(&report) {
			return
		}
		if primary {
			capture.Store(&report, raw)
		}
		workspaceReply(w, report, nil)
	}))
}

func capturePage(ctx context.Context, in captureRequest, u *url.URL) (capture.Report, []byte, error) {
	report := capture.Report{ProjectID: in.ProjectID, URL: in.URL, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano), Status: "partial", Links: []capture.Link{}, Checks: []capture.Check{}}
	var raw []byte
	var res *http.Response
	var e error
	if in.HTML != nil {
		raw = []byte(*in.HTML)
		res = &http.Response{Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}, Request: &http.Request{URL: u}}
		report.Status = "imported"
		report.Source.Status = "imported"
		report.Source.Detail = "Supplied HTML. No network request was made."
		report.Browser.Status = "skipped"
		report.Mobile.Status = "skipped"
	} else {
		res, raw, e = capture.Fetch(ctx, u)
		if res != nil {
			report.Source.HTTPStatus = res.StatusCode
		}
		if e != nil {
			if res == nil {
				return report, nil, e
			}
			report.Source.Status = "unavailable"
			report.Source.Detail = e.Error()
			report.Browser.Status = "skipped"
			report.Mobile.Status = "skipped"
			report.Check("source", "Public page", "fail", e.Error())
			return report, nil, nil
		}
		report.Source.Status = "ok"
		report.Source.Detail = "HTTP 200 HTML response."
	}
	report.Source.ObservedAt = time.Now().UTC().Format(time.RFC3339Nano)
	report.Source.SHA256 = capture.Digest(raw)
	doc, e := readAuditDocument(res, raw)
	if e != nil || !doc.html {
		return report, nil, errors.New("Could not read this HTML document.")
	}
	report.Title = doc.meta.Title
	report.Description = doc.meta.Description
	report.H1 = doc.h1
	report.OGImage = doc.ogImage
	if len(doc.canonicals) > 0 {
		report.Canonical = doc.canonicals[0]
	}
	var desktop, mobile capture.BrowserView
	if in.HTML == nil {
		client := browsercapture.Owner(42 * time.Second)
		var wg sync.WaitGroup
		if report.OGImage != "" {
			wg.Go(func() {
				if in.retain != nil {
					report.Image, in.retain.image = capture.InspectImageWithBytes(ctx, report.OGImage)
				} else {
					report.Image = capture.InspectImage(ctx, report.OGImage)
				}
			})
		}
		wg.Go(func() { desktop = capture.Browser(ctx, client, u, in.Marker, 1440, 900) })
		wg.Go(func() { mobile = capture.Browser(ctx, client, u, in.Marker, 390, 844) })
		wg.Wait()
		if in.retain != nil {
			in.retain.desktop = desktop
			in.retain.mobile = mobile
		}
		report.Browser = desktop.Evidence
		report.Mobile = mobile.Evidence
		if report.H1 == "" {
			report.H1 = desktop.H1
		}
		if desktop.Status == "ok" && mobile.Status == "ok" {
			report.Status = "verified"
		}
	}
	evaluateCapture(&report, doc, res.Header.Values("X-Robots-Tag"), desktop, mobile)
	return report, raw, nil
}

func evaluateCapture(r *capture.Report, doc auditDocument, headers []string, desktop, mobile capture.BrowserView) {
	test := func(id, label string, ok bool, yes, no string) {
		if ok {
			r.Check(id, label, "pass", yes)
		} else {
			r.Check(id, label, "fail", no)
		}
	}
	if r.Status == "imported" {
		r.Check("source", "Public page", "unknown", r.Source.Detail)
	} else {
		r.Check("source", "Public page", "pass", r.Source.Detail)
	}
	if r.Status == "verified" {
		r.Check("browser", "Desktop and phone", "pass", "Both views settled at the requested address.")
	} else {
		detail := "Import only. Capture the public page to verify browser behavior."
		if r.Status != "imported" {
			detail = "Desktop: " + r.Browser.Detail + " Phone: " + r.Mobile.Detail
		}
		r.Check("browser", "Desktop and phone", "unknown", detail)
	}
	test("title", "Page title", r.Title != "", r.Title, "Add a descriptive title.")
	test("description", "Search description", r.Description != "", r.Description, "Add a summary of what visitors can do here.")
	if r.H1 == "" && r.Status != "verified" {
		r.Check("h1", "Main heading", "unknown", "The response has no heading. Check the rendered page.")
	} else {
		test("h1", "Main heading", r.H1 != "", r.H1, "No main heading was found.")
	}
	test("canonical", "Preferred address", len(doc.canonicals) == 1 && r.Canonical != "", r.Canonical, "Declare one valid canonical address.")
	test("viewport", "Mobile layout declaration", doc.viewport, "Viewport declared.", "Add viewport metadata for mobile browsers.")
	test("ogImage", "Sharing image address", r.OGImage != "", r.OGImage, "Provide an Open Graph image address.")
	if r.Image != nil {
		r.Check("imageBytes", "Sharing image", r.Image.Status, r.Image.Detail)
	}
	if hasNoIndex(append(doc.robotsMeta, headers...)) {
		r.Check("indexable", "Indexing directives", "fail", "A robots directive asks crawlers to exclude this page.")
	} else if r.Status == "imported" {
		r.Check("indexable", "Indexing directives", "unknown", "HTTP headers are unavailable for imports.")
	} else {
		r.Check("indexable", "Indexing directives", "pass", "No exclusion found in HTML or response headers. Search indexing remains unverified.")
	}
	passed, failed, pending := 0, 0, 0
	ordinals := map[string]int{}
	for _, link := range doc.links {
		if strings.HasPrefix(link.Href, "#") && len(link.Href) > 1 {
			reference := link.Href
			if n := ordinals[reference]; n > 0 {
				reference = fmt.Sprintf("%s\n%d", reference, n)
			}
			ordinals[link.Href]++
			key := capture.Digest([]byte(reference))
			a, b := desktop.Actions[key], mobile.Actions[key]
			switch {
			case link.Status == "fail":
				failed++
			case a == "fail" || b == "fail":
				link.Status = "fail"
				link.Detail = "The section could not be reached with keyboard or touch."
				failed++
			case a == "pass" && b == "pass":
				link.Status = "pass"
				link.Detail = "Keyboard and touch reached the expected address and visible section."
				passed++
			default:
				pending++
			}
		}
		r.Links = append(r.Links, link)
	}
	state := "unknown"
	detail := fmt.Sprintf("%d reached, %d broken, %d awaiting a browser check.", passed, failed, pending)
	if failed > 0 {
		state = "fail"
	} else if passed > 0 && pending == 0 {
		state = "pass"
	} else if pending == 0 {
		detail = "No section controls in the captured source. Verify the main customer action separately."
	}
	r.Check("navigation", "Section links", state, detail)
}
