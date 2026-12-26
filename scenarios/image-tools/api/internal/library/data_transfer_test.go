package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func packageJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const packageTime = "2026-12-01T08:10:00Z"

func transferRecords(t *testing.T, photo Asset) []PhotoDataImportRecordInput {
	t.Helper()
	rows := []struct{ kind, body string }{
		{"album", `{"label":"Lagoon","normalized_label":"lagoon","added_at":"2026-12-01T08:10:00Z"}`},
		{"subject", `{"kind":"pet","label":"River","normalized_label":"river","assigned_at":"2026-12-01T08:10:00Z"}`},
		{"review", `{"rating":4,"favorite":true,"review_state":"keep","note":"from source","updated_at":""}`},
		{"category_override", `{"override_set":true,"categories":["nature"],"updated_at":""}`},
		{"location", `{"folder_label":"Camera","folder_archived":false,"relative_path":"holiday/1.png","source_modified_at":"","imported_at":"2026-12-01T08:10:00Z"}`},
		{"tag", `{"label":"Summer","normalized_label":"summer","assignment_source":"user","confidence":1,"model_id":"","review_state":"accepted","created_at":"2026-12-01T08:10:00Z","removed_at":null}`},
		{"tag", `{"label":"Water","normalized_label":"water","assignment_source":"model","confidence":0.5,"model_id":"fixture","review_state":"suggested","created_at":"2026-12-01T08:10:00Z","removed_at":null}`},
		{"category_suggestion", `{"category":"nature","confidence":0.77,"evidence_labels":["lake"],"model_id":"local","model_version":"v1","review_state":"suggested","created_at":"2026-12-01T08:10:00Z"}`},
		{"face_region", `{"index":0,"x":0.1,"y":0.2,"width":0.2,"height":0.3,"confidence":0.5,"detector_id":"fixture","detector_revision":"v1","created_at":"","subject_kind":"","subject_label":"","subject_normalized_label":""}`},
		{"pet_region", `{"index":0,"x":0.1,"y":0.2,"width":0.2,"height":0.3,"label":"dog","confidence":null,"model_id":"fixture","model_version":"v1","created_at":"","subject_kind":"pet","subject_label":"River","subject_normalized_label":"river"}`},
		{"asset_state_evidence", `{"media_kind":"image","media_type":"image/png","format":"png","width":16,"height":12,"orientation":1,"metadata":{},"capture_time_utc":"","imported_at":"2026-12-01T08:10:00Z","lifecycle_state":"trash"}`},
	}
	var records []PhotoDataImportRecordInput
	for i, row := range rows {
		records = append(records, PhotoDataImportRecordInput{RecordSequence: i + 1, AssetKey: "sha256:" + photo.SHA256, Kind: row.kind, Payload: json.RawMessage(row.body)})
	}
	return records
}

func startPackage(t *testing.T, f *galleryFixture, photo Asset, count int, policy string) (string, PhotoDataImportRecordBatch) {
	t.Helper()
	fingerprint := strings.Repeat("c", 64)
	req := PhotoDataImportRunCreateRequest{FormatVersion: 2, PackageFingerprint: fingerprint, DestinationFolderID: f.folder, ExpectedAssetCount: 1, ExpectedRecordCount: count, ReviewConflictPolicy: policy, OverrideConflictPolicy: policy, FolderMappings: []PhotoDataImportFolderMapping{{"Camera", f.folder}}}
	var lease PhotoDataImportRunLease
	f.call("POST", "/data-import-runs", packageJSON(t, req), 201, &lease)
	path := "/data-import-runs/" + lease.Run.ID
	manifest := PhotoDataImportAssetManifestBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: fingerprint, Items: []PhotoDataImportAssetManifestInput{{1, "sha256:" + photo.SHA256, photo.SHA256, photo.SizeBytes, photo.Format, false}}}
	f.call("POST", path+"/assets", packageJSON(t, manifest), 200, nil)
	f.call("POST", path+"/assets", packageJSON(t, manifest), 200, nil)
	f.call("POST", path+"/assets/1/link", packageJSON(t, PhotoDataImportAssetLinkRequest{lease.LeaseToken, fingerprint}), 200, nil)
	return path, PhotoDataImportRecordBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: fingerprint}
}

