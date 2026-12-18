package presentationpackage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestAddBlobBindsBytesAndReadRejectsTampering(t *testing.T) {
	data := []byte("\x89PNG\r\n\x1a\nfixture")
	doc := &shared.ProductPresentationDocument{SchemaVersion: 1, Assets: []*shared.PresentationAsset{{Id: "hero", PublicUrl: "/api/v1/presentation-assets/" + Digest(data) + ".png", ContentHash: Digest(data), Mime: "image/png"}}}
	p, err := Build("control", "rev", 3, doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := AddBlob(&p, 0, "image/png", data); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "pkg")
	if err := Write(dir, &p); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Manifest.Portability != "complete" || len(got.Blobs) != 1 {
		t.Fatalf("expected bundled portable bytes: %+v", got.Manifest)
	}
	asset := got.Manifest.Assets[0]
	if err := os.WriteFile(filepath.Join(dir, asset.BytesFile), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("expected bundled byte tamper detection")
	}
}

func TestBuildWriteReadKeepsNativeDocumentAndReferenceDisposition(t *testing.T) {
	doc := &shared.ProductPresentationDocument{SchemaVersion: 1, Assets: []*shared.PresentationAsset{{Id: "hero", PublicUrl: "/api/v1/presentation-assets/abc.png"}}}
	p, err := Build("control", "rev-7", 9, doc)
	if err != nil {
		t.Fatal(err)
	}
	if p.Manifest.Portability != "references-only" || p.Manifest.PublicationEligible || len(p.Manifest.Assets) != 1 || p.Manifest.Assets[0].Disposition != "preserved-reference" {
		t.Fatalf("manifest overstates portability: %+v", p.Manifest)
	}
	dir := filepath.Join(t.TempDir(), "export")
	if err := Write(dir, &p); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeDocument(got)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.GetAssets()[0].GetId() != "hero" || got.Manifest.SourceRevision != "rev-7" {
		t.Fatalf("round trip mismatch: %+v", got.Manifest)
	}
	if err := Write(dir, &p); err == nil {
		t.Fatal("expected existing destination refusal")
	}
}

func TestReadRejectsTamperedDocumentAndUnsafeManifest(t *testing.T) {
	doc := &shared.ProductPresentationDocument{SchemaVersion: 1}
	p, err := Build("control", "rev-2", 2, doc)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "pkg")
	if err := Write(dir, &p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, DocumentFile), []byte(`{"schema_version":99}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("expected hash mismatch")
	}
	p.Manifest.DocumentFile = "../outside"
	if err := validate(p.Manifest, p.Document, p.Blobs, p.Interchange, p.InterchangeJSON); err == nil {
		t.Fatal("expected unsafe document path rejection")
	}
}

func TestReadRejectsManifestTampering(t *testing.T) {
	p, err := Build("control", "rev-1", 1, &shared.ProductPresentationDocument{SchemaVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "pkg")
	if err := Write(dir, &p); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "package.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["source_variant"] = "changed"
	data, err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("expected manifest hash mismatch")
	}
}

func TestReadAcceptsLegacyV1WithoutInterchangeSidecar(t *testing.T) {
	doc := &shared.ProductPresentationDocument{SchemaVersion: 1}
	body, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Format: Format, Owner: "landing-page-business-suite", SourceVariant: "control", SourceRevision: "legacy-rev", DocumentFile: DocumentFile, DocumentSHA256: Digest(body), DocumentSchemaVersion: 1, Assets: []AssetReference{}, Portability: "complete"}
	// Earliest LPBS v1 packages predate both the shared sidecar and a
	// canonical manifest hash; the native document digest remains required.
	dir := filepath.Join(t.TempDir(), "legacy")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), manifestJSON, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, DocumentFile), body, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Interchange != nil || got.Manifest.SourceRevision != "legacy-rev" {
		t.Fatalf("legacy package changed: %+v", got.Manifest)
	}
}

func TestReadRejectsUnlistedFilesSymlinkedParentsAndChangedSidecarBytes(t *testing.T) {
	p, err := Build("control", "rev", 1, &shared.ProductPresentationDocument{SchemaVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	dir := filepath.Join(base, "pkg")
	if err := Write(dir, &p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte("unlisted"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("expected unlisted member refusal")
	}
	if err := os.Remove(filepath.Join(dir, "extra.txt")); err != nil {
		t.Fatal(err)
	}
	packetPath := filepath.Join(dir, InterchangeFile)
	packetBytes, err := os.ReadFile(packetPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packetPath, append(packetBytes, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Fatal("expected exact sidecar byte hash refusal")
	}
	if err := os.WriteFile(packetPath, packetBytes, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(base, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := Read(filepath.Join(link, "pkg")); err == nil {
		t.Fatal("expected symlinked parent refusal")
	}
}

func TestReadInterchangePacketRejectsSymlinkedParentsAndUnlistedMembers(t *testing.T) {
	p, err := Build("control", "rev", 1, &shared.ProductPresentationDocument{SchemaVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "pkg")
	if err := Write(dir, &p); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadInterchangePacket(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.bin"), []byte("unlisted"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadInterchangePacket(dir); err == nil {
		t.Fatal("expected generic packet unlisted-file refusal")
	}
	if err := os.Remove(filepath.Join(dir, "extra.bin")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "packet-link")
	if err := os.Symlink(filepath.Dir(dir), link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := ReadInterchangePacket(filepath.Join(link, filepath.Base(dir))); err == nil {
		t.Fatal("expected generic verifier symlinked parent refusal")
	}
}

func TestValidateRejectsPublicationClaim(t *testing.T) {
	p, err := Build("control", "rev-1", 1, &shared.ProductPresentationDocument{SchemaVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	p.Manifest.PublicationEligible = true
	if err := validate(p.Manifest, p.Document, p.Blobs, p.Interchange, p.InterchangeJSON); err == nil {
		t.Fatal("expected publication assertion rejection")
	}
}
