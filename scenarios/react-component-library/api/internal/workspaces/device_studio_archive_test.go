package workspaces

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func archiveFixture(t *testing.T, name string, rights commonv1.DesignUseStatus) []byte {
	t.Helper()
	var imageBuffer bytes.Buffer
	require.NoError(t, png.Encode(&imageBuffer, image.NewRGBA(image.Rect(0, 0, 2, 1))))
	mediaBytes := imageBuffer.Bytes()
	mediaHash := archiveDigest(mediaBytes)
	nativeBytes := []byte(`{"presentation":{"sourceMediaId":"fixture-screen"},"motionMode":"MOTION_MODE_FIXED"}`)
	nativeHash := archiveDigest(nativeBytes)
	packetIdentity, err := json.Marshal([]string{"device-studio", "fixture-project", "fixture-shot", "1", nativeHash})
	require.NoError(t, err)
	region := &commonv1.DesignRegion{Id: "screen-content", SelectorFormat: "device-studio.shot-presentation/v1", Selector: "ShotSnapshot.presentation.source_media_id", Nodes: []*commonv1.DesignNode{{Id: "screen-content-image", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_IMAGE, AssetRef: "fixture-screen"}}}
	region.BaseSha256, err = contracts.DesignRegionContentSHA256(region)
	require.NoError(t, err)
	packet := &commonv1.DesignInterchangePacket{
		Schema: "experience-design.interchange/v1", PacketId: "device-studio:" + archiveDigest(packetIdentity),
		Source:        &commonv1.DesignOwnerIdentity{Owner: "device-studio", DocumentId: "fixture-shot", Revision: "1", ContentSha256: nativeHash},
		NativePayload: &commonv1.DesignPayloadRef{Path: "shot.json", MediaType: "application/json", Format: "protobuf-json", Schema: "vrooli.device_studio.v1.shots.ShotSnapshot", ContentSha256: nativeHash, SizeBytes: int64(len(nativeBytes))},
		Regions:       []*commonv1.DesignRegion{region},
		Materials:     []*commonv1.DesignMaterial{{Ref: "fixture-screen", Path: "media/" + mediaHash, ContentSha256: mediaHash, MediaType: "image/png", UseStatus: rights}},
		Receipt:       &commonv1.DesignAdapterReceipt{Adapter: DeviceStudioShotArchiveFormat, AdapterVersion: "1", SourceSha256: nativeHash, Result: commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED, Dispositions: []*commonv1.DesignDisposition{{SourcePath: "ShotSnapshot.scene", Status: commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, Reason: "native scene remains owner-native"}}},
	}
	packetBytes, err := (protojson.MarshalOptions{Indent: "  "}).Marshal(packet)
	require.NoError(t, err)
	packetBytes = append(packetBytes, '\n')
	manifest := DeviceStudioShotManifest{Owner: "device-studio", Format: DeviceStudioShotArchiveFormat, SourceProjectID: "fixture-project", SourceShotID: "fixture-shot", SourceRevision: 1, Name: name, NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: nativeHash, InterchangePath: "design_packet.json", InterchangeSHA256: archiveDigest(packetBytes), Media: []DeviceStudioShotMedia{{SourceMediaID: "fixture-screen", OriginalName: "synthetic-screen.png", MediaType: "image/png", SizeBytes: int64(len(mediaBytes)), SHA256: mediaHash, Path: "media/" + mediaHash}}}
	canonical := manifest
	canonical.PackageSHA256 = ""
	canonicalBytes, err := json.Marshal(canonical)
	require.NoError(t, err)
	manifest.PackageSHA256 = archiveDigest(canonicalBytes)
	manifestBytes, err := json.Marshal(manifest)
	require.NoError(t, err)
	entries := map[string][]byte{"package.json": manifestBytes, "shot.json": nativeBytes, "design_packet.json": packetBytes, "media/" + mediaHash: mediaBytes}
	var bundle bytes.Buffer
	writer := zip.NewWriter(&bundle)
	_, err = writer.Create("media/")
	require.NoError(t, err)
	for _, entry := range []string{"package.json", "shot.json", "design_packet.json", "media/" + mediaHash} {
		file, createErr := writer.Create(entry)
		require.NoError(t, createErr)
		_, writeErr := file.Write(entries[entry])
		require.NoError(t, writeErr)
	}
	require.NoError(t, writer.Close())
	return bundle.Bytes()
}

