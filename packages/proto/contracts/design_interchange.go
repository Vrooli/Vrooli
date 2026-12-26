package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// ParseAndVerifyDesignInterchangePacket strictly parses common packet JSON and
// verifies every package-relative payload, material, and artifact reference
// against files supplied by the caller. files contains all package data files
// other than package.json and the packet JSON itself. This helper performs no
// filesystem access, URL fetch, conversion, or rights-status upgrade.
func ParseAndVerifyDesignInterchangePacket(packetJSON []byte, files map[string][]byte) (*commonv1.DesignInterchangePacket, error) {
	packet := &commonv1.DesignInterchangePacket{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(packetJSON, packet); err != nil {
		return nil, fmt.Errorf("decode design interchange packet: %w", err)
	}
	if err := VerifyDesignInterchangePacket(packet, files); err != nil {
		return nil, err
	}
	return packet, nil
}

// VerifyDesignInterchangePacket validates the shared packet invariants using
// only the supplied packet and package bytes. Rights assertions are validated
// as declared and are never inferred from media metadata or hashes.
func VerifyDesignInterchangePacket(packet *commonv1.DesignInterchangePacket, files map[string][]byte) error {
	if packet == nil || packet.GetSchema() != "experience-design.interchange/v1" || strings.TrimSpace(packet.GetPacketId()) == "" {
		return fmt.Errorf("design interchange schema and packet identity are required")
	}
	source := packet.GetSource()
	payload := packet.GetNativePayload()
	if source == nil || strings.TrimSpace(source.GetOwner()) == "" || strings.TrimSpace(source.GetDocumentId()) == "" || strings.TrimSpace(source.GetRevision()) == "" || !validInterchangeSHA(source.GetContentSha256()) {
		return fmt.Errorf("design interchange source owner, document, revision, and content hash are required")
	}
	if payload == nil || payload.GetMediaType() == "" || payload.GetFormat() == "" || payload.GetSchema() == "" || payload.GetSizeBytes() <= 0 || !validInterchangeSHA(payload.GetContentSha256()) {
		return fmt.Errorf("design interchange native payload metadata is incomplete")
	}
	if !safeInterchangePath(payload.GetPath()) {
		return fmt.Errorf("design interchange native payload path is unsafe")
	}
	if source.GetContentSha256() != payload.GetContentSha256() {
		return fmt.Errorf("design interchange source hash does not identify its native payload")
	}
	referenced := map[string]interchangeFileReference{}
	if err := verifyInterchangeFile(files, referenced, payload.GetPath(), payload.GetContentSha256(), payload.GetSizeBytes(), payload.GetMediaType(), "native payload", interchangeFileKindUnique); err != nil {
		return err
	}
	if packet.GetTarget() != nil {
		target := packet.GetTarget()
		if strings.TrimSpace(target.GetOwner()) == "" {
			return fmt.Errorf("design interchange target owner is required when target identity is present")
		}
		if target.GetContentSha256() != "" && !validInterchangeSHA(target.GetContentSha256()) {
			return fmt.Errorf("design interchange target content hash is malformed")
		}
		if (target.GetRevision() == "") != (target.GetContentSha256() == "") {
			return fmt.Errorf("design interchange target base revision and content hash must be supplied together")
		}
	}
	observation := packet.GetObservation()
	if observation != nil {
		if strings.TrimSpace(observation.GetId()) == "" {
			return fmt.Errorf("design interchange observation identity is required")
		}
		fixtureFieldsPresent := observation.GetDataPath() != "" || observation.GetDataSha256() != "" || observation.GetDataMediaType() != "" || observation.GetDataSizeBytes() != 0
		if observation.GetDataRef() == "" {
			if fixtureFieldsPresent {
				return fmt.Errorf("design interchange observation fixture metadata requires a data reference")
			}
		} else {
			if !safeInterchangePath(observation.GetDataPath()) || !validInterchangeSHA(observation.GetDataSha256()) || observation.GetDataMediaType() == "" || observation.GetDataSizeBytes() <= 0 {
				return fmt.Errorf("design interchange observation fixture metadata is incomplete")
			}
			if err := verifyInterchangeFile(files, referenced, observation.GetDataPath(), observation.GetDataSha256(), observation.GetDataSizeBytes(), observation.GetDataMediaType(), "observation fixture", interchangeFileKindUnique); err != nil {
				return err
			}
		}
	}
	if observation := packet.GetObservation(); observation != nil {
		if (observation.GetViewportWidth() == 0) != (observation.GetViewportHeight() == 0) || observation.GetViewportWidth() < 0 || observation.GetViewportHeight() < 0 {
			return fmt.Errorf("design interchange observation has incomplete viewport dimensions")
		}
		for name, values := range map[string][]string{"requested": observation.GetRequestedCapabilities(), "observed": observation.GetObservedCapabilities()} {
			seen := map[string]bool{}
			for _, value := range values {
				if strings.TrimSpace(value) == "" || seen[value] {
					return fmt.Errorf("design interchange observation has an empty or duplicate %s capability", name)
				}
				seen[value] = true
			}
		}
	}
	materials := make(map[string]*commonv1.DesignMaterial, len(packet.GetMaterials()))
	for _, material := range packet.GetMaterials() {
		if material == nil || strings.TrimSpace(material.GetRef()) == "" {
			return fmt.Errorf("design interchange material reference is required")
		}
		if _, exists := materials[material.GetRef()]; exists {
			return fmt.Errorf("duplicate design interchange material ref %q", material.GetRef())
		}
		if material.GetUseStatus() == commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNSPECIFIED || material.GetUseStatus() < commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN || material.GetUseStatus() > commonv1.DesignUseStatus_DESIGN_USE_STATUS_SCENARIO_RUNTIME {
			return fmt.Errorf("design interchange material %q has invalid or unspecified rights status", material.GetRef())
		}
		if material.GetContentSha256() != "" && !validInterchangeSHA(material.GetContentSha256()) {
			return fmt.Errorf("design interchange material %q has malformed content hash", material.GetRef())
		}
		if material.GetPath() != "" {
			if !safeInterchangePath(material.GetPath()) || material.GetMediaType() == "" || !validInterchangeSHA(material.GetContentSha256()) {
				return fmt.Errorf("design interchange material %q has incomplete local asset metadata", material.GetRef())
			}
			blob, ok := files[material.GetPath()]
			if !ok {
				return fmt.Errorf("design interchange material %q points to missing package bytes", material.GetRef())
			}
			if err := verifyInterchangeFile(files, referenced, material.GetPath(), material.GetContentSha256(), int64(len(blob)), material.GetMediaType(), "material "+material.GetRef(), interchangeFileKindMaterial); err != nil {
				return err
			}
		}
		materials[material.GetRef()] = material
	}
	regionIDs := map[string]bool{}
	nodeIDs := map[string]bool{}
	for _, region := range packet.GetRegions() {
		if region == nil || strings.TrimSpace(region.GetId()) == "" || regionIDs[region.GetId()] {
			return fmt.Errorf("design interchange region identity is missing or duplicated")
		}
		if strings.TrimSpace(region.GetSelectorFormat()) == "" || strings.TrimSpace(region.GetSelector()) == "" {
			return fmt.Errorf("design interchange region %q requires a selector format and stable selector", region.GetId())
		}
		regionIDs[region.GetId()] = true
		if region.GetBaseSha256() != "" && !validInterchangeSHA(region.GetBaseSha256()) {
			return fmt.Errorf("design interchange region %q has malformed base hash", region.GetId())
		}
		if region.GetBaseSha256() != "" {
			want, err := DesignRegionContentSHA256(region)
			if err != nil || region.GetBaseSha256() != want {
				return fmt.Errorf("design interchange region %q base hash does not bind its content", region.GetId())
			}
		}
		if err := verifyInterchangeNodes(region.GetNodes(), materials, nodeIDs); err != nil {
			return err
		}
	}
	variantIDs := map[string]bool{}
	for _, variant := range packet.GetVariants() {
		if variant == nil || strings.TrimSpace(variant.GetKind()) == "" || strings.TrimSpace(variant.GetId()) == "" {
			return fmt.Errorf("design interchange variant kind and identity are required")
		}
		key := variant.GetKind() + "/" + variant.GetId()
		if variantIDs[key] {
			return fmt.Errorf("duplicate design interchange variant %q", key)
		}
		variantIDs[key] = true
		if (variant.GetViewportWidth() == 0) != (variant.GetViewportHeight() == 0) || variant.GetViewportWidth() < 0 || variant.GetViewportHeight() < 0 {
			return fmt.Errorf("design interchange variant %q has incomplete viewport dimensions", key)
		}
	}
	for _, artifact := range packet.GetArtifacts() {
		if artifact == nil || artifact.GetRole() == "" || artifact.GetMediaType() == "" || artifact.GetSizeBytes() <= 0 || !validInterchangeSHA(artifact.GetContentSha256()) || !safeInterchangePath(artifact.GetPath()) {
			return fmt.Errorf("design interchange artifact metadata is incomplete")
		}
		if artifact.GetFidelity() == commonv1.DesignFidelity_DESIGN_FIDELITY_UNSPECIFIED || artifact.GetFidelity() < commonv1.DesignFidelity_DESIGN_FIDELITY_SKETCH || artifact.GetFidelity() > commonv1.DesignFidelity_DESIGN_FIDELITY_RENDERED {
			return fmt.Errorf("design interchange artifact %q has invalid fidelity", artifact.GetRole())
		}
		if artifact.GetObservationId() != "" && (observation == nil || artifact.GetObservationId() != observation.GetId()) {
			return fmt.Errorf("design interchange artifact %q references an unknown observation %q", artifact.GetRole(), artifact.GetObservationId())
		}
		if err := verifyInterchangeFile(files, referenced, artifact.GetPath(), artifact.GetContentSha256(), artifact.GetSizeBytes(), artifact.GetMediaType(), "artifact "+artifact.GetRole(), interchangeFileKindUnique); err != nil {
			return err
		}
	}
	if packet.GetTokenSet() != nil {
		tokens := packet.GetTokenSet()
		if tokens.GetOwner() == "" || tokens.GetOwner() != source.GetOwner() || tokens.GetId() == "" || tokens.GetRevision() == "" || !validInterchangeSHA(tokens.GetContentSha256()) {
			return fmt.Errorf("design interchange token set identity is incomplete or belongs to a different owner")
		}
		wantTokenHash, err := DesignTokenSetContentSHA256(tokens)
		if err != nil || tokens.GetContentSha256() != wantTokenHash {
			return fmt.Errorf("design interchange token set content hash does not bind its embedded records")
		}
		names := map[string]bool{}
		for _, token := range tokens.GetTokens() {
			if token == nil || strings.TrimSpace(token.GetName()) == "" || strings.TrimSpace(token.GetValueKind()) == "" || names[token.GetName()] {
				return fmt.Errorf("design interchange token name or value kind is missing or duplicated")
			}
			names[token.GetName()] = true
		}
	}
	if observation := packet.GetObservation(); observation != nil {
		if (observation.GetViewportWidth() == 0) != (observation.GetViewportHeight() == 0) || observation.GetViewportWidth() < 0 || observation.GetViewportHeight() < 0 {
			return fmt.Errorf("design interchange observation has incomplete viewport dimensions")
		}
	}
	if lineage := packet.GetLineage(); lineage != nil {
		for field, hash := range map[string]string{"source_base_sha256": lineage.GetSourceBaseSha256(), "target_base_sha256": lineage.GetTargetBaseSha256()} {
			if hash != "" && !validInterchangeSHA(hash) {
				return fmt.Errorf("design interchange lineage %s is malformed", field)
			}
		}
		if lineage.GetTargetBaseSha256() != "" && lineage.GetTargetBaseRevision() == "" {
			return fmt.Errorf("design interchange target base hash requires a base revision")
		}
	}
	if receipt := packet.GetReceipt(); receipt != nil {
		if receipt.GetAdapter() == "" || receipt.GetAdapterVersion() == "" || !validInterchangeSHA(receipt.GetSourceSha256()) || receipt.GetSourceSha256() != source.GetContentSha256() || receipt.GetResult() == commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSPECIFIED || receipt.GetResult() < commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_APPLIED || receipt.GetResult() > commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_REFUSED {
			return fmt.Errorf("design interchange adapter receipt metadata is incomplete")
		}
		if receipt.GetTargetSha256() != "" && !validInterchangeSHA(receipt.GetTargetSha256()) {
			return fmt.Errorf("design interchange adapter receipt target hash is malformed")
		}
		if receipt.GetResult() == commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_APPLIED && (receipt.GetTargetRevision() == "" || !validInterchangeSHA(receipt.GetTargetSha256())) {
			return fmt.Errorf("applied design interchange receipt requires target revision and content hash")
		}
		for _, disposition := range receipt.GetDispositions() {
			if disposition == nil || disposition.GetSourcePath() == "" || disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSPECIFIED || disposition.GetStatus() < commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED || disposition.GetStatus() > commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED {
				return fmt.Errorf("design interchange disposition is incomplete")
			}
			if (disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED || disposition.GetStatus() == commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_NORMALIZED) && disposition.GetTargetPath() == "" {
				return fmt.Errorf("mapped or normalized design disposition requires a target path")
			}
		}
	}
	for file := range files {
		if !safeInterchangePath(file) {
			return fmt.Errorf("design interchange package contains unsafe path %q", file)
		}
		if _, ok := referenced[file]; !ok {
			return fmt.Errorf("design interchange package contains unlisted file %q", file)
		}
	}
	return nil
}

// DesignTokenSetContentSHA256 returns the SHA-256 of the deterministic
// protobuf wire encoding of the token set with ContentSha256 cleared. Token
// order is significant and is preserved exactly. This gives owners a
// cross-language byte-level rule without JSON canonicalization differences.
func DesignTokenSetContentSHA256(tokens *commonv1.DesignTokenSet) (string, error) {
	if tokens == nil {
		return "", fmt.Errorf("design token set is nil")
	}
	canonical := proto.Clone(tokens).(*commonv1.DesignTokenSet)
	canonical.ContentSha256 = ""
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("marshal canonical design token set: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// DesignRegionContentSHA256 returns the SHA-256 of deterministic protobuf wire
// bytes for the exact DesignRegion with BaseSha256 cleared. Node and child
// order are significant; map fields within nodes use deterministic ordering.
func DesignRegionContentSHA256(region *commonv1.DesignRegion) (string, error) {
	if region == nil {
		return "", fmt.Errorf("design region is nil")
	}
	canonical := proto.Clone(region).(*commonv1.DesignRegion)
	canonical.BaseSha256 = ""
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(canonical)
	if err != nil {
		return "", fmt.Errorf("marshal canonical design region: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func verifyInterchangeNodes(nodes []*commonv1.DesignNode, materials map[string]*commonv1.DesignMaterial, ids map[string]bool) error {
	for _, node := range nodes {
		if node == nil || strings.TrimSpace(node.GetId()) == "" || ids[node.GetId()] {
			return fmt.Errorf("design interchange node identity is missing or duplicated")
		}
		ids[node.GetId()] = true
		if node.GetKind() == commonv1.DesignNodeKind_DESIGN_NODE_KIND_UNSPECIFIED || node.GetKind() < commonv1.DesignNodeKind_DESIGN_NODE_KIND_CONTAINER || node.GetKind() > commonv1.DesignNodeKind_DESIGN_NODE_KIND_BUTTON {
			return fmt.Errorf("design interchange node %q has invalid kind", node.GetId())
		}
		if node.GetAssetRef() != "" && materials[node.GetAssetRef()] == nil {
			return fmt.Errorf("design interchange node %q references undeclared material %q", node.GetId(), node.GetAssetRef())
		}
		if err := verifyInterchangeNodes(node.GetChildren(), materials, ids); err != nil {
			return err
		}
	}
	return nil
}

type interchangeFileKind uint8

const (
	interchangeFileKindUnique interchangeFileKind = iota
	interchangeFileKindMaterial
)

type interchangeFileReference struct {
	sha256    string
	size      int64
	mediaType string
	kind      interchangeFileKind
}

func verifyInterchangeFile(files map[string][]byte, referenced map[string]interchangeFileReference, filename, expectedSHA string, expectedSize int64, mediaType, label string, kind interchangeFileKind) error {
	if !safeInterchangePath(filename) || !validInterchangeSHA(expectedSHA) || expectedSize <= 0 || strings.TrimSpace(mediaType) == "" {
		return fmt.Errorf("design interchange %s metadata is malformed", label)
	}
	data, ok := files[filename]
	if !ok {
		return fmt.Errorf("design interchange %s bytes are missing at %q", label, filename)
	}
	if int64(len(data)) != expectedSize || sha256Hex(data) != expectedSHA {
		return fmt.Errorf("design interchange %s bytes do not match size and SHA-256", label)
	}
	if previous, exists := referenced[filename]; exists {
		if kind != interchangeFileKindMaterial || previous.kind != interchangeFileKindMaterial {
			return fmt.Errorf("design interchange path %q is referenced by incompatible package members", filename)
		}
		if previous.sha256 != expectedSHA || previous.size != expectedSize || previous.mediaType != mediaType {
			return fmt.Errorf("design interchange material path %q is assigned conflicting content or media type", filename)
		}
	}
	referenced[filename] = interchangeFileReference{sha256: expectedSHA, size: expectedSize, mediaType: mediaType, kind: kind}
	return nil
}

func safeInterchangePath(value string) bool {
	if value == "" || strings.Contains(value, "\\") || path.IsAbs(value) || path.Clean(value) != value {
		return false
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func validInterchangeSHA(value string) bool {
	if len(value) != 64 || value != strings.ToLower(value) {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
