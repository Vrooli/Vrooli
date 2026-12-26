package shots

import (
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestDeviceStudioInterchangePacketBindsNativeShotAndMedia(t *testing.T) {
	payload := []byte(`{"presentation":{"sourceMediaId":"plate-source"}}`)
	media := []byte("plate bytes")
	mediaSHA := digest(media)
	p := shotPackage{
		Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: "project-1",
		SourceShotID: "shot-2", SourceRevision: 7, NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot",
		PayloadPath: "shot.json", PayloadSHA256: digest(payload),
		Media: []packageMedia{{SourceMediaID: "plate-source", OriginalName: "plate.png", MediaType: "image/png", SizeBytes: int64(len(media)), SHA256: mediaSHA, Path: "media/" + mediaSHA}},
	}
	packet, err := buildDesignInterchangePacket(p, payload)
	if err != nil {
		t.Fatal(err)
	}
	if packet.GetSchema() != designInterchangeSchema || packet.GetSource().GetOwner() != "device-studio" || packet.GetSource().GetDocumentId() != "shot-2" || packet.GetSource().GetRevision() != "7" || packet.GetSource().GetContentSha256() != digest(payload) {
		t.Fatalf("native source identity not bound: %+v", packet.GetSource())
	}
	native := packet.GetNativePayload()
	if native.GetPath() != p.PayloadPath || native.GetSchema() != p.NativeSchema || native.GetSizeBytes() != int64(len(payload)) || native.GetContentSha256() != digest(payload) {
		t.Fatalf("native payload metadata mismatch: %+v", native)
	}
	if len(packet.GetMaterials()) != 1 {
		t.Fatalf("materials count = %d, want 1", len(packet.GetMaterials()))
	}
	material := packet.GetMaterials()[0]
	if material.GetRef() != "plate-source" || material.GetPath() != "media/"+mediaSHA || material.GetContentSha256() != mediaSHA || material.GetMediaType() != "image/png" {
		t.Fatalf("material identity mismatch: %+v", material)
	}
	if material.GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN || material.GetLicenseId() != "" || material.GetAttribution() != "" || material.GetEvidenceRef() != "" {
		t.Fatalf("missing source-media rights were promoted: %+v", material)
	}
	if len(packet.GetRegions()) != 1 || packet.GetVariants() != nil || packet.GetTokenSet() != nil || packet.GetObservation() != nil {
		t.Fatal("packet should contain only its bounded screen image region projection")
	}
	region := packet.GetRegions()[0]
	if region.GetId() != "screen-content" || region.GetSelectorFormat() != "device-studio.shot-presentation/v1" || region.GetSelector() != "ShotSnapshot.presentation.source_media_id" || len(region.GetNodes()) != 1 {
		t.Fatalf("screen-content region identity mismatch: %+v", region)
	}
	imageNode := region.GetNodes()[0]
	if imageNode.GetKind() != commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE || imageNode.GetAssetRef() != material.GetRef() || imageNode.GetTokens() != nil {
		t.Fatalf("screen-content image node mismatch: %+v", imageNode)
	}
	wantRegionHash, err := contracts.DesignRegionContentSHA256(region)
	if err != nil || region.GetBaseSha256() != wantRegionHash {
		t.Fatalf("region base hash = %q, helper hash = %q, error = %v", region.GetBaseSha256(), wantRegionHash, err)
	}
	if packet.GetReceipt().GetResult() != commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED {
		t.Fatalf("semantic conversion result = %s, want UNSUPPORTED", packet.GetReceipt().GetResult())
	}
	var preserved, unsupported bool
	for _, disposition := range packet.GetReceipt().GetDispositions() {
		preserved = preserved || disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED
		unsupported = unsupported || disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED
	}
	if !preserved || !unsupported {
		t.Fatalf("loss dispositions lack preserved=%t unsupported=%t", preserved, unsupported)
	}
	files := map[string][]byte{p.PayloadPath: payload, material.GetPath(): media}
	if err := contracts.VerifyDesignInterchangePacket(packet, files); err != nil {
		t.Fatalf("shared packet verifier rejected Device Studio packet: %v", err)
	}
	if err := verifyDesignInterchangePacket(packet, p, payload, files); err != nil {
		t.Fatalf("owner packet verifier rejected its own packet: %v", err)
	}
}

func TestDeviceStudioInterchangePacketOmitsUnresolvedOrNonImageScreenSource(t *testing.T) {
	tests := []struct {
		name      string
		payload   string
		mediaType string
	}{
		{name: "missing source", payload: `{}`},
		{name: "missing packaged media", payload: `{"presentation":{"sourceMediaId":"missing"}}`},
		{name: "non-image source", payload: `{"presentation":{"sourceMediaId":"source"}}`, mediaType: "video/mp4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := []byte(tt.payload)
			media := []byte("source bytes")
			p := shotPackage{Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: "project-1", SourceShotID: "shot-2", SourceRevision: 7, NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: digest(payload)}
			if tt.mediaType != "" {
				mediaSHA := digest(media)
				p.Media = []packageMedia{{SourceMediaID: "source", OriginalName: "source.bin", MediaType: tt.mediaType, SizeBytes: int64(len(media)), SHA256: mediaSHA, Path: "media/" + mediaSHA}}
			}
			packet, err := buildDesignInterchangePacket(p, payload)
			if err != nil {
				t.Fatal(err)
			}
			if len(packet.GetRegions()) != 0 {
				t.Fatalf("regions = %+v, want none", packet.GetRegions())
			}
			var unsupported bool
			for _, disposition := range packet.GetReceipt().GetDispositions() {
				if disposition.GetSourcePath() == "ShotSnapshot.presentation.source_media_id" && disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED {
					unsupported = true
				}
			}
			if !unsupported {
				t.Fatal("missing or non-image source was not reported unsupported")
			}
			for _, material := range packet.GetMaterials() {
				if material.GetUseStatus() != commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN {
					t.Fatalf("material rights changed: %+v", material)
				}
			}
		})
	}
}

