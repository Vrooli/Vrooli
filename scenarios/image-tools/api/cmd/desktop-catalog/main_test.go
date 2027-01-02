package main

import (
	"bytes"
	"encoding/json"
	"testing"

	"image-tools/internal/capability"
	"image-tools/internal/models"
	"image-tools/internal/opid"
)

func TestSaleCatalog(t *testing.T) {
	full, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	seed, _, tools, err := project(full)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := models.Parse(seed)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"hyperswap-1a-256", "codeformer", "ltx23-distilled-22b-q4", "juggernaut-xl-v9"} {
		if _, ok := catalog.ByID(id); ok {
			t.Errorf("shipped model without rights for this use: %s", id)
		}
	}
	if _, ok := catalog.ByID("nafnet"); !ok || !tools.Has("crop") {
		t.Fatal("lost eligible model or local tool")
	}
	techniques, err := tools.RenderTechniques()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{opid.FaceSwap, opid.VideoFaceSwap, opid.PoseGenerate} {
		if !capability.Has(id) || tools.Has(id) || bytes.Contains([]byte(tools.RenderTS()), []byte(id)) || len(catalog.ForOperation(id)) > 0 {
			t.Errorf("incorrect desktop projection for %s", id)
		}
	}
	if bytes.Contains([]byte(techniques), []byte("opid.FaceSwap")) {
		t.Fatal("packaged a swap runner")
	}
	// Neither a legacy badge nor malformed facts may grant a right.
	m, _ := full.ByID("nafnet")
	m.CapabilityLabels.CommercialUse = models.CommercialUseYes
	for _, bad := range []string{"", "{}", "null", "malformed"} {
		m.Rights = json.RawMessage(bad)
		if saleAllowed(m) {
			t.Fatalf("accepted invalid rights %q", bad)
		}
	}
}
