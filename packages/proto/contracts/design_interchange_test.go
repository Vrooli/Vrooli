package contracts

import (
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func interchangeTestPacket(owner, documentID string, rights commonv1.DesignUseStatus) (*commonv1.DesignInterchangePacket, map[string][]byte) {
	payload := []byte(`{"native":"owner document"}`)
	image := []byte("package-owned image")
	payloadSHA := sha256Hex(payload)
	imageSHA := sha256Hex(image)
	region := &commonv1.DesignRegion{Id: "hero", SelectorFormat: "owner-region-v1", Selector: "hero", Nodes: []*commonv1.DesignNode{{Id: "hero-image", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE, AssetRef: "media-1", Attributes: map[string]string{"alt": "Example"}}}}
	region.BaseSha256, _ = DesignRegionContentSHA256(region)
	tokenSet := &commonv1.DesignTokenSet{Owner: owner, Id: "brand-tokens", Revision: "4", Tokens: []*commonv1.DesignToken{{Name: "surface.brand", Value: "#123456", ValueKind: "color"}}}
	tokenSet.ContentSha256, _ = DesignTokenSetContentSHA256(tokenSet)
	packet := &commonv1.DesignInterchangePacket{
		Schema: "experience-design.interchange/v1", PacketId: owner + ":packet-1",
		Source:        &commonv1.DesignOwnerIdentity{Owner: owner, DocumentId: documentID, Revision: "7", ContentSha256: payloadSHA},
		NativePayload: &commonv1.DesignPayloadRef{Path: "native/document.json", MediaType: "application/json", Format: "protojson", Schema: owner + ".NativeDocument/v1", ContentSha256: payloadSHA, SizeBytes: int64(len(payload))},
		Regions:       []*commonv1.DesignRegion{region},
		Materials:     []*commonv1.DesignMaterial{{Ref: "media-1", ContentSha256: imageSHA, Path: "media/" + imageSHA, MediaType: "image/png", LicenseUri: "https://example.invalid/license/asset-1", UseStatus: rights}},
		TokenSet:      tokenSet,
		Lineage:       &commonv1.DesignLineage{ParentPacketId: "packet-previous", SourceBaseSha256: sha256Hex([]byte("source base")), TargetBaseRevision: "3", TargetBaseSha256: sha256Hex([]byte("target base"))},
		Receipt:       &commonv1.DesignAdapterReceipt{Adapter: owner + "-adapter", AdapterVersion: "v1", SourceSha256: payloadSHA, Result: commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED, Dispositions: []*commonv1.DesignDisposition{{SourcePath: "native.unknown", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Kept in native payload"}}},
	}
	return packet, map[string][]byte{"native/document.json": payload, "media/" + imageSHA: image}
}

func TestParseAndVerifyForeignOwnerDesignInterchangePackets(t *testing.T) {
	tests := []struct {
		name     string
		owner    string
		document string
		rights   commonv1.DesignUseStatus
	}{
		{name: "RCL native identity and rights stay carried", owner: "react-component-library", document: "workspace-42", rights: commonv1.DesignUseStatus_DESIGN_USE_STATUS_REFERENCE_ONLY},
		{name: "LPBS native identity and unknown rights stay carried", owner: "landing-page-business-suite", document: "presentation-9", rights: commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packet, files := interchangeTestPacket(tt.owner, tt.document, tt.rights)
			data, err := (protojson.MarshalOptions{}).Marshal(packet)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseAndVerifyDesignInterchangePacket(data, files)
			if err != nil {
				t.Fatal(err)
			}
			if got.GetSource().GetOwner() != tt.owner || got.GetSource().GetDocumentId() != tt.document || got.GetTokenSet().GetOwner() != tt.owner || got.GetLineage().GetTargetBaseRevision() != "3" {
				t.Fatalf("foreign owner packet identity was not retained: %+v", got)
			}
			if got.GetMaterials()[0].GetUseStatus() != tt.rights {
				t.Fatalf("rights status changed: got %s, want %s", got.GetMaterials()[0].GetUseStatus(), tt.rights)
			}
			if got.GetMaterials()[0].GetLicenseUri() != "https://example.invalid/license/asset-1" {
				t.Fatalf("license URI was not preserved: %q", got.GetMaterials()[0].GetLicenseUri())
			}
		})
	}
}

func TestVerifyDesignInterchangePacketRejectsMalformedMetadata(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*commonv1.DesignInterchangePacket)
	}{
		{name: "source native hash mismatch", mutate: func(p *commonv1.DesignInterchangePacket) { p.Source.ContentSha256 = sha256Hex([]byte("different")) }},
		{name: "target base lacks matching hash", mutate: func(p *commonv1.DesignInterchangePacket) {
			p.Target = &commonv1.DesignTargetIdentity{Owner: "receiver", Revision: "2"}
		}},
		{name: "unsafe native path", mutate: func(p *commonv1.DesignInterchangePacket) { p.NativePayload.Path = "../native.json" }},
		{name: "region missing selector format", mutate: func(p *commonv1.DesignInterchangePacket) { p.Regions[0].SelectorFormat = "" }},
		{name: "region missing stable selector", mutate: func(p *commonv1.DesignInterchangePacket) { p.Regions[0].Selector = " " }},
		{name: "unresolved node asset ref", mutate: func(p *commonv1.DesignInterchangePacket) { p.Regions[0].Nodes[0].AssetRef = "missing" }},
		{name: "region changed without base digest update", mutate: func(p *commonv1.DesignInterchangePacket) { p.Regions[0].Nodes[0].Text = "different" }},
		{name: "unspecified rights", mutate: func(p *commonv1.DesignInterchangePacket) {
			p.Materials[0].UseStatus = commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNSPECIFIED
		}},
		{name: "token set owner mismatch", mutate: func(p *commonv1.DesignInterchangePacket) { p.TokenSet.Owner = "other-owner" }},
		{name: "token value changed without content digest", mutate: func(p *commonv1.DesignInterchangePacket) { p.TokenSet.Tokens[0].Value = "#abcdef" }},
		{name: "lineage target hash without revision", mutate: func(p *commonv1.DesignInterchangePacket) { p.Lineage.TargetBaseRevision = "" }},
		{name: "observation fixture without digest", mutate: func(p *commonv1.DesignInterchangePacket) {
			p.Observation = &commonv1.DesignObservation{Id: "success-state", Route: "/plan", StateId: "success", DataRef: "fixture-7"}
		}},
		{name: "observation fixture fields without ref", mutate: func(p *commonv1.DesignInterchangePacket) {
			p.Observation = &commonv1.DesignObservation{Id: "success-state", DataSha256: sha256Hex([]byte("fixture"))}
		}},
		{name: "receipt source digest mismatch", mutate: func(p *commonv1.DesignInterchangePacket) { p.Receipt.SourceSha256 = sha256Hex([]byte("other source")) }},
		{name: "applied receipt lacks target identity", mutate: func(p *commonv1.DesignInterchangePacket) {
			p.Receipt.Result = commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_APPLIED
		}},
		{name: "receipt target digest malformed", mutate: func(p *commonv1.DesignInterchangePacket) { p.Receipt.TargetSha256 = "abc" }},
		{name: "mapped disposition missing target", mutate: func(p *commonv1.DesignInterchangePacket) {
			p.Receipt.Dispositions[0].Status = commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packet, files := interchangeTestPacket("react-component-library", "workspace-42", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
			tt.mutate(packet)
			if err := VerifyDesignInterchangePacket(packet, files); err == nil {
				t.Fatal("malformed packet unexpectedly verified")
			}
		})
	}
}

func TestParseAndVerifyDesignInterchangeRejectsTamperedAndUnlistedBytes(t *testing.T) {
	packet, files := interchangeTestPacket("landing-page-business-suite", "presentation-9", commonv1.DesignUseStatus_DESIGN_USE_STATUS_LOCAL_RENDER)
	data, err := (protojson.MarshalOptions{}).Marshal(packet)
	if err != nil {
		t.Fatal(err)
	}
	files["media/other"] = []byte("unlisted")
	if _, err := ParseAndVerifyDesignInterchangePacket(data, files); err == nil {
		t.Fatal("unlisted package file unexpectedly verified")
	}
	delete(files, "media/other")
	files[packet.GetMaterials()[0].GetPath()] = []byte("tampered")
	if _, err := ParseAndVerifyDesignInterchangePacket(data, files); err == nil {
		t.Fatal("tampered material unexpectedly verified")
	}
}

func TestVerifyDesignInterchangeAllowsContentAddressedMaterialDeduplication(t *testing.T) {
	packet, files := interchangeTestPacket("device-studio", "shot-1", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	shared := packet.GetMaterials()[0]
	packet.Materials = append(packet.Materials, &commonv1.DesignMaterial{
		Ref: "same-bytes-different-owner-media-id", ContentSha256: shared.GetContentSha256(),
		Path: shared.GetPath(), MediaType: shared.GetMediaType(), UseStatus: commonv1.DesignUseStatus_DESIGN_USE_STATUS_REFERENCE_ONLY,
	})
	if err := VerifyDesignInterchangePacket(packet, files); err != nil {
		t.Fatalf("deduplicated content-addressed material bytes rejected: %v", err)
	}
	if packet.GetMaterials()[0].GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN || packet.GetMaterials()[1].GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_REFERENCE_ONLY {
		t.Fatal("deduplicated material validation changed one of the independent rights statuses")
	}
}

func TestVerifyDesignInterchangeRejectsConflictingMaterialMediaTypes(t *testing.T) {
	packet, files := interchangeTestPacket("device-studio", "shot-1", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	shared := packet.GetMaterials()[0]
	packet.Materials = append(packet.Materials, &commonv1.DesignMaterial{
		Ref: "same-bytes-conflicting-media-type", ContentSha256: shared.GetContentSha256(),
		Path: shared.GetPath(), MediaType: "application/octet-stream", UseStatus: commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN,
	})
	if err := VerifyDesignInterchangePacket(packet, files); err == nil {
		t.Fatal("same package bytes with conflicting material media types unexpectedly verified")
	}
}

func TestVerifyDesignInterchangeRejectsArtifactPathCollisions(t *testing.T) {
	tests := []struct {
		name string
		path string
		data []byte
	}{
		{name: "native payload", path: "native/document.json", data: []byte(`{"native":"owner document"}`)},
		{name: "material", path: "media/" + sha256Hex([]byte("package-owned image")), data: []byte("package-owned image")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packet, files := interchangeTestPacket("device-studio", "shot-1", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
			packet.Artifacts = append(packet.Artifacts, &commonv1.DesignArtifact{
				Path: tt.path, MediaType: "application/octet-stream", SizeBytes: int64(len(tt.data)),
				ContentSha256: sha256Hex(tt.data), Role: "collision", Fidelity: commonv1.DesignFidelity_DESIGN_FIDELITY_RENDERED,
			})
			files[tt.path] = tt.data
			if err := VerifyDesignInterchangePacket(packet, files); err == nil {
				t.Fatal("artifact path collision unexpectedly verified")
			}
		})
	}
}

func TestVerifyDesignInterchangeBindsObservationFixtureAndArtifactIdentity(t *testing.T) {
	fixture := []byte(`{"route":"/plan","state":"success"}`)
	fixtureSHA := sha256Hex(fixture)
	packet, files := interchangeTestPacket("device-studio", "shot-1", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	packet.Observation = &commonv1.DesignObservation{
		Id: "success-state", Route: "/plan", StateId: "success", DataRef: "fixture-7",
		DataPath: "fixtures/plan.json", DataSha256: fixtureSHA, DataMediaType: "application/json", DataSizeBytes: int64(len(fixture)),
	}
	packet.Artifacts = append(packet.Artifacts, &commonv1.DesignArtifact{
		Path: "artifacts/plan.png", MediaType: "image/png", SizeBytes: 3,
		ContentSha256: sha256Hex([]byte("png")), Role: "reference", Fidelity: commonv1.DesignFidelity_DESIGN_FIDELITY_CAPTURED,
		ObservationId: "success-state",
	})
	files["fixtures/plan.json"] = fixture
	files["artifacts/plan.png"] = []byte("png")
	if err := VerifyDesignInterchangePacket(packet, files); err != nil {
		t.Fatalf("valid observation fixture did not verify: %v", err)
	}

	t.Run("missing bytes", func(t *testing.T) {
		withoutFixture := cloneInterchangeFiles(files)
		delete(withoutFixture, "fixtures/plan.json")
		if err := VerifyDesignInterchangePacket(packet, withoutFixture); err == nil {
			t.Fatal("missing observation fixture bytes unexpectedly verified")
		}
	})
	t.Run("tampered bytes", func(t *testing.T) {
		tampered := cloneInterchangeFiles(files)
		tampered["fixtures/plan.json"] = []byte(`{"route":"/other"}`)
		if err := VerifyDesignInterchangePacket(packet, tampered); err == nil {
			t.Fatal("tampered observation fixture bytes unexpectedly verified")
		}
	})
	t.Run("unknown observation ID", func(t *testing.T) {
		badPacket := proto.Clone(packet).(*commonv1.DesignInterchangePacket)
		badPacket.Artifacts[len(badPacket.Artifacts)-1].ObservationId = "different-state"
		if err := VerifyDesignInterchangePacket(badPacket, files); err == nil {
			t.Fatal("artifact with unknown observation ID unexpectedly verified")
		}
	})
}

func cloneInterchangeFiles(files map[string][]byte) map[string][]byte {
	cloned := make(map[string][]byte, len(files))
	for name, data := range files {
		cloned[name] = append([]byte(nil), data...)
	}
	return cloned
}
