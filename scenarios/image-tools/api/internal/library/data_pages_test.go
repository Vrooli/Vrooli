package library

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Continue both legacy run cursors across a timestamp tie. The two endpoints
// use distinct ID keys. A cursor from either endpoint must fail on the other.
func TestPortableCursorOwnershipAndLegacyPages(t *testing.T) {
	f := newGalleryFixture(t)
	photo := f.upload("frame.png", solid(t, 77), 201, nil)
	f.upload("other.png", solid(t, 78), 201, nil)
	var snapshots []PhotoDataExportRun
	for range 2 {
		s, err := f.repo.CreatePhotoDataExport(f.ctx, f.owner, f.library)
		if err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, s)
		startPackage(t, f, photo, 1, "preserve")
	}
	const stamp = "2026-01-02T03:04:05.000000000Z"
	for _, table := range []string{"photo_data_export_run", "photo_data_import_run"} {
		if _, err := f.db.Exec("UPDATE "+table+" SET created_at=?", stamp); err != nil {
			t.Fatal(err)
		}
	}
	legacy := func(field, id string) string {
		encoded := fmt.Sprintf(`{"version":1,"library_id":%q,"created_at":%q,%q:%q}`, f.library, stamp, field, id)
		return base64.RawURLEncoding.EncodeToString([]byte(encoded))
	}
	exports, cursor, err := f.repo.ListPhotoDataExports(f.ctx, f.owner, f.library, 1, "")
	if err != nil || len(exports) != 1 || cursor != legacy("id", exports[0].ID) {
		t.Fatalf("export position: %+v %q %v", exports, cursor, err)
	}
	next, left, err := f.repo.ListPhotoDataExports(f.ctx, f.owner, f.library, 1, cursor)
	if err != nil || left != "" || len(next) != 1 || next[0].ID >= exports[0].ID {
		t.Fatalf("export tie: %+v %q %v", next, left, err)
	}
	imports, position, err := f.repo.ListPhotoDataImportRuns(f.ctx, f.owner, f.library, 1, "")
	if err != nil || len(imports) != 1 || position != legacy("run_id", imports[0].ID) {
		t.Fatalf("import position: %+v %q %v", imports, position, err)
	}
	rest, left, err := f.repo.ListPhotoDataImportRuns(f.ctx, f.owner, f.library, 1, position)
	if err != nil || left != "" || len(rest) != 1 || rest[0].ID >= imports[0].ID {
		t.Fatalf("import tie: %+v %q %v", rest, left, err)
	}
	f.call("GET", "/data-exports?cursor="+position, "", 400, nil)
	f.call("GET", "/data-import-runs?cursor="+cursor, "", 400, nil)
	f.call("GET", "/data-exports?cursor="+strings.Repeat("x", 4096), "", 400, nil)
	f.call("GET", "/data-import-runs?limit=0", "", 400, nil)
	f.call("GET", "/data-exports?limit=201", "", 400, nil)
	id := snapshots[0].ID
	records, token, err := f.repo.ListPhotoDataExportRecords(f.ctx, f.owner, f.library, id, 1, "")
	if err != nil || len(records) != 1 || token == "" {
		t.Fatalf("record page: %+v %s %v", records, token, err)
	}
	if _, _, err = f.repo.ListPhotoDataExportRecords(f.ctx, f.owner, f.library, snapshots[1].ID, 1, token); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cross-snapshot cursor %v", err)
	}
	if _, _, err = f.repo.ListPhotoDataExportItems(f.ctx, f.owner, f.library, id, 1, token); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("cross-resource cursor %v", err)
	}
	if _, _, err = f.repo.ListPhotoDataExportRecords(f.ctx, "other", f.library, id, 1, token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner cursor %v", err)
	}
	if _, _, err = f.repo.ListPhotoDataExportItems(f.ctx, "other", f.library, id, 1, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner items %v", err)
	}
	if _, err = f.repo.ListPhotoDataImportRecords(f.ctx, "other", f.library, imports[0].ID, 10, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-owner checkpoints %v", err)
	}
}

