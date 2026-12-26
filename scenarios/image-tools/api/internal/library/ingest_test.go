package library

import (
	"errors"
	"testing"
)

func TestGalleryFolderManifestWithReconciliationAndUpload(t *testing.T) {
	f := newGalleryFixture(t)
	ctx, repo, owner, lib := f.ctx, f.repo, f.owner, f.library
	raw := solid(t, 3)
	upload, err := repo.CreateImportRun(ctx, owner, lib, f.folder)
	if err != nil {
		t.Fatal(err)
	}
	candidate := ImportCandidate{RelativePath: "day.png", SizeBytes: int64(len(raw)), SHA256: digestOf(raw)}
	if err = repo.AppendImportRunCandidates(ctx, owner, lib, upload.ID, upload.LeaseToken, []ImportCandidate{candidate}); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.StartImportRun(ctx, owner, lib, upload.ID, upload.LeaseToken); err != nil {
		t.Fatal(err)
	}
	f.upload(candidate.RelativePath, raw, 201, map[string]string{"import_run_id": upload.ID, "lease_token": upload.LeaseToken})
	if err = repo.FinishImportRun(ctx, owner, lib, upload.ID, upload.LeaseToken, "completed"); err != nil {
		t.Fatal(err)
	}
	completed, err := repo.GetImportRun(ctx, owner, lib, upload.ID)
	if err != nil || completed.Imported != 1 {
		t.Fatal(completed, err)
	}
	old, err := repo.StartFolderReconciliation(ctx, owner, lib, f.folder, 1)
	if err != nil {
		t.Fatal(err)
	}
	run, err := repo.StartFolderReconciliation(ctx, owner, lib, f.folder, 1)
	if err != nil {
		t.Fatal(err)
	}
	items := []FolderReconciliationScanItem{{RelativePath: "changed.png", Disposition: "importable", SizeBytes: candidate.SizeBytes, SHA256: candidate.SHA256}}
	if err = repo.AppendFolderReconciliationItems(ctx, owner, lib, f.folder, old.ID, old.LeaseToken, items); err == nil {
		t.Fatal("superseded scan retained its lease")
	}
	if err = repo.AppendFolderReconciliationItems(ctx, owner, lib, f.folder, run.ID, run.LeaseToken, items); err != nil {
		t.Fatal(err)
	}
	scan, err := repo.CompleteFolderReconciliation(ctx, owner, lib, f.folder, run.ID, run.LeaseToken)
	if err != nil || scan.MoveCandidateCount == 0 {
		t.Fatal(scan, err)
	}
	if _, err = repo.GetImportRun(ctx, owner, lib, run.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("scan accepted as an upload: %v", err)
	}
	if _, err = repo.ResumeImportRun(ctx, owner, lib, run.ID); err == nil {
		t.Fatal("accepted a scan as a resumable upload")
	}
	all, err := repo.ListImportRuns(ctx, owner, lib)
	if err != nil || len(all) != 1 {
		t.Fatal(len(all), err)
	}
	runs, _, err := repo.ListFolderReconciliations(ctx, owner, lib, f.folder, 10, "")
	if err != nil || len(runs) != 2 {
		t.Fatal(len(runs), err)
	}
	var n int
	if err = f.db.QueryRow("SELECT count(*) FROM photo_ingest WHERE library_id=?", lib).Scan(&n); err != nil || n != 3 {
		t.Fatalf("shared checkpoint count %d: %v", n, err)
	}
}

func TestGalleryExistingManifestsKeepTheirHandlesAfterUpgrade(t *testing.T) {
	f := newGalleryFixture(t)
	upload, err := f.repo.CreateImportRun(f.ctx, f.owner, f.library, f.folder)
	if err != nil {
		t.Fatal(err)
	}
	scan, err := f.repo.StartFolderReconciliation(f.ctx, f.owner, f.library, f.folder, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.AppendImportRunCandidates(f.ctx, f.owner, f.library, upload.ID, upload.LeaseToken, []ImportCandidate{{RelativePath: "date.jpg", SizeBytes: 22}}); err != nil {
		t.Fatal(err)
	}
	_, err = f.db.Exec(`CREATE TABLE photo_import_run AS SELECT id,library_id,source_folder_id,source_folder_label,status,settings_snapshot_json,lease_token,lease_expires_at,created_at,updated_at FROM photo_ingest WHERE kind='upload';
CREATE TABLE photo_import_run_item AS SELECT run_id,library_id,relative_path,size_bytes,source_modified_at,sha256,state,outcome_code,error_text,created_at,updated_at FROM photo_ingest_item;
CREATE TABLE photo_folder_reconciliation AS SELECT * FROM photo_ingest WHERE kind='compare';
CREATE TABLE photo_folder_reconciliation_item AS SELECT * FROM photo_ingest_item WHERE 0;
DROP TABLE photo_ingest_item;DROP TABLE photo_ingest;`)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = Upgrade(f.ctx, f.db); err != nil {
			t.Fatal(err)
		}
	}
	run, err := f.repo.GetImportRun(f.ctx, f.owner, f.library, upload.ID)
	if err != nil || run.Pending != 1 {
		t.Fatal(run, err)
	}
	if _, err = f.repo.StartImportRun(f.ctx, f.owner, f.library, upload.ID, upload.LeaseToken); err != nil {
		t.Fatalf("old upload handle invalid: %v", err)
	}
	if err = f.repo.AppendFolderReconciliationItems(f.ctx, f.owner, f.library, f.folder, scan.ID, scan.LeaseToken, []FolderReconciliationScanItem{{RelativePath: "date.jpg", SizeBytes: 22, Disposition: "importable"}}); err != nil {
		t.Fatal(err)
	}
}