func TestPortableRecordComparison(t *testing.T) {
	f := newGalleryFixture(t)
	photo := f.upload("a.png", solid(t, 29), 201, nil)
	records := transferRecords(t, photo)
	records = append(records, PhotoDataImportRecordInput{RecordSequence: 12, AssetKey: records[0].AssetKey, Kind: "review", Payload: json.RawMessage(`{"rating":7,"favorite":true,"review_state":"keep","note":"","updated_at":""}`)})
	records = append(records, PhotoDataImportRecordInput{RecordSequence: 13, AssetKey: records[0].AssetKey, Kind: "future", Payload: json.RawMessage(`{}`)})
	var preview struct {
		Relationships []struct {
			Outcome string
			Failure string `json:"failure_code"`
		}
	}
	f.call("POST", "/data-import-preview", packageJSON(t, map[string]any{"records": records, "folder_mappings": []PhotoDataImportFolderMapping{{"Camera", f.folder}}}), 200, &preview)
	if len(preview.Relationships) != len(records) || preview.Relationships[11].Outcome != "invalid_record" || preview.Relationships[12].Outcome != "unsupported_kind" {
		t.Fatalf("preview results: %+v", preview)
	}
	assertPackageCounts(t, f, map[string]int{"photo_asset_review": 0, "photo_asset_subject": 0, "photo_imported_region_evidence": 0})
	path, batch := startPackage(t, f, photo, len(records), "preserve")
	batch.Records = records
	var response, replay struct{ Results []PhotoDataImportRecordResult }
	f.call("POST", path+"/records", packageJSON(t, batch), 200, &response)
	f.call("POST", path+"/records", packageJSON(t, batch), 200, &replay)
	if !reflect.DeepEqual(response, replay) || len(response.Results) != len(records) {
		t.Fatal("replay lost prior outcomes")
	}
	for i, result := range response.Results {
		want := "applied"
		if i >= 11 {
			want = preview.Relationships[i].Outcome
		}
		if result.Outcome != want {
			t.Errorf("%s: %s, expected %s (%s)", result.Kind, result.Outcome, want, result.FailureCode)
		}
	}
	batch.Records[0].Payload = json.RawMessage(`{"label":"Other","normalized_label":"other","added_at":""}`)
	f.call("POST", path+"/records", packageJSON(t, batch), 400, nil)
	f.call("GET", path+"/records?limit=2&after_sequence=1", "", 200, nil)
	f.call("GET", path+"/assets", "", 200, nil)
	f.call("POST", path+"/finish", packageJSON(t, map[string]string{"lease_token": batch.LeaseToken}), 204, nil)
	assertPackageCounts(t, f, map[string]int{"photo_asset_review": 1, "photo_album_asset": 1, "photo_asset_subject": 1, "photo_asset_tag": 1, "photo_asset_category_override": 1, "photo_imported_region_evidence": 2, "photo_imported_category_evidence": 1, "photo_imported_tag_evidence": 1, "photo_imported_asset_state_evidence": 1, "photo_face_detection": 0, "photo_pet_detection": 0})
	categories, more, err := f.repo.ListImportedCategoryEvidence(f.ctx, f.owner, f.library, photo.ID, 10)
	if err != nil || more || len(categories) != 1 || categories[0].EvidenceStatus != "unverified_source" {
		t.Fatalf("imported category evidence %+v %v", categories, err)
	}
	tags, more, err := f.repo.ListImportedTagEvidence(f.ctx, f.owner, f.library, photo.ID, 10)
	if err != nil || more || len(tags) != 1 || tags[0].EvidenceStatus != "unverified_source" {
		t.Fatalf("imported tag evidence %+v %v", tags, err)
	}
	for _, kind := range []string{"face", "pet"} {
		regions, more, err := f.repo.ListImportedRegionEvidence(f.ctx, f.owner, f.library, photo.ID, kind, 10)
		if err != nil || more || len(regions) != 1 || regions[0].EvidenceStatus != "unverified_source" {
			t.Fatalf("imported %s evidence %+v %v", kind, regions, err)
		}
		if _, _, err := f.repo.ListImportedRegionEvidence(f.ctx, "other", f.library, photo.ID, kind, 10); !errors.Is(err, ErrNotFound) {
			t.Fatalf("region accessible to other owner: %v", err)
		}
	}
	states, more, err := f.repo.ListImportedAssetStateEvidence(f.ctx, f.owner, f.library, photo.ID, 10)
	if err != nil || more || len(states) != 1 || states[0].EvidenceStatus != "unverified_source" {
		t.Fatalf("source state evidence %+v %v", states, err)
	}
	snapshot, err := f.repo.CreatePhotoDataExport(f.ctx, f.owner, f.library)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := f.repo.ListPhotoDataExportRecords(f.ctx, f.owner, f.library, snapshot.ID, 200, "")
	if err != nil {
		t.Fatal(err)
	}
	origins := 0
	for i, record := range again {
		p := parseRecord(PhotoDataImportRecordInput{RecordSequence: i + 1, AssetKey: record.AssetKey, Kind: record.Kind, Payload: record.Payload})
		if p.failure != "" || p.value == nil {
			t.Fatalf("snapshot cannot re-enter the transfer decoder: %s %s (%s)", record.Kind, p.failure, record.Payload)
		}
		if p.origin != "" {
			origins++
		}
	}
	if origins != 5 {
		t.Fatalf("expected five retained evidence origins, got %d", origins)
	}

}