func TestDeviceStudioInterchangePacketRejectsMalformedOwnerMetadata(t *testing.T) {
	payload := []byte(`{"scene":{"plateMediaId":"plate-source"}}`)
	media := []byte("plate bytes")
	mediaSHA := digest(media)
	p := shotPackage{Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: "project-1", SourceShotID: "shot-2", SourceRevision: 7, NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: digest(payload), Media: []packageMedia{{SourceMediaID: "plate-source", OriginalName: "plate.png", MediaType: "image/png", SizeBytes: int64(len(media)), SHA256: mediaSHA, Path: "media/" + mediaSHA}}}
	basePacket, err := buildDesignInterchangePacket(p, payload)
	if err != nil {
		t.Fatal(err)
	}
	baseFiles := map[string][]byte{p.PayloadPath: payload, "media/" + mediaSHA: media}
	tests := []struct {
		name   string
		mutate func(*commonv1.DesignInterchangePacket)
		want   string
	}{
		{name: "foreign native owner", mutate: func(packet *commonv1.DesignInterchangePacket) { packet.Source.Owner = "landing-page-business-suite" }, want: "native shot package"},
		{name: "wrong source revision", mutate: func(packet *commonv1.DesignInterchangePacket) { packet.Source.Revision = "8" }, want: "native shot package"},
		{name: "payload path escape", mutate: func(packet *commonv1.DesignInterchangePacket) { packet.NativePayload.Path = "../shot.json" }, want: "unsafe"},
		{name: "missing asset", mutate: func(packet *commonv1.DesignInterchangePacket) { packet.Materials[0].Path = "media/missing" }, want: "missing"},
		{name: "rights upgraded without evidence", mutate: func(packet *commonv1.DesignInterchangePacket) {
			packet.Materials[0].UseStatus = commonv1.DesignUseStatus_DESIGN_USE_STATUS_SHIPPING_AUTHORIZED
		}, want: "native shot package"},
		{name: "receipt loss hidden", mutate: func(packet *commonv1.DesignInterchangePacket) { packet.Receipt.Dispositions = nil }, want: "native shot package"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packet := protoClonePacket(t, basePacket)
			tt.mutate(packet)
			if err := verifyDesignInterchangePacket(packet, p, payload, baseFiles); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("verification error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func protoClonePacket(t *testing.T, packet *commonv1.DesignInterchangePacket) *commonv1.DesignInterchangePacket {
	t.Helper()
	data, err := marshalDesignInterchangePacket(packet)
	if err != nil {
		t.Fatal(err)
	}
	copy := &commonv1.DesignInterchangePacket{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(data, copy); err != nil {
		t.Fatal(err)
	}
	return copy
}
