package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"strings"
	"time"

	"seo-optimizer-api/internal/capture"
)

// Inventory is the deployment owner's independent route export. A declaration
// of desired behavior alone cannot identify the bytes served in production.
type Inventory struct {
	Scenario string          `json:"scenario"`
	Release  string          `json:"release"`
	Exposure string          `json:"exposure"`
	Routes   []DeployedRoute `json:"routes"`
}
type DeployedRoute struct {
	URL        string `json:"url"`
	SourceHash string `json:"sourceHash"`
}

func DecodeInventory(raw []byte) (Inventory, error) {
	var inv Inventory
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > 1<<20 || d.Decode(&inv) != nil || d.Decode(new(any)) != io.EOF || inv.Scenario == "" || strings.TrimSpace(inv.Release) == "" || len(inv.Release) > 256 || inv.Exposure != "public" || len(inv.Routes) < 1 || len(inv.Routes) > 100 {
		return Inventory{}, errors.New("supply a deployment export with scenario, release, public exposure and 1–100 routes")
	}
	seen := map[string]bool{}
	for _, r := range inv.Routes {
		u, e := capture.PublicURL(r.URL)
		if e != nil || u.Scheme != "https" || strings.ContainsAny(r.URL, "?#") || !digest.MatchString(r.SourceHash) || seen[u.String()] {
			return Inventory{}, errors.New("deployment routes must have distinct public HTTPS addresses without query or fragment and lowercase SHA-256 source hashes")
		}
		seen[u.String()] = true
	}
	return inv, nil
}

// Fingerprint the exact occurrence. The same destination can appear behind
// several controls, only some of which respond to keyboard and touch.
func ActionKey(page capture.Report, action string) string {
	if action == "" {
		return ""
	}
	var key string
	counts := map[string]int{}
	for _, link := range page.Links {
		if !strings.HasPrefix(link.Href, "#") || len(link.Href) < 2 {
			continue
		}
		index := counts[link.Href]
		counts[link.Href]++
		if link.Resolved != action {
			continue
		}
		if key != "" {
			return ""
		} // a bare destination is ambiguous
		ref := link.Href
		if index > 0 {
			ref = fmt.Sprintf("%s\n%d", ref, index)
		}
		key = capture.Digest([]byte(ref))
	}
	return key
}

// Journey binds the redacted public observation to one deployment and one
// browser session. Replaying another viewport's successful probe cannot clear it.
type Journey struct {
	Release      string          `json:"release"`
	Mode         string          `json:"mode"`
	URL          string          `json:"url"`
	SourceHash   string          `json:"sourceHash"`
	DocumentHash string          `json:"documentHash"`
	ObservedAt   string          `json:"observedAt"`
	Thumbnail    string          `json:"thumbnail"`
	Navigation   json.RawMessage `json:"navigation"`
}

func BindJourney(release, mode string, page capture.Report, thumbnail string, raw []byte) Journey {
	evidence := page.Browser
	if mode == "touch" {
		evidence = page.Mobile
	}
	return Journey{release, mode, page.URL, page.Source.SHA256, evidence.SHA256, evidence.ObservedAt, thumbnail, raw}
}

func retained(root *os.Root, hash string, limit int64) []byte {
	if root == nil || !digest.MatchString(hash) {
		return nil
	}
	f, e := root.Open(hash)
	if e != nil {
		return nil
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) > limit || capture.Digest(b) != hash {
		return nil
	}
	return b
}

func (r *Result) checkInventory(p Receipt, root *os.Root) {
	inv, e := DecodeInventory(retained(root, p.InventoryHash, 1<<20))
	if e != nil || inv.Release != p.Release || inv.Scenario != p.Scenario || inv.Exposure != p.Exposure {
		r.add("", "unknown", "Retain a matching route inventory from the deployment owner.")
		return
	}
	expected := map[string]string{}
	for _, d := range inv.Routes {
		expected[d.URL] = d.SourceHash
	}
	for _, o := range p.Routes {
		page := o.Page
		want, ok := expected[page.URL]
		if !ok {
			r.add(page.URL, "fail", "The observed address was absent from the deployment export.")
			continue
		}
		delete(expected, page.URL)
		if page.Source.SHA256 != want {
			r.add(page.URL, "unknown", "The observed response cannot be bound to this deployment. Reconcile the release digest.")
			continue
		}
		key := ActionKey(page, o.Action)
		for _, mode := range []string{"keyboard", "touch"} {
			evidence := page.Browser
			if mode == "touch" {
				evidence = page.Mobile
			}
			observed, err := time.Parse(time.RFC3339Nano, evidence.ObservedAt)
			if err != nil || !fresh(observed, p.ObservedAt) || evidence.HTTPStatus != 200 {
				r.add(page.URL, "unknown", "Retain a current browser response for "+mode+".")
			}
			photo := retained(root, o.Artifacts[mode+".jpeg"], 2<<20)
			if _, format, err := image.DecodeConfig(bytes.NewReader(photo)); err != nil || format != "jpeg" {
				r.add(page.URL, "unknown", "Retain the redacted browser thumbnail for "+mode+".")
			}
			var journey Journey
			raw := retained(root, o.Artifacts[mode+".navigation"], 24<<10)
			if json.Unmarshal(raw, &journey) != nil || journey.Mode != mode || journey.URL != page.URL || journey.Release != p.Release || journey.SourceHash != page.Source.SHA256 || journey.DocumentHash != evidence.SHA256 || journey.ObservedAt != evidence.ObservedAt || journey.Thumbnail != o.Artifacts[mode+".jpeg"] {
				r.add(page.URL, "unknown", "The retained journey does not match this release, address or viewport.")
				continue
			}
			if key == "" || capture.ActionStatus(journey.Navigation, key) != "pass" {
				r.add(page.URL, "unknown", "Exercise the exact approved action with "+mode+" and retain its navigation evidence.")
			}
		}
		if page.Image == nil || page.Image.Status != "pass" || page.Image.SHA256 != o.ImageHash {
			r.add(page.URL, "unknown", "Bind the sharing image to the page capture.")
		}
	}
	for url := range expected {
		r.add(url, "fail", "The observation omits a route from the deployed inventory.")
	}
}