func assertPackageCounts(t *testing.T, f *galleryFixture, counts map[string]int) {
	t.Helper()
	for name, want := range counts {
		var n int
		if err := f.db.QueryRow("SELECT count(*) FROM "+name+" WHERE library_id=?", f.library).Scan(&n); err != nil || n != want {
			t.Errorf("%s = %d want %d err=%v", name, n, want, err)
		}
	}
}

func TestPortableConflictPolicyAndOwners(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("a.png", solid(t, 51), 201, nil)
	f.call("PUT", "/assets/"+a.ID+"/review", `{"favorite":false,"rating":2,"review_state":"keep","note":"local"}`, 200, nil)
	f.call("PUT", "/assets/"+a.ID+"/categories/override", `{"categories":["people"]}`, 200, nil)
	rows := transferRecords(t, a)[2:4]
	rows[0].RecordSequence, rows[1].RecordSequence = 1, 2
	for i, policy := range []string{"preserve", "replace", "preserve"} {
		path, batch := startPackage(t, f, a, 2, policy)
		batch.Records = rows
		id := strings.TrimPrefix(path, "/data-import-runs/")
		if _, err := f.repo.GetPhotoDataImportRun(f.ctx, "someone-else", f.library, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("other owner got run %v", err)
		}
		if _, err := f.repo.ApplyPhotoDataImportRecords(f.ctx, "someone-else", f.library, id, batch); err == nil {
			t.Fatal("other owner accepted")
		}
		var response struct{ Results []PhotoDataImportRecordResult }
		f.call("POST", path+"/records", packageJSON(t, batch), 200, &response)
		want := []string{"destination_conflict", "applied", "already_applied"}[i]
		if len(response.Results) != 2 || response.Results[0].Outcome != want || response.Results[1].Outcome != want {
			t.Fatalf("%s expected %s: %+v", policy, want, response)
		}
		f.call("POST", path+"/finish", fmt.Sprintf(`{"lease_token":%q}`, batch.LeaseToken), 204, nil)
	}
}

