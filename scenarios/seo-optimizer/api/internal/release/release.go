// Package release checks deployment evidence without opening the website,
// dispatching agents, or treating an editable project record as a receipt.
package release

import (
	"bytes"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"seo-optimizer-api/internal/capture"
)

type Manifest struct {
	Release  string  `json:"release"`
	Exposure string  `json:"exposure"`
	Routes   []Route `json:"routes"`
}
type Route struct {
	URL     string `json:"url"`
	Heading string `json:"heading"`
	Action  string `json:"action"`
	Offer   string `json:"offer"`
}
type Receipt struct {
	InventoryHash string        `json:"inventoryHash,omitempty"`
	Scenario      string        `json:"scenario"`
	Release       string        `json:"release"`
	Exposure      string        `json:"exposure"`
	ObservedAt    time.Time     `json:"observedAt"`
	Routes        []Observation `json:"routes"`
}
type Observation struct {
	Artifacts  map[string]string `json:"artifacts,omitempty"`
	Page       capture.Report    `json:"page"`
	Action     string            `json:"action"`
	Offer      string            `json:"offer"`
	ImageHash  string            `json:"imageHash"`
	Assertions map[string]string `json:"assertions"`
}
type Finding struct {
	Route   string `json:"route"`
	State   string `json:"state"`
	Message string `json:"message"`
}
type Result struct {
	State    string    `json:"state"`
	Findings []Finding `json:"findings"`
	Checked  []string  `json:"checked"`
}

func (r *Result) add(route, state, msg string) {
	if r.State != "fail" {
		r.State = state
	}
	r.Findings = append(r.Findings, Finding{route, state, msg})
}
func unresolved(msg string) Result {
	var r Result
	r.add("", "unknown", msg)
	return r
}

