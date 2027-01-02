package library

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestBackgroundDateHonorsOriginalFolderPolicy(t *testing.T) {
	f := newGalleryFixture(t)
	if _, err := f.repo.UpdateSourceFolder(f.ctx, f.owner, f.library, f.folder, "Camera", FolderSettings{MetadataPolicy: "none"}); err != nil {
		t.Fatal(err)
	}
	a := f.upload("sample.png", solid(t, 1), 201, nil)
	if _, err := f.repo.UpdateLibrary(f.ctx, f.owner, f.library, "Photos", "UTC", "descriptive"); err != nil {
		t.Fatal(err)
	}
	reads := 0
	f.h.blobs.BeforeRead = func(context.Context, string) error { reads++; return nil }
	if err := f.h.readDate(f.ctx, f.owner, a); err != nil {
		t.Fatal(err)
	}
	loaded, err := f.repo.GetAsset(f.ctx, f.owner, f.library, a.ID)
	if err != nil || reads != 0 || loaded.MetadataJSON != a.MetadataJSON {
		t.Fatalf("opting out still led to %d reads or expanded metadata %s: %v", reads, loaded.MetadataJSON, err)
	}
}

func TestDescriptiveMetadataRespectsNamespacesLanguagesAndMergeLimits(t *testing.T) {
	var result descriptivePhotoMetadata
	result.Fields = map[string][]descriptivePhotoMetadataValue{}
	packet := `<rdf:RDF xmlns:rdf="` + rdfNamespace + `" xmlns:dc="` + dcNamespace + `" xmlns:x="urn:private" xmlns:p="` + photoshopNS + `">
<rdf:Description dc:title="Lake" x:title="hidden" x:GPS="hidden">
<dc:description><rdf:Alt><rdf:li xml:lang="fr">Lac</rdf:li></rdf:Alt></dc:description>
<dc:subject><rdf:Bag><rdf:li>sky</rdf:li><rdf:li>sky</rdf:li></rdf:Bag></dc:subject>
<p:Headline rdf:resource="Blue"/><x:Description>hidden</x:Description>
</rdf:Description></rdf:RDF>`
	if err := decodeAllowlistedXMP(&result, strings.NewReader(packet)); err != nil {
		t.Fatal(err)
	}
	if len(result.Fields) != 4 || len(result.Fields["keywords"]) != 1 || result.Fields["description"][0].Language != "fr" || result.Fields["headline"][0].Value != "Blue" {
		t.Fatalf("unexpected fields %+v", result)
	}
	if err := decodeAllowlistedXMP(&result, strings.NewReader(strings.Repeat(" ", maxXMPPacketBytes+1))); err == nil {
		t.Fatal("unbounded packet")
	}
	for i := 1; i < 32; i++ {
		appendDescriptiveMetadataValue(&result, "keywords", descriptivePhotoMetadataValue{Value: fmt.Sprint(i), Source: "xmp"})
	}
	current, _ := json.Marshal(map[string]any{"descriptive_metadata": result})
	incoming := `{"descriptive_metadata":{"fields":{"keywords":[{"value":"new","source":"xmp"}]}}}`
	if _, changed := mergeBasicPhotoMetadata(string(current), incoming); changed {
		t.Error("duplicate import exceeded 32 keywords")
	}
}

func TestPhotoMetadataMergePreservesEvidenceAndDoesNotRelabelDates(t *testing.T) {
	a := `{"capture_time_utc":"first","metadata_policy":"basic","metadata_provenance":{"schema_version":1,"policy":"basic","extractor":"first","fields":{"capture_time_utc":["exif"]}}}`
	b := `{"capture_time_utc":"second","date_source":"modified","metadata_policy":"descriptive","metadata_provenance":{"schema_version":1,"policy":"descriptive","parser":"foo","fields":{"title":["xmp"]}}}`
	merged, changed := mergeBasicPhotoMetadata(a, b)
	if !changed || strings.Contains(merged, "modified") || strings.Contains(merged, "second") || !strings.Contains(merged, "descriptive") || !strings.Contains(merged, "xmp") || !strings.Contains(merged, "exif") {
		t.Fatal(merged)
	}
	if _, changed = mergeBasicPhotoMetadata(merged, b); changed {
		t.Error("unstable merge")
	}
}