func TestPortableRunFencingAndAtomicBatches(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("one.png", solid(t, 49), 201, nil)
	req := PhotoDataImportRunCreateRequest{RunID: "18c0dab9-3575-47af-b76a-23813defbbd1", FormatVersion: 2, PackageFingerprint: strings.Repeat("e", 64), DestinationFolderID: f.folder, ExpectedAssetCount: 1, ExpectedRecordCount: 1, ReviewConflictPolicy: "preserve", OverrideConflictPolicy: "replace", FolderMappings: []PhotoDataImportFolderMapping{{"Camera", f.folder}}}
	const base = "/data-import-runs"
	path := base + "/" + req.RunID
	input := packageJSON(t, req)
	f.call("POST", base, input+"{}", 400, nil)
	f.call("POST", base, "{\"unexpected\":1}", 400, nil)
	var lease, again PhotoDataImportRunLease
	f.call("POST", base, input, 201, &lease)
	f.call("POST", base, input, 201, &again)
	if !reflect.DeepEqual(lease, again) {
		t.Fatalf("idempotency differed %v %v", lease, again)
	}
	if _, err := f.repo.CreatePhotoDataImportRun(f.ctx, "other", f.library, req); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another owner created run: %v", err)
	}
	req.FolderMappings[0].SourceFolderLabel = "Changed"
	f.call("POST", base, packageJSON(t, req), 400, nil)
	f.call("POST", path+"/resume", "", 409, nil)
	f.call("POST", path+"/finish", packageJSON(t, ImportRunLeaseRequest{LeaseToken: lease.LeaseToken}), 400, nil)
	f.call("GET", path+"/records?after_sequence=bad", "", 400, nil)
	f.call("GET", path+"/assets?limit=201", "", 400, nil)
	f.call("POST", path+"/assets/abc/link", "{}", 400, nil)
	f.call("PUT", path+"/assets", "{}", 405, nil)
	record := PhotoDataImportAssetManifestInput{1, "sha256:" + a.SHA256, a.SHA256, a.SizeBytes, a.Format, false}
	second := PhotoDataImportAssetManifestInput{2, "sha256:" + strings.Repeat("a", 64), strings.Repeat("a", 64), 42, "png", false}
	batch := PhotoDataImportAssetManifestBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: req.PackageFingerprint, Items: []PhotoDataImportAssetManifestInput{record, second}}
	f.call("POST", path+"/assets", packageJSON(t, batch), 400, nil)
	assertPackageCounts(t, f, map[string]int{"photo_data_import_asset": 0})
	batch.Items = batch.Items[:1]
	f.call("POST", path+"/assets", packageJSON(t, batch), 200, nil)
	if _, err := f.db.Exec("UPDATE photo_data_import_run SET lease_expires_at=? WHERE id=?", packageTime, req.RunID); err != nil {
		t.Fatal(err)
	}
	f.call("POST", path+"/resume", "", 200, &again)
	if lease.LeaseToken == again.LeaseToken {
		t.Fatal("resume reused fencing token")
	}
	f.call("POST", path+"/assets", packageJSON(t, batch), 409, nil)
	batch.LeaseToken = again.LeaseToken
	batch.Items[0].SizeBytes++
	f.call("POST", path+"/assets", packageJSON(t, batch), 400, nil)
	batch.Items[0] = record
	f.call("POST", path+"/assets", packageJSON(t, batch), 200, nil)
	f.call("POST", path+"/finish", packageJSON(t, ImportRunLeaseRequest{LeaseToken: again.LeaseToken}), 400, nil)
	f.call("POST", path+"/cancel", "", 200, nil)
	f.call("POST", path+"/cancel", "", 200, nil)
	f.call("POST", path+"/assets", packageJSON(t, batch), 409, nil)
	f.call("POST", path+"/resume", "", 409, nil)
	req.RunID = ""
	f.call("POST", base, packageJSON(t, req), 201, nil)
	var page struct {
		Runs []PhotoDataImportRun
		Next string `json:"next_cursor"`
	}
	f.call("GET", base+"?limit=1", "", 200, &page)
	if page.Next == "" || len(page.Runs) != 1 {
		t.Fatalf("first page %+v", page)
	}
	f.call("GET", base+"?cursor="+page.Next, "", 200, &page)
	if page.Next != "" || len(page.Runs) != 1 || page.Runs[0].Status != "cancelled" || page.Runs[0].ProcessedAssetCount != 1 {
		t.Fatalf("second page %+v", page)
	}
	f.call("GET", base+"?cursor=bad", "", 400, nil)
}

