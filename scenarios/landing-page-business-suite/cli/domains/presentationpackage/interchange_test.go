package presentationpackage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestLPBSInterchangeProjectsPageLocaleAssetsAndLossHonestly(t *testing.T) {
	data := []byte("\x89PNG\r\n\x1a\nasset")
	doc := &shared.ProductPresentationDocument{
		SchemaVersion: 1,
		Bundle:        &shared.PresentationBundle{Locales: []string{"en", "fr"}},
		Pages: []*shared.PresentationPage{
			{Id: "home", Locale: "en", Title: "Welcome", Description: "Landing page", Theme: &shared.PresentationTheme{Variant: "ocean", Primary: "#123456"}, Blocks: []*shared.PresentationBlock{{Id: "hero", Kind: "product-hero", Version: 1}}},
			{Id: "home", Locale: "fr", Title: "Bienvenue", Description: "Page d'accueil", Theme: &shared.PresentationTheme{Variant: "forest", Primary: "#654321"}},
		},
		Assets: []*shared.PresentationAsset{{Id: "hero-image", PublicUrl: "/api/v1/presentation-assets/" + Digest(data) + ".png", ContentHash: Digest(data), Mime: "image/png"}},
	}
	p, err := Build("control", "rev-4", 7, doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := AddBlob(&p, 0, "image/png", data); err != nil {
		t.Fatal(err)
	}
	packet := p.Interchange
	if packet.GetSchema() != InterchangeSchema || packet.GetSource().GetOwner() != "landing-page-business-suite" || packet.GetSource().GetDocumentId() != "presentation/control" || packet.GetSource().GetRevision() != "rev-4" || packet.GetSource().GetContentSha256() != p.Manifest.DocumentSHA256 {
		t.Fatalf("source identity mismatch: %+v", packet.GetSource())
	}
	if packet.GetNativePayload().GetContentSha256() != Digest(p.Document) || packet.GetNativePayload().GetSizeBytes() != int64(len(p.Document)) {
		t.Fatal("native payload hash or size mismatch")
	}
	locales, pages := map[string]bool{}, map[string]bool{}
	for _, v := range packet.GetVariants() {
		if v.GetKind() == "locale" {
			locales[v.GetId()] = true
		}
		if v.GetKind() == "page" {
			pages[v.GetId()] = true
		}
	}
	if !locales["en"] || !locales["fr"] || !pages[lpbsPageKey(doc.Pages[0])] || !pages[lpbsPageKey(doc.Pages[1])] || lpbsPageKey(doc.Pages[0]) == lpbsPageKey(doc.Pages[1]) {
		t.Fatalf("locale/page variants missing: %+v", packet.GetVariants())
	}
	if len(packet.GetRegions()) != 2 || len(packet.GetRegions()[0].GetNodes()) != 2 || packet.GetRegions()[0].GetId() == packet.GetRegions()[1].GetId() {
		t.Fatalf("supported title/description projection missing: %+v", packet.GetRegions())
	}
	if packet.GetRegions()[0].GetSelector() == packet.GetRegions()[1].GetSelector() {
		t.Fatal("locale-qualified page selectors collided")
	}
	if packet.GetTokenSet() == nil || len(packet.GetTokenSet().GetTokens()) != 2 || packet.GetTokenSet().GetTokens()[0].GetName() == packet.GetTokenSet().GetTokens()[1].GetName() {
		t.Fatalf("locale-specific theme tokens were lost: %+v", packet.GetTokenSet())
	}
	if len(packet.GetMaterials()) != 1 || packet.GetMaterials()[0].GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN || packet.GetMaterials()[0].GetPath() != p.Manifest.Assets[0].BytesFile {
		t.Fatalf("asset material/rights status mismatch: %+v", packet.GetMaterials())
	}
	statuses := map[commonv1.DesignDispositionStatus]bool{}
	for _, d := range packet.GetReceipt().GetDispositions() {
		statuses[d.GetStatus()] = true
	}
	if !statuses[commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED] || !statuses[commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED] || !statuses[commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED] {
		t.Fatalf("loss dispositions incomplete: %+v", packet.GetReceipt().GetDispositions())
	}
	if packet.GetReceipt().GetResult() != commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED {
		t.Fatal("packet must not imply cross-owner apply")
	}
}

func TestSharedPacketVerifierIsOwnerAgnosticAndKeepsRightsLineageAndTokens(t *testing.T) {
	native := []byte(`{"owner_native":"device-studio"}`)
	tokenSet := &commonv1.DesignTokenSet{Owner: "device-studio", Id: "scene-palette", Revision: "rev-1", Tokens: []*commonv1.DesignToken{{Name: "surface", Value: "dark", ValueKind: "semantic"}}}
	tokenHash, err := contracts.DesignTokenSetContentSHA256(tokenSet)
	if err != nil {
		t.Fatal(err)
	}
	tokenSet.ContentSha256 = tokenHash
	packet := &commonv1.DesignInterchangePacket{
		Schema: InterchangeSchema, PacketId: "foreign:shot:rev:1",
		Source:        &commonv1.DesignOwnerIdentity{Owner: "device-studio", DocumentId: "shot/one", Revision: "rev-1", ContentSha256: Digest(native)},
		NativePayload: &commonv1.DesignPayloadRef{Path: "shot.json", MediaType: "application/json", Format: "device-studio.shot-package/v1", Schema: "ShotSnapshot/v1", ContentSha256: Digest(native), SizeBytes: int64(len(native))},
		Lineage:       &commonv1.DesignLineage{SourceBaseSha256: Digest(native)},
		TokenSet:      tokenSet,
		Materials:     []*commonv1.DesignMaterial{{Ref: "plate", ContentSha256: Digest(native), UseStatus: commonv1.DesignUseStatus_DESIGN_USE_STATUS_REFERENCE_ONLY}},
	}
	encoded, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	got, err := VerifyInterchangePacket(encoded, native)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetSource().GetOwner() != "device-studio" || got.GetTokenSet().GetId() != "scene-palette" || got.GetLineage().GetSourceBaseSha256() != Digest(native) || got.GetMaterials()[0].GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_REFERENCE_ONLY {
		t.Fatalf("foreign packet changed during verification: %+v", got)
	}
}

func TestReadSharedPacketVerifiesForeignNativeBytesWithoutLPBSParsing(t *testing.T) {
	native := []byte{0x00, 0xff, 0x31, 0x00}
	packet := &commonv1.DesignInterchangePacket{Schema: InterchangeSchema, PacketId: "rcl:workspace:revision", Source: &commonv1.DesignOwnerIdentity{Owner: "react-component-library", DocumentId: "workspace/one", Revision: "r8", ContentSha256: Digest(native)}, NativePayload: &commonv1.DesignPayloadRef{Path: "workspace.bin", MediaType: "application/octet-stream", Format: "rcl.workspace-package/v1", Schema: "Workspace/v1", ContentSha256: Digest(native), SizeBytes: int64(len(native))}, Materials: []*commonv1.DesignMaterial{{Ref: "background", UseStatus: commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN}}}
	encoded, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, InterchangeFile), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workspace.bin"), native, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadInterchangePacket(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetSource().GetOwner() != "react-component-library" || got.GetNativePayload().GetContentSha256() != Digest(native) {
		t.Fatalf("foreign packet not preserved: %+v", got)
	}
}

func TestSharedPacketVerifierRejectsMalformedIdentityHashAndPath(t *testing.T) {
	native := []byte("native")
	packet := &commonv1.DesignInterchangePacket{Schema: InterchangeSchema, PacketId: "x", Source: &commonv1.DesignOwnerIdentity{Owner: "rcl", DocumentId: "workspace/x", Revision: "r1", ContentSha256: Digest(native)}, NativePayload: &commonv1.DesignPayloadRef{Path: "../outside", ContentSha256: Digest(native), SizeBytes: int64(len(native))}}
	encoded, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyInterchangePacket(encoded, native); err == nil {
		t.Fatal("expected traversal path rejection")
	}
	packet.NativePayload.Path = "workspace.json"
	packet.Source.ContentSha256 = Digest([]byte("other"))
	encoded, _ = (protojson.MarshalOptions{UseProtoNames: true}).Marshal(packet)
	if _, err := VerifyInterchangePacket(encoded, native); err == nil {
		t.Fatal("expected source hash mismatch")
	}
	if _, err := VerifyInterchangePacket([]byte(`{"schema":"wrong"}`), native); err == nil {
		t.Fatal("expected malformed/incomplete packet rejection")
	}
}