func TestVerifyDeviceStudioShotArchivePreservesAllBytesAndUnknownRights(t *testing.T) {
	bundle := archiveFixture(t, "synthetic EX15 fixture", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	verified, err := VerifyDeviceStudioShotArchive(bundle)
	require.NoError(t, err)
	require.Equal(t, "device-studio", verified.Manifest.Owner)
	require.Equal(t, "fixture-shot", verified.Manifest.SourceShotID)
	require.Equal(t, archiveDigest(bundle), verified.BundleSHA256)
	require.Equal(t, verified.Manifest.PayloadSHA256, archiveDigest(verified.Files["shot.json"]))
	require.Equal(t, verified.Manifest.InterchangeSHA256, archiveDigest(verified.Files["design_packet.json"]))
	require.Equal(t, verified.Manifest.Media[0].SHA256, archiveDigest(verified.Files[verified.Manifest.Media[0].Path]))
}

func newArchiveDatabase(t *testing.T) Database {
	t.Helper()
	// Each test owns an isolated sqlite connection and applies the same domain
	// schema used by the live API boot path.
	db := dbtest.NewSQLite(t)
	require.NoError(t, Migrate(context.Background(), db))
	return db
}

func TestDeviceStudioShotArchiveStoreIsIdempotentConflictsAndImmutable(t *testing.T) {
	db := newArchiveDatabase(t)
	store := NewDeviceStudioShotArchiveStore(db)
	ctx := context.Background()
	bundle := archiveFixture(t, "synthetic fixture", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	first, created, err := store.Put(ctx, bundle)
	require.NoError(t, err)
	require.True(t, created)
	again, created, err := store.Put(ctx, bundle)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, first.ID, again.ID)
	archive, readback, err := store.Get(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, bundle, readback)
	require.Equal(t, archiveDigest(bundle), archive.BundleSHA256)
	require.Equal(t, "UNKNOWN", archive.Media[0].RightsStatus)
	_, created, err = store.Put(ctx, archiveFixture(t, "different exact package", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN))
	require.ErrorIs(t, err, ErrDeviceStudioArchiveConflict)
	require.False(t, created)
	_, err = db.ExecContext(ctx, `UPDATE device_studio_shot_archives SET bundle=? WHERE id=?`, []byte("tamper"), first.ID)
	require.Error(t, err)
	_, err = db.ExecContext(ctx, `DELETE FROM device_studio_shot_archives WHERE id=?`, first.ID)
	require.Error(t, err)
}

func TestDeviceStudioShotArchiveRejectsInvalidRightsAndPackageBeforeWrite(t *testing.T) {
	db := newArchiveDatabase(t)
	store := NewDeviceStudioShotArchiveStore(db)
	ctx := context.Background()
	invalid := archiveFixture(t, "invalid rights", commonv1.DesignUseStatus_DESIGN_USE_STATUS_SHIPPING_AUTHORIZED)
	_, _, err := store.Put(ctx, invalid)
	require.ErrorIs(t, err, ErrDeviceStudioArchiveInvalid)
	_, _, err = store.Put(ctx, []byte("not a ZIP"))
	require.ErrorIs(t, err, ErrDeviceStudioArchiveInvalid)
	valid := archiveFixture(t, "valid fixture", commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN)
	wrongOwner := rewriteArchiveEntry(t, valid, "package.json", func(raw []byte) []byte {
		var manifest DeviceStudioShotManifest
		require.NoError(t, json.Unmarshal(raw, &manifest))
		manifest.Owner = "foreign-owner"
		canonical := manifest
		canonical.PackageSHA256 = ""
		canonicalBytes, marshalErr := json.Marshal(canonical)
		require.NoError(t, marshalErr)
		manifest.PackageSHA256 = archiveDigest(canonicalBytes)
		updated, marshalErr := json.Marshal(manifest)
		require.NoError(t, marshalErr)
		return updated
	})
	_, _, err = store.Put(ctx, wrongOwner)
	require.ErrorIs(t, err, ErrDeviceStudioArchiveInvalid)
	tamperedNative := rewriteArchiveEntry(t, valid, "shot.json", func(raw []byte) []byte { return append(raw, ' ') })
	_, _, err = store.Put(ctx, tamperedNative)
	require.ErrorIs(t, err, ErrDeviceStudioArchiveInvalid)
	var rows int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM device_studio_shot_archives`).Scan(&rows))
	require.Zero(t, rows)
}

func rewriteArchiveEntry(t *testing.T, bundle []byte, target string, transform func([]byte) []byte) []byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	require.NoError(t, err)
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	for _, entry := range reader.File {
		data := []byte(nil)
		if !entry.FileInfo().IsDir() {
			stream, openErr := entry.Open()
			require.NoError(t, openErr)
			data, err = io.ReadAll(stream)
			require.NoError(t, err)
			require.NoError(t, stream.Close())
		}
		if entry.Name == target {
			data = transform(data)
		}
		destination, createErr := writer.Create(entry.Name)
		require.NoError(t, createErr)
		if _, writeErr := destination.Write(data); writeErr != nil {
			require.NoError(t, writeErr)
		}
	}
	require.NoError(t, writer.Close())
	return output.Bytes()
}

func TestVerifyDeviceStudioShotArchiveRejectsUnsafePathsAndSizeBounds(t *testing.T) {
	var pathBundle bytes.Buffer
	writer := zip.NewWriter(&pathBundle)
	file, err := writer.Create("../escape")
	require.NoError(t, err)
	_, err = file.Write([]byte("x"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	_, err = VerifyDeviceStudioShotArchive(pathBundle.Bytes())
	require.ErrorContains(t, err, "unsafe path")
	_, err = VerifyDeviceStudioShotArchive(bytes.Repeat([]byte("x"), int(MaxDeviceStudioArchiveBytes+1)))
	require.ErrorContains(t, err, "128 MiB")
	var manyFiles bytes.Buffer
	countWriter := zip.NewWriter(&manyFiles)
	for index := 0; index <= maxDeviceStudioArchiveFiles; index++ {
		file, createErr := countWriter.Create(fmt.Sprintf("unlisted-%d", index))
		require.NoError(t, createErr)
		_, writeErr := file.Write([]byte("x"))
		require.NoError(t, writeErr)
	}
	require.NoError(t, countWriter.Close())
	_, err = VerifyDeviceStudioShotArchive(manyFiles.Bytes())
	require.ErrorContains(t, err, "entries")
}

func TestDeviceStudioArchiveManifestRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	for name, raw := range map[string][]byte{
		"unknown":  []byte(`{"owner":"device-studio","unexpected":true}`),
		"trailing": []byte(fmt.Sprintf(`{"owner":"device-studio"} %q`, "extra")),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseDeviceStudioShotManifest(raw)
			require.Error(t, err)
		})
	}
}