func TestPortableExportInventoryIsolation(t *testing.T) {
	f := newGalleryFixture(t)
	raw := solid(t, 21)
	a := f.upload("first.png", raw, 201, nil)
	f.upload("second.png", solid(t, 22), 201, nil)
	const base = "/data-exports"
	var one, two struct{ Run PhotoDataExportRun }
	f.call("POST", base, "", 201, &one)
	newer := f.upload("third.png", solid(t, 23), 201, nil)
	f.call("POST", base, "", 201, &two)
	id := one.Run.ID
	path := base + "/" + id
	if one.Run.Total != 2 || two.Run.Total != 3 {
		t.Fatalf("wrong snapshot counts %+v %+v", one, two)
	}
	if _, err := f.repo.GetPhotoDataExport(f.ctx, "other", f.library, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner get %v", err)
	}
	if _, err := f.repo.GetPhotoDataExportItem(f.ctx, "other", f.library, id, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner item %v", err)
	}
	if err := f.repo.DeletePhotoDataExport(f.ctx, "other", f.library, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner delete %v", err)
	}
	var page struct {
		Runs    []PhotoDataExportRun
		Next    string `json:"next_cursor"`
		Items   []PhotoDataExportItem
		Records []PhotoDataExportRecord
	}
	f.call("GET", base+"?limit=1", "", 200, &page)
	if page.Next == "" || len(page.Runs) != 1 {
		t.Fatal("missing run cursor")
	}
	f.call("GET", base+"?cursor="+page.Next, "", 200, &page)
	if page.Next != "" || page.Runs[0].ID != id {
		t.Fatal("wrong run page")
	}
	f.call("GET", path+"/configuration", "", 200, nil)
	f.call("GET", path+"/items?limit=1", "", 200, &page)
	if page.Next == "" || len(page.Items) != 1 {
		t.Fatal("missing item cursor")
	}
	first := page.Items[0].AssetID
	f.call("GET", base+"/"+two.Run.ID+"/items?cursor="+page.Next, "", 400, nil)
	f.call("GET", path+"/items?cursor="+page.Next, "", 200, &page)
	if page.Next != "" || len(page.Items) != 1 || page.Items[0].AssetID == first {
		t.Fatal("wrong item page")
	}
	f.call("GET", path+"/records?limit=1", "", 200, &page)
	if page.Next == "" || len(page.Records) != 1 {
		t.Fatal("missing record cursor")
	}
	f.call("GET", path+"/records?cursor="+page.Next, "", 200, &page)
	if len(page.Records)+1 != one.Run.RecordCount {
		t.Fatal("lost records")
	}
	f.call("GET", path+"/items/"+newer.ID+"/original", "", 404, nil)
	if response := f.call("GET", path+"/items/"+a.ID+"/original", "", 200, nil); response.Body.String() != string(raw) || response.Header().Get("Digest") == "" {
		t.Fatal("original body or digest changed")
	}
	f.call("DELETE", path, "", 200, nil)
	f.call("GET", path, "", 404, nil)
	f.call("GET", base+"/"+two.Run.ID, "", 200, nil)
	f.call("GET", "/assets/"+a.ID, "", 200, nil)
}