func read(root *os.Root, name string, v any) bool {
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 16<<20 {
		return false
	}
	dec := json.NewDecoder(io.LimitReader(f, 16<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil && dec.Decode(new(any)) == io.EOF
}
func Check(scenario, dir, evidence string, now time.Time) Result {
	target, err := os.OpenRoot(dir)
	if err != nil {
		return unresolved("The scenario directory is unavailable.")
	}
	defer target.Close()
	var manifest Manifest
	if !read(target, ".vrooli/seo.json", &manifest) || manifest.Release == "" || len(manifest.Routes) > 100 {
		return unresolved("Declare a release and its route exposure in .vrooli/seo.json.")
	}
	if evidence == "" {
		return unresolved("Configure the deployment evidence directory.")
	}
	root, err := os.OpenRoot(evidence)
	if err != nil {
		return unresolved("Deployment evidence is unavailable.")
	}
	defer root.Close()
	var proof Receipt
	if !read(root, scenario+".json", &proof) || proof.Scenario != scenario || proof.Release != manifest.Release || len(proof.Routes) > 100 || !fresh(proof.ObservedAt, now) {
		return unresolved("Collect fresh deployment evidence for this scenario and release.")
	}
	result := evaluate(manifest, proof, root, now)
	if manifest.Exposure == "public" {
		result.checkInventory(proof, root)
	}
	return result
}
func fresh(at, now time.Time) bool { return !at.After(now) && now.Sub(at) < 24*time.Hour }

func evaluate(m Manifest, p Receipt, root *os.Root, now time.Time) Result {
	r := Result{State: "pass"}
	if m.Exposure != "public" && m.Exposure != "private" && m.Exposure != "api-only" || p.Exposure == "" {
		return unresolved("Exposure is unknown. Reconcile the owner and deployed route inventories.")
	}
	if m.Exposure != p.Exposure {
		r.add("", "fail", "The deployed exposure differs from the owner declaration.")
		return r
	}
	if m.Exposure == "api-only" {
		if len(m.Routes)+len(p.Routes) != 0 {
			r.add("", "fail", "An API-only service has a declared or observed HTML route.")
		} else {
			r.add("", "skipped", "Both inventories confirm an API-only service with no HTML routes.")
		}
		return r
	}
	if len(m.Routes) == 0 {
		return unresolved("Declare at least one route for this release.")
	}
	declared := map[string]Route{}
	for _, route := range m.Routes {
		u, e := url.Parse(route.URL)
		if e != nil || u.Hostname() == "" || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || declared[route.URL].URL != "" {
			return unresolved("Use unique HTTPS page addresses without credentials, query or fragment.")
		}
		declared[route.URL] = route
	}
	for _, obs := range p.Routes {
		page := obs.Page
		route, ok := declared[page.URL]
		if !ok {
			r.add("", "fail", "The deployment includes an undeclared or duplicate route.")
			continue
		}
		delete(declared, page.URL)
		r.Checked = append(r.Checked, page.URL)
		if m.Exposure == "private" {
			if page.Source.HTTPStatus == 0 {
				r.add(page.URL, "unknown", "Check preview access without credentials.")
			} else if page.Source.HTTPStatus != 401 && page.Source.HTTPStatus != 403 {
				r.add(page.URL, "fail", "The preview did not refuse anonymous access.")
			}
			continue
		}
		r.public(route, obs, root, now)
	}
	for _, route := range m.Routes {
		if _, missing := declared[route.URL]; missing {
			r.add(route.URL, "unknown", "This route has no deployment receipt.")
		}
	}
	return r
}

var digest = regexp.MustCompile("^[a-f0-9]{64}$")

func (r *Result) public(route Route, obs Observation, root *os.Root, now time.Time) {
	page := obs.Page
	unknown := func(msg string) { r.add(route.URL, "unknown", msg) }
	fail := func(msg string) { r.add(route.URL, "fail", msg) }
	at, err := time.Parse(time.RFC3339Nano, page.ObservedAt)
	if err != nil || !fresh(at, now) || page.Source.Status == "imported" {
		unknown("Capture the current release over HTTP and in both browsers.")
		return
	}
	if page.Source.HTTPStatus != 0 && page.Source.HTTPStatus != 200 {
		fail("Check the HTTP status and redirect destination.")
		return
	}
	for _, e := range []capture.Evidence{page.Source, page.Browser, page.Mobile} {
		if e.Status != "ok" || !digest.MatchString(e.SHA256) {
			unknown("Retain the response and both browser checks.")
			break
		}
	}
	if page.Source.HTTPStatus == 0 {
		unknown("Record the final response status.")
		return
	}
	if page.Canonical != route.URL {
		fail("The preferred address differs from this route.")
	}
	if route.Heading == "" || route.Action == "" || route.Offer == "" {
		unknown("Declare the heading, customer action and approved offer.")
	}
	if page.H1 == "" || obs.Action == "" || obs.Offer == "" {
		unknown("Verify the visible heading, action and approved offer independently.")
	}
	if page.H1 != "" && route.Heading != "" && page.H1 != route.Heading || obs.Action != "" && route.Action != "" && obs.Action != route.Action || obs.Offer != "" && route.Offer != "" && obs.Offer != route.Offer {
		fail("The visible identity, action destination or offer differs from the owner declaration.")
	}
	statuses := map[string]string{}
	for _, c := range page.Checks {
		if _, ok := statuses[c.ID]; ok {
			fail("Duplicate page assertion.")
			return
		}
		statuses[c.ID] = c.Status
	}
	check := func(name, state string) {
		switch state {
		case "pass":
		case "fail":
			fail("Repair the failed check for " + name + ".")
		default:
			unknown("Collect evidence for " + name + ".")
		}
	}
	for _, id := range []string{"source", "browser", "title", "description", "h1", "canonical", "viewport", "ogImage", "indexable"} {
		check(id, statuses[id])
	}
	for _, link := range page.Links {
		if strings.HasPrefix(link.Href, "#") && len(link.Href) > 1 {
			check("section links", link.Status)
			if link.Status == "fail" {
				break
			}
		}
	}
	for _, key := range []string{"discovery", "alternates", "structuredData", "socialClaim", "imageAccessibility", "offer", "keyboard", "touch", "returnControl"} {
		check(key, obs.Assertions[key])
	}
	if !strings.HasPrefix(page.OGImage, "https://") {
		fail("Provide a stable public sharing image.")
	}
	if !digest.MatchString(obs.ImageHash) || root == nil {
		unknown("Retain the sharing image bytes.")
		return
	}
	f, err := root.Open(obs.ImageHash)
	if err != nil {
		unknown("Retain the sharing image bytes.")
		return
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 5<<20+1))
	if err != nil || capture.Digest(b) != obs.ImageHash {
		unknown("The retained image does not match its digest.")
		return
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || len(b) > 5<<20 || cfg.Width < 600 || cfg.Height < 315 || cfg.Width > 4096 || cfg.Height > 4096 {
		fail("Use a JPEG or PNG sharing image between 600×315 and 4096×4096, up to 5 MiB.")
		return
	}
	if _, _, err = image.Decode(bytes.NewReader(b)); err != nil {
		fail("The sharing image is corrupt.")
	}
}