func TestPortablePreviewPreservesCollectionAndExplainsConflicts(t *testing.T) {
	f := newGalleryFixture(t)
	original, err := f.repo.ExportConfiguration(f.ctx, f.owner, f.library)
	if err != nil {
		t.Fatal(err)
	}
	source := original
	source.Collection.Name = "Incoming"
	source.Collection.Timezone = "Pacific/Auckland"
	source.Collection.FaceDetectionEnabled = !original.Collection.FaceDetectionEnabled
	source.Collection.PetDetectionEnabled = !original.Collection.PetDetectionEnabled
	source.Folders = append([]PortableFolderConfiguration{}, original.Folders...)
	source.Folders[0].Archived = !source.Folders[0].Archived
	source.Folders = append(source.Folders, PortableFolderConfiguration{Label: "Archive", Settings: source.Folders[0].Settings})
	source.SavedViews = []PortableSavedView{{Label: "River near water", Query: "water", Sort: "newest", Subject: &PortableSubjectReference{Kind: "pet", Label: "River"}}}
	if _, err = f.repo.CreateLibrary(f.ctx, f.owner, source.Collection.Name, "UTC"); err != nil {
		t.Fatal(err)
	}
	for _, policies := range []bool{true, false} {
		rows, err := f.repo.PreviewPhotoDataImportConfiguration(f.ctx, f.owner, f.library, source, policies)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, row := range rows {
			got[row.Section+"/"+row.Key] = row.Outcome
		}
		policy := "policy_change_requires_explicit_choice"
		if policies {
			policy = "will_change_detection_policy"
		}
		for k, want := range map[string]string{
			"collection/name": "destination_name_conflict", "collection/timezone": "will_update",
			"folder/Camera": "will_overwrite_settings_or_archive_state", "folder/Archive": "will_create",
			"saved_view/River near water":                      "will_create",
			"saved_view_subject/River near water -> pet:River": "resolved_by_configuration_subject_merge",
			"detection_policy/face":                            policy, "detection_policy/pet": policy,
		} {
			if got[k] != want {
				t.Errorf("%s = %s want %s", k, got[k], want)
			}
		}
	}
	after, err := f.repo.ExportConfiguration(f.ctx, f.owner, f.library)
	if err != nil || after.Collection != original.Collection || len(after.Folders) != 1 || len(after.SavedViews) != 0 {
		t.Fatalf("preview changed collection: %+v %v", after, err)
	}
}

func TestPortableEvidenceKeepsOrderingAndOwnerBoundary(t *testing.T) {
	f := newGalleryFixture(t)
	photo := f.upload("frame.png", solid(t, 44), 201, nil)
	path, batch := startPackage(t, f, photo, 2, "preserve")
	first := transferRecords(t, photo)[6]
	first.RecordSequence = 1
	second := first
	second.RecordSequence = 2
	second.Payload = []byte(strings.NewReplacer("Water", "Dusk", "water", "dusk").Replace(string(first.Payload)))
	batch.Records = []PhotoDataImportRecordInput{first, second}
	f.call("POST", path+"/records", packageJSON(t, batch), 200, nil)
	for _, limit := range []int{1, 2} {
		rows, more, err := f.repo.ListImportedTagEvidence(f.ctx, f.owner, f.library, photo.ID, limit)
		if err != nil || len(rows) != limit || more != (limit == 1) || rows[0].Label != "Dusk" || rows[0].CreatedAt.IsZero() {
			t.Fatalf("tag page %+v more=%t err=%v", rows, more, err)
		}
	}
	if _, _, err := f.repo.ListImportedTagEvidence(f.ctx, "other", f.library, photo.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong owner read tag observations: %v", err)
	}
	if _, _, err := f.repo.ListImportedAssetStateEvidence(f.ctx, "other", f.library, photo.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong owner read metadata: %v", err)
	}
	if _, _, err := f.repo.ListImportedRegionEvidence(f.ctx, f.owner, f.library, photo.ID, "unknown", 1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("accepted invalid region: %v", err)
	}
	if _, _, err := f.repo.ListImportedCategoryEvidence(f.ctx, f.owner, f.library, photo.ID, 101); !errors.Is(err, ErrInvalid) {
		t.Fatalf("accepted excessive page: %v", err)
	}
}