func TestPortableTrashedOriginalIsConflictInPreviewAndApply(t *testing.T) {
	f := newGalleryFixture(t)
	photo := f.upload("duplicate.png", solid(t, 88), 201, nil)
	f.call("POST", "/assets/"+photo.ID+"/trash", "", 200, nil)
	key := "sha256:" + photo.SHA256
	item := PhotoDataImportPreviewItem{AssetKey: key, SHA256: photo.SHA256, SizeBytes: photo.SizeBytes, LocalStatus: "verified"}
	results, err := f.repo.PreviewPhotoDataImport(f.ctx, f.owner, f.library, []PhotoDataImportPreviewItem{item})
	if err != nil || len(results) != 1 || results[0].Outcome != "destination_conflict" {
		t.Errorf("preview of trashed destination: %+v err=%v", results, err)
	}
	req := PhotoDataImportRunCreateRequest{FormatVersion: 2, PackageFingerprint: strings.Repeat("d", 64), DestinationFolderID: f.folder, ExpectedAssetCount: 1, ReviewConflictPolicy: "preserve", OverrideConflictPolicy: "preserve"}
	lease, err := f.repo.CreatePhotoDataImportRun(f.ctx, f.owner, f.library, req)
	if err != nil {
		t.Fatal(err)
	}
	batch := PhotoDataImportAssetManifestBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: req.PackageFingerprint, Items: []PhotoDataImportAssetManifestInput{{1, key, photo.SHA256, photo.SizeBytes, photo.Format, false}}}
	checked, err := f.repo.RegisterPhotoDataImportAssets(f.ctx, f.owner, f.library, lease.Run.ID, batch)
	if err != nil || len(checked) != 1 || checked[0].State != "destination_conflict" || checked[0].OutcomeCode != "destination_trashed" {
		t.Fatalf("registration %+v %v", checked, err)
	}
	_, err = f.repo.LinkExistingPhotoDataImportAsset(f.ctx, f.owner, f.library, lease.Run.ID, 1, PhotoDataImportAssetLinkRequest{lease.LeaseToken, req.PackageFingerprint})
	if !errors.Is(err, ErrInvalid) {
		t.Fatal("trashed destination linked")
	}
}

func TestPortableUpgradePreservesImageCheckpointsAndAcceptsVideo(t *testing.T) {
	f := newGalleryFixture(t)
	// Recreate the pre-video table while it is empty, then start a durable import.
	var ddl string
	if err := f.db.QueryRow("SELECT sql FROM sqlite_master WHERE name='photo_data_import_asset'").Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	legacy := strings.Replace(ddl, ", 'mp4', 'mov', 'webm'", "", 1)
	if _, err := f.db.Exec("DROP TABLE photo_data_import_asset;" + legacy); err != nil {
		t.Fatal(err)
	}
	req := PhotoDataImportRunCreateRequest{FormatVersion: 2, PackageFingerprint: strings.Repeat("e", 64), DestinationFolderID: f.folder, ExpectedAssetCount: 4, ReviewConflictPolicy: "preserve", OverrideConflictPolicy: "preserve"}
	lease, err := f.repo.CreatePhotoDataImportRun(f.ctx, f.owner, f.library, req)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := func(seq int, format string) PhotoDataImportAsset {
		t.Helper()
		hash := digestOf([]byte(format))
		batch := PhotoDataImportAssetManifestBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: req.PackageFingerprint, Items: []PhotoDataImportAssetManifestInput{{seq, "sha256:" + hash, hash, 1024, format, false}}}
		result, err := f.repo.RegisterPhotoDataImportAssets(f.ctx, f.owner, f.library, lease.Run.ID, batch)
		if err != nil || len(result) != 1 || result[0].State != "pending" {
			t.Fatalf("register %s checkpoint: %v %+v", format, err, result)
		}
		return result[0]
	}
	original := checkpoint(1, "png")
	for range 2 {
		if err := Upgrade(f.ctx, f.db); err != nil {
			t.Fatal(err)
		}
		if saved := checkpoint(1, "png"); saved != original {
			t.Fatalf("checkpoint changed: %+v %+v", original, saved)
		}
	}
	for i, format := range []string{"mp4", "mov", "webm"} {
		checkpoint(i+2, format)
	}
	var broken int
	if err := f.db.QueryRow("SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil || broken != 0 {
		t.Fatalf("upgrade broke %d relationships: %v", broken, err)
	}
}

