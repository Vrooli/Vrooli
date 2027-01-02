package shots

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shotsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/shots"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestShotPackageVerifiesOwnerPayloadAndProjectMedia(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "shot-package")
	plate := []byte("plate bytes")
	payload, err := (protojson.MarshalOptions{}).Marshal(&shotsv1.ShotSnapshot{
		Scene:           &shotsv1.PhotographicScene{PlateMediaId: "source-plate", ActiveMaskMediaId: "source-mask"},
		Presentation:    &shotsv1.ScreenPresentation{SourceMediaId: "source-screen"},
		LayeredParallax: &shotsv1.LayeredParallaxMotion{Layers: []*shotsv1.LayeredParallaxLayer{{ImageMediaId: "source-layer-image", MaskMediaId: "source-layer-mask"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Keep the fixture compact while asserting every recursively referenced ID.
	snapshot := &shotsv1.ShotSnapshot{}
	if err := (protojson.UnmarshalOptions{}).Unmarshal(payload, snapshot); err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"source-layer-image", "source-layer-mask", "source-mask", "source-plate", "source-screen"}
	if got := snapshotMediaIDs(snapshot); strings.Join(got, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("snapshot media ids = %v, want %v", got, wantIDs)
	}
	// Use one unique fixture byte string for each referenced media identity.
	blobs := map[string][]byte{}
	media := make([]packageMedia, 0, len(wantIDs))
	for i, id := range wantIDs {
		blob := plate
		if i > 0 {
			blob = []byte(id + " bytes")
		}
		blobs[id] = blob
		media = append(media, packageMedia{SourceMediaID: id, OriginalName: id + ".png", MediaType: "image/png", SizeBytes: int64(len(blob)), SHA256: digest(blob)})
	}
	p := shotPackage{Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: "project-a", SourceShotID: "shot-a", SourceRevision: 3, Name: "Original", NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: digest(payload), Media: media}
	built, err := writeShotPackage(root, p, payload, blobs)
	if err != nil {
		t.Fatal(err)
	}
	verified, gotSnapshot, err := verifyShotPackage(root)
	if err != nil {
		t.Fatal(err)
	}
	if verified.PackageSHA256 == "" || verified.PackageSHA256 != built.PackageSHA256 || verified.SourceRevision != 3 || verified.Owner != "device-studio" || len(verified.Media) != len(wantIDs) || verified.InterchangePath != "design_packet.json" {
		t.Fatalf("verified identity incomplete: %+v", verified)
	}
	remap := map[string]string{}
	for _, id := range wantIDs {
		remap[id] = "receiver-" + id
	}
	if err := remapSnapshotMedia(gotSnapshot, remap); err != nil {
		t.Fatal(err)
	}
	for _, id := range snapshotMediaIDs(gotSnapshot) {
		if !strings.HasPrefix(id, "receiver-") {
			t.Fatalf("media reference %q was not remapped", id)
		}
	}
	packetPath := filepath.Join(root, "design_packet.json")
	packetBytes, err := os.ReadFile(packetPath)
	if err != nil {
		t.Fatal(err)
	}
	packet := &commonv1.DesignInterchangePacket{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(packetBytes, packet); err != nil {
		t.Fatal(err)
	}
	packet.Source.Owner = "landing-page-business-suite"
	packetBytes, err = marshalDesignInterchangePacket(packet)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packetPath, packetBytes, 0600); err != nil {
		t.Fatal(err)
	}
	built.InterchangeSHA256 = digest(packetBytes)
	built.PackageSHA256 = canonicalPackageHash(built)
	manifestBytes, err := json.MarshalIndent(built, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes = append(manifestBytes, '\n')
	if err := os.WriteFile(filepath.Join(root, "package.json"), manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifyShotPackage(root); err == nil || !strings.Contains(err.Error(), "native shot package") {
		t.Fatalf("foreign packet owner verification error = %v", err)
	}
}

func TestShotPackageRejectsTamperedMediaAndIncompleteManifest(t *testing.T) {
	root := filepath.Join(t.TempDir(), "pkg")
	payload, _ := (protojson.MarshalOptions{}).Marshal(&shotsv1.ShotSnapshot{Scene: &shotsv1.PhotographicScene{PlateMediaId: "source-plate"}})
	blob := []byte("verified image")
	p := shotPackage{Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: "project-a", SourceShotID: "shot-a", SourceRevision: 1, Name: "Shot", NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: digest(payload), Media: []packageMedia{{SourceMediaID: "source-plate", OriginalName: "plate.png", MediaType: "image/png", SizeBytes: int64(len(blob)), SHA256: digest(blob)}}}
	if _, err := writeShotPackage(root, p, payload, map[string][]byte{"source-plate": blob}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "media", digest(blob)), []byte("tampered image"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifyShotPackage(root); err == nil || !strings.Contains(err.Error(), "hash does not match") {
		t.Fatalf("tampered media verification error = %v", err)
	}
	packetPath := filepath.Join(root, "design_packet.json")
	packetBytes, err := os.ReadFile(packetPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packetPath, append(packetBytes, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifyShotPackage(root); err == nil || !strings.Contains(err.Error(), "packet hash") {
		t.Fatalf("tampered interchange packet verification error = %v", err)
	}
	if err := os.WriteFile(packetPath, packetBytes, 0600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "media", digest(blob)), blob, 0600); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["unexpected"] = true
	manifestBytes, _ = json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(root, "package.json"), manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifyShotPackage(root); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("unknown-field verification error = %v", err)
	}
}

func TestRemapSnapshotMediaRequiresEveryReceiverIdentity(t *testing.T) {
	snapshot := &shotsv1.ShotSnapshot{Scene: &shotsv1.PhotographicScene{PlateMediaId: "plate", ActiveMaskMediaId: "mask"}}
	if err := remapSnapshotMedia(snapshot, map[string]string{"plate": "new-plate"}); err == nil || !strings.Contains(err.Error(), "mask") {
		t.Fatalf("missing media mapping error = %v", err)
	}
}

func TestShotPackageAcceptsLegacyV1WithoutInterchangeSidecar(t *testing.T) {
	root := filepath.Join(t.TempDir(), "legacy-shot-package")
	payload, _ := (protojson.MarshalOptions{}).Marshal(&shotsv1.ShotSnapshot{Scene: &shotsv1.PhotographicScene{PlateMediaId: "legacy-plate"}})
	blob := []byte("legacy image")
	p := shotPackage{Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: "project-old", SourceShotID: "shot-old", SourceRevision: 2, Name: "Legacy", NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: digest(payload), Media: []packageMedia{{SourceMediaID: "legacy-plate", OriginalName: "legacy.png", MediaType: "image/png", SizeBytes: int64(len(blob)), SHA256: digest(blob)}}}
	legacy, err := writeShotPackage(root, p, payload, map[string][]byte{"legacy-plate": blob})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, designPacketPath)); err != nil {
		t.Fatal(err)
	}
	legacy.InterchangePath = ""
	legacy.InterchangeSHA256 = ""
	legacy.PackageSHA256 = canonicalPackageHash(legacy)
	manifestBytes, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	manifestBytes = append(manifestBytes, '\n')
	if err := os.WriteFile(filepath.Join(root, "package.json"), manifestBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(manifestBytes), "interchange_path") || strings.Contains(string(manifestBytes), "interchange_sha256") {
		t.Fatal("legacy v1 fixture unexpectedly contains sidecar metadata")
	}
	verified, snapshot, err := verifyShotPackage(root)
	if err != nil {
		t.Fatalf("legacy native package did not verify: %v", err)
	}
	if verified.InterchangePath != "" || snapshot.GetScene().GetPlateMediaId() != "legacy-plate" {
		t.Fatalf("legacy native payload was not retained: package=%+v snapshot=%+v", verified, snapshot)
	}
	if err := remapSnapshotMedia(snapshot, map[string]string{"legacy-plate": "receiver-plate"}); err != nil || snapshot.GetScene().GetPlateMediaId() != "receiver-plate" {
		t.Fatalf("legacy native shot no longer supports import remapping: snapshot=%+v error=%v", snapshot, err)
	}
}

func TestShotPackageRejectsUnlistedMembersAndSymlinkedParents(t *testing.T) {
	newFixture := func(t *testing.T) (string, string) {
		t.Helper()
		root := filepath.Join(t.TempDir(), "shot-package")
		payload, _ := (protojson.MarshalOptions{}).Marshal(&shotsv1.ShotSnapshot{Scene: &shotsv1.PhotographicScene{PlateMediaId: "plate"}})
		blob := []byte("image")
		p := shotPackage{Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: "project", SourceShotID: "shot", SourceRevision: 1, Name: "Shot", NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: digest(payload), Media: []packageMedia{{SourceMediaID: "plate", OriginalName: "plate.png", MediaType: "image/png", SizeBytes: int64(len(blob)), SHA256: digest(blob)}}}
		if _, err := writeShotPackage(root, p, payload, map[string][]byte{"plate": blob}); err != nil {
			t.Fatal(err)
		}
		return root, filepath.Join(root, "media", digest(blob))
	}
	t.Run("unlisted extra file", func(t *testing.T) {
		root, _ := newFixture(t)
		if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("unexpected"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := verifyShotPackage(root); err == nil || !strings.Contains(err.Error(), "unlisted file") {
			t.Fatalf("extra member verification error = %v", err)
		}
	})
	t.Run("symlinked media parent", func(t *testing.T) {
		root, _ := newFixture(t)
		mediaDir := filepath.Join(root, "media")
		external := filepath.Join(t.TempDir(), "media")
		if err := os.Rename(mediaDir, external); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(external, mediaDir); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, _, err := verifyShotPackage(root); err == nil || !strings.Contains(err.Error(), "media directory") {
			t.Fatalf("symlinked media parent verification error = %v", err)
		}
	})
	t.Run("symlinked package parent", func(t *testing.T) {
		root, _ := newFixture(t)
		alias := filepath.Join(t.TempDir(), "package-alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, _, err := verifyShotPackage(alias); err == nil || !strings.Contains(err.Error(), "symlinked directory") {
			t.Fatalf("symlinked root verification error = %v", err)
		}
	})
}
