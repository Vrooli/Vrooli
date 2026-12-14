package shots

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shotsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/shots"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	designInterchangeSchema = "experience-design.interchange/v1"
	designPacketPath        = "design_packet.json"
)

func marshalDesignInterchangePacket(packet *commonv1.DesignInterchangePacket) ([]byte, error) {
	data, err := (protojson.MarshalOptions{Indent: "  "}).Marshal(packet)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func buildDesignInterchangePacket(p shotPackage, payload []byte) (*commonv1.DesignInterchangePacket, error) {
	if p.Owner != "device-studio" || p.SourceProjectID == "" || p.SourceShotID == "" || p.SourceRevision <= 0 || len(payload) == 0 || digest(payload) != p.PayloadSHA256 {
		return nil, fmt.Errorf("cannot build interchange packet from incomplete native shot identity")
	}
	packetIdentity, err := json.Marshal([]string{p.Owner, p.SourceProjectID, p.SourceShotID, strconv.FormatInt(p.SourceRevision, 10), p.PayloadSHA256})
	if err != nil {
		return nil, fmt.Errorf("encode packet identity: %w", err)
	}
	snapshot := &shotsv1.ShotSnapshot{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(payload, snapshot); err != nil {
		return nil, fmt.Errorf("decode owner-native ShotSnapshot for interchange: %w", err)
	}
	packet := &commonv1.DesignInterchangePacket{
		Schema:   designInterchangeSchema,
		PacketId: "device-studio:" + digest(packetIdentity),
		Source: &commonv1.DesignOwnerIdentity{
			Owner: "device-studio", DocumentId: p.SourceShotID,
			Revision: strconv.FormatInt(p.SourceRevision, 10), ContentSha256: p.PayloadSHA256,
		},
		NativePayload: &commonv1.DesignPayloadRef{
			Path: p.PayloadPath, MediaType: "application/json", Format: "protobuf-json",
			Schema: p.NativeSchema, ContentSha256: p.PayloadSHA256, SizeBytes: int64(len(payload)),
		},
		// ShotSnapshot has no reusable token set, route/state/data observation,
		// app node tree, or display/state/locale variant contract. Its one
		// packaged screen image can still be projected below.
		Receipt: &commonv1.DesignAdapterReceipt{
			Adapter: "device-studio.shot-package/v1", AdapterVersion: "1",
			SourceSha256: p.PayloadSHA256, Result: commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED,
			Dispositions: shotInterchangeDispositions(),
		},
	}
	for _, item := range p.Media {
		if item.SourceMediaID == "" || item.Path != mediaPath(item) || !validSHA256(item.SHA256) || item.SizeBytes <= 0 || item.MediaType == "" {
			return nil, fmt.Errorf("cannot build interchange packet from malformed media identity %q", item.SourceMediaID)
		}
		packet.Materials = append(packet.Materials, &commonv1.DesignMaterial{
			Ref: item.SourceMediaID, ContentSha256: item.SHA256,
			UseStatus: commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN,
			Path:      item.Path, MediaType: item.MediaType,
		})
	}
	if sourceID := snapshot.GetPresentation().GetSourceMediaId(); sourceID != "" {
		for _, material := range packet.GetMaterials() {
			if material.GetRef() == sourceID && strings.HasPrefix(strings.ToLower(material.GetMediaType()), "image/") {
				region := &commonv1.DesignRegion{
					Id: "screen-content", SelectorFormat: "device-studio.shot-presentation/v1",
					Selector: "ShotSnapshot.presentation.source_media_id",
					Nodes:    []*commonv1.DesignNode{{Id: "screen-content-image", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE, AssetRef: sourceID}},
				}
				region.BaseSha256, err = contracts.DesignRegionContentSHA256(region)
				if err != nil {
					return nil, fmt.Errorf("hash Device Studio screen-content projection: %w", err)
				}
				packet.Regions = append(packet.Regions, region)
				packet.Receipt.Dispositions = append(packet.Receipt.Dispositions, &commonv1.DesignDisposition{
					SourcePath: "ShotSnapshot.presentation.source_media_id", TargetPath: "regions/screen-content",
					Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED,
					Reason: "The exact packaged image material is projected as screen content; fit, capture-area, viewport, and chrome semantics remain unsupported.",
				})
				break
			}
		}
	}
	if len(packet.GetRegions()) == 0 {
		reason := "The presentation source media ID is missing or does not resolve to packaged image media; no screen-content region is emitted."
		packet.Receipt.Dispositions = append(packet.Receipt.Dispositions, &commonv1.DesignDisposition{
			SourcePath: "ShotSnapshot.presentation.source_media_id", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: reason,
		})
	}
	return packet, nil
}

func shotInterchangeDispositions() []*commonv1.DesignDisposition {
	return []*commonv1.DesignDisposition{
		{SourcePath: "ShotSnapshot", TargetPath: "native_payload", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "The exact owner-native payload remains available and editable in Device Studio; the bounded screen image projection does not replace it."},
		{SourcePath: "ShotSnapshot.scene", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Photographic plate geometry, display raster dimensions, depiction label, and active/hardware masks have no equivalent in the common node model. Referenced bytes are listed as materials, but their scene roles are not projected."},
		{SourcePath: "ShotSnapshot.presentation", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Capture area, fit mode, viewport, phone/browser chrome, and matte do not map to a generic common variant or node without losing Device Studio semantics. The exact source image relationship is reported separately when it can be projected."},
		{SourcePath: "ShotSnapshot.motion_mode", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Device Studio motion modes are not represented by common node structure."},
		{SourcePath: "ShotSnapshot.video_timing", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Source clock, inspection receipt, trim schedule, playback/output rates, and sample binding remain Device Studio-specific."},
		{SourcePath: "ShotSnapshot.camera_motion", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Photographic camera motion does not map to common node layout or interaction behavior."},
		{SourcePath: "ShotSnapshot.physical_binding", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Physical device, scene, motion, support, and camera bindings have no common design-node representation."},
		{SourcePath: "ShotSnapshot.readability_proof", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Output-region content requirements and render-time readability bounds remain Device Studio review semantics."},
		{SourcePath: "ShotSnapshot.layered_parallax", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "Layer depths, masks, overscan, and camera travel are preserved only in the native payload; no common motion projection is emitted."},
		{SourcePath: "ShotSnapshot media references", TargetPath: "materials", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, Reason: "Referenced project media bytes are declared by source media ID, media type, package path, and SHA-256. The screen image source relationship is projected when eligible; other media roles remain native-only."},
	}
}

func verifyDesignInterchangePacket(packet *commonv1.DesignInterchangePacket, p shotPackage, payload []byte, files map[string][]byte) error {
	if packet == nil {
		return fmt.Errorf("shot package has no design interchange packet")
	}
	if err := contracts.VerifyDesignInterchangePacket(packet, files); err != nil {
		return fmt.Errorf("verify common design interchange packet: %w", err)
	}
	expected, err := buildDesignInterchangePacket(p, payload)
	if err != nil {
		return err
	}
	if !proto.Equal(packet, expected) {
		return fmt.Errorf("design interchange packet identity, asset refs, rights, or dispositions do not match the native shot package")
	}
	return nil
}