func TestPortableProtectsOldInventoriesAndExistingOriginals(t *testing.T) {
	f := newGalleryFixture(t)
	photo := f.upload("owner.png", solid(t, 51), 201, nil)
	f.call("PUT", "/assets/"+photo.ID+"/private", packageJSON(t, map[string]bool{"private": true}), 200, nil)
	snapshot, err := f.repo.CreatePhotoDataExport(f.ctx, f.owner, f.library)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec("ALTER TABLE photo_data_import_asset DROP COLUMN private; ALTER TABLE photo_data_export_item DROP COLUMN private;"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = Upgrade(f.ctx, f.db); err != nil {
			t.Fatal(err)
		}
	}
	f.call("PUT", "/assets/"+photo.ID+"/private", packageJSON(t, map[string]bool{"private": false}), 200, nil)
	item, err := f.repo.GetPhotoDataExportItem(f.ctx, f.owner, f.library, snapshot.ID, photo.ID)
	if err != nil || !item.Private {
		t.Fatalf("upgraded inventory missing Private: %v %+v", err, item)
	}
	for _, restrict := range []bool{true, false} {
		req := PhotoDataImportRunCreateRequest{FormatVersion: 2, PackageFingerprint: strings.Repeat("b", 64), DestinationFolderID: f.folder, ExpectedAssetCount: 1, ReviewConflictPolicy: "preserve", OverrideConflictPolicy: "preserve"}
		lease, err := f.repo.CreatePhotoDataImportRun(f.ctx, f.owner, f.library, req)
		if err != nil {
			t.Fatal(err)
		}
		batch := PhotoDataImportAssetManifestBatch{LeaseToken: lease.LeaseToken, PackageFingerprint: req.PackageFingerprint, Items: []PhotoDataImportAssetManifestInput{{1, "sha256:" + photo.SHA256, photo.SHA256, photo.SizeBytes, photo.Format, restrict}}}
		if _, err = f.repo.RegisterPhotoDataImportAssets(f.ctx, f.owner, f.library, lease.Run.ID, batch); err != nil {
			t.Fatal(err)
		}
		if actual, err := f.repo.GetAsset(f.ctx, f.owner, f.library, photo.ID); err != nil || !actual.Private {
			t.Fatalf("private=%v, package private=%v: %v", actual.Private, restrict, err)
		}
		batch.Items[0].Private = !restrict
		if _, err = f.repo.RegisterPhotoDataImportAssets(f.ctx, f.owner, f.library, lease.Run.ID, batch); !errors.Is(err, ErrInvalid) {
			t.Fatalf("accepted changed restriction on retry: %v", err)
		}
	}
}

func TestPortableCategoryLabelLimitMatchesCatalog(t *testing.T) {
	row := transferRecords(t, Asset{SHA256: strings.Repeat("a", 64)})[7]
	var payload map[string]any
	if err := json.Unmarshal(row.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{100, 101} {
		labels := make([]string, n)
		for i := range labels {
			labels[i] = fmt.Sprint("Label ", i)
		}
		payload["evidence_labels"] = labels
		row.Payload = json.RawMessage(packageJSON(t, payload))
		if got := parseRecord(row); (got.failure == "") != (n == 100) {
			t.Errorf("catalog using %d labels gave %q", n, got.failure)
		}
	}
}
