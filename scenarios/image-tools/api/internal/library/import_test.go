package library

import (
	"database/sql"
	"errors"
	"testing"
)

// A post-commit read on another connection can race a close, deletion or
// storage error. A successful acknowledgement has to describe this write.
func TestImportRepliesFromWriteSnapshot(t *testing.T) {
	f := newGalleryFixture(t)
	broken, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	broken.Close()
	r := NewSQLRepository(f.db, broken)
	a, duplicate, err := r.ImportAsset(f.ctx, f.owner, testAsset(f.library, f.folder, "trip/a.jpg", "original"))
	if err != nil || a.LocationCount != 1 || duplicate {
		t.Fatalf("write receipt missing: id=%q duplicate=%v err=%v", a.ID, duplicate, err)
	}
}

func TestImportRetryCannotReplaceManifestBytes(t *testing.T) {
	f := newGalleryFixture(t)
	first := testAsset(f.library, f.folder, "trip/a.jpg", "original")
	changed := testAsset(f.library, f.folder, "trip/a.jpg", "replaced")
	run := runningUpload(t, f, ImportCandidate{RelativePath: first.RelativePath, SizeBytes: first.SizeBytes, SourceModifiedAt: first.SourceModifiedAt})
	first.ImportRunID, first.ImportRunToken = run.ID, run.LeaseToken
	changed.ImportRunID, changed.ImportRunToken = run.ID, run.LeaseToken
	a, duplicate, err := f.repo.ImportAsset(f.ctx, f.owner, first)
	if err != nil || duplicate {
		t.Fatal(err)
	}
	if _, _, err = f.repo.ImportAsset(f.ctx, f.owner, changed); !errors.Is(err, ErrInvalid) {
		t.Errorf("same length, different bytes accepted: %v", err)
	}
	replay, duplicate, err := f.repo.ImportAsset(f.ctx, f.owner, first)
	if err != nil || !duplicate || a.ID != replay.ID {
		t.Fatalf("replay did not return original: %v", err)
	}
	var id, outcome string
	if err = f.db.QueryRow("SELECT asset_id,outcome_code FROM photo_ingest_item WHERE run_id=?", run.ID).Scan(&id, &outcome); err != nil || id != a.ID || outcome != "" {
		t.Errorf("lost original checkpoint %q %q %v", id, outcome, err)
	}
	f.list("", 1)
}

func TestInvalidUploadRetryKeepsPriorRepairRecord(t *testing.T) {
	f := newGalleryFixture(t)
	raw := solid(t, 7)
	const path = "a.png"
	run := runningUpload(t, f, ImportCandidate{RelativePath: path, SizeBytes: int64(len(raw))})
	if err := f.repo.UpdateImportRunItem(f.ctx, f.owner, f.library, run.ID, run.LeaseToken, path, "failed", "read error"); err != nil {
		t.Fatal(err)
	}
	f.upload(path, raw, 400, map[string]string{"import_run_id": run.ID, "lease_token": run.LeaseToken, "source_modified_at": "invalid date"})
	items, _, err := f.repo.ListImportRunItems(f.ctx, f.owner, f.library, run.ID, 1, "")
	if err != nil || len(items) != 1 || items[0].State != "failed" || items[0].Error != "read error" {
		t.Fatalf("lost repair record: %v %v", items, err)
	}
	f.list("", 0)
}
