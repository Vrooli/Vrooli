package release

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"

	"seo-optimizer-api/internal/capture"
)

func TestInventoryAndJourneyBinding(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	put := func(raw []byte) string {
		t.Helper()
		hash := capture.Digest(raw)
		if err := root.WriteFile(hash, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return hash
	}
	encode := func(v any) string {
		t.Helper()
		raw, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return put(raw)
	}
	now := time.Now().UTC()
	hash := capture.Digest([]byte("observed HTML"))
	evidence := capture.Evidence{ObservedAt: now.Format(time.RFC3339Nano), HTTPStatus: 200, SHA256: hash, Status: "ok"}
	const page = "https://example.org/books"
	link := capture.Link{Resolved: page + "#catalog", Href: "#catalog", Status: "pass"}
	report := capture.Report{URL: page, Source: evidence, Browser: evidence, Mobile: evidence, Links: []capture.Link{link}, Image: &capture.SharingImage{Evidence: capture.Evidence{SHA256: hash, Status: "pass"}}}
	inv := Inventory{Scenario: "bookshop", Release: "r1", Exposure: "public", Routes: []DeployedRoute{{page, hash}}}
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 10, 10)), nil); err != nil {
		t.Fatal(err)
	}
	pic := put(photo.Bytes())
	nav := []byte(`{"schema":"visitor-navigation.v1","status":200,"matches":true,"settled":true,"actions":[{"sha256":"` + capture.Digest([]byte("#catalog")) + `","status":"pass","reason":"visible-target"}]}`)
	artifacts := map[string]string{}
	for _, mode := range []string{"keyboard", "touch"} {
		artifacts[mode+".jpeg"] = pic
		artifacts[mode+".navigation"] = encode(BindJourney("r1", mode, report, pic, nav))
	}
	obs := Observation{Page: report, ImageHash: hash, Artifacts: artifacts, Action: link.Resolved}
	receipt := Receipt{Scenario: inv.Scenario, Release: "r1", Exposure: "public", ObservedAt: now, InventoryHash: encode(inv), Routes: []Observation{obs}}
	check := func(want string) {
		t.Helper()
		result := Result{State: "pass"}
		result.checkInventory(receipt, root)
		if result.State != want {
			t.Fatal(result, want)
		}
	}
	check("pass")
	receipt.Release = "stale"
	check("unknown")
	receipt.Release = "r1"
	receipt.Routes[0].Page.Source.SHA256 = strings.Repeat("a", 64)
	check("unknown")
	receipt.Routes[0] = obs
	receipt.Routes[0].Action = page + "#wrong"
	check("unknown")
	receipt.Routes[0] = obs
	receipt.Routes[0].Page.Links = []capture.Link{link, link}
	check("unknown")
	receipt.Routes[0] = obs
	inv.Routes = append(inv.Routes, DeployedRoute{page + "/missing", hash})
	receipt.InventoryHash = encode(inv)
	check("fail")
	inv.Routes = inv.Routes[:1]
	receipt.InventoryHash = encode(inv)
	artifacts["touch.navigation"] = artifacts["keyboard.navigation"]
	check("unknown")
	if err := root.Remove(pic); err != nil {
		t.Fatal(err)
	}
	check("unknown")
}
func TestRejectUntrustedInventory(t *testing.T) {
	for _, u := range []string{"https://127.0.0.1/", "http://example.org/", "https://example.org/?key=hidden", "https://x:y@example.org/"} {
		inv := Inventory{Scenario: "shop", Release: "v1", Exposure: "public", Routes: []DeployedRoute{{u, capture.Digest(nil)}}}
		raw, _ := json.Marshal(inv)
		if _, err := DecodeInventory(raw); err == nil {
			t.Fatal("accepted invalid address", u)
		}
	}
}
