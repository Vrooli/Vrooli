package library

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func runningUpload(t *testing.T, f *galleryFixture, c ...ImportCandidate) ImportRun {
	t.Helper()
	run, err := f.repo.CreateImportRun(f.ctx, f.owner, f.library, f.folder)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.repo.AppendImportRunCandidates(f.ctx, f.owner, f.library, run.ID, run.LeaseToken, c); err != nil {
		t.Fatal(err)
	}
	if _, err = f.repo.StartImportRun(f.ctx, f.owner, f.library, run.ID, run.LeaseToken); err != nil {
		t.Fatal(err)
	}
	return run
}

func TestUploadLostResponseKeepsCommittedAssetAndCategoryRetry(t *testing.T) {
	f := newGalleryFixture(t)
	r, ctx, owner, lib := f.repo, f.ctx, f.owner, f.library
	if _, err := r.UpdateSourceFolder(ctx, owner, lib, f.folder, "Camera", FolderSettings{SuggestCategoriesOnImport: true}); err != nil {
		t.Fatal(err)
	}
	raw := solid(t, 8)
	c := ImportCandidate{RelativePath: "day.png", SizeBytes: int64(len(raw)), SHA256: digestOf(raw)}
	u := runningUpload(t, f, c)
	asset := f.upload(c.RelativePath, raw, 201, map[string]string{"import_run_id": u.ID, "lease_token": u.LeaseToken})
	// The client lost the 201 and sent a late checkpoint.
	if err := r.UpdateImportRunItem(ctx, owner, lib, u.ID, u.LeaseToken, c.RelativePath, "failed", "no response"); err != nil {
		t.Fatal(err)
	}
	items, _, err := r.ListImportRunItems(ctx, owner, lib, u.ID, 1, "")
	if err != nil || len(items) != 1 || items[0].State != "imported" || items[0].Error != "" {
		t.Fatal(items, err)
	}
	if err = r.FinishImportRun(ctx, owner, lib, u.ID, u.LeaseToken, "completed"); err != nil {
		t.Fatal(err)
	}
	retryCategory(t, f, u, c.RelativePath, asset.ID)
}

func expectCategoryRetry(t *testing.T, f *galleryFixture, id string, canRetry bool) {
	t.Helper()
	items, _, err := f.repo.ListImportRepairQueue(f.ctx, f.owner, f.library, 1, "")
	if err != nil || len(items) != 1 || items[0].Kind != "category" || items[0].CanRetry != canRetry || items[0].AssetID != id {
		t.Fatal(items, err)
	}
}

func retryCategory(t *testing.T, f *galleryFixture, u ImportRun, path, id string) {
	t.Helper()
	r, ctx, owner, lib := f.repo, f.ctx, f.owner, f.library
	expectCategoryRetry(t, f, id, true)
	if _, err := r.ClaimImportCategoryRun(ctx, "other", lib, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	claim, err := r.ClaimImportCategoryRun(ctx, owner, lib, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	expectCategoryRetry(t, f, id, false)
	updates := []ImportCategoryTaskUpdate{{RelativePath: path, State: "completed"}}
	if err := r.UpdateImportCategoryTasks(ctx, owner, lib, u.ID, u.LeaseToken, updates); !errors.Is(err, ErrLeaseConflict) {
		t.Fatal(err)
	}
	if err := r.UpdateImportCategoryTasks(ctx, owner, lib, u.ID, claim.LeaseToken, updates); err != nil {
		t.Fatal(err)
	}
	if err := r.FinishImportRun(ctx, owner, lib, u.ID, claim.LeaseToken, "completed"); err != nil {
		t.Fatal(err)
	}
	if items, _, err := r.ListImportRepairQueue(ctx, owner, lib, 10, ""); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
}

func folderPayload(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestUploadManifestReplayAndChangedReselection(t *testing.T) {
	f := newGalleryFixture(t)
	var run ImportRun
	f.call("POST", "/folders/"+f.folder+"/runs", "", 201, &run)
	url := "/runs/" + run.ID
	a := ImportCandidate{RelativePath: "a.png", SizeBytes: 16, SHA256: digestOf([]byte("a")), SourceModifiedAt: time.Now()}
	b := a
	b.RelativePath = "b.png"
	changed := a
	changed.SHA256 = digestOf([]byte("different"))
	send := func(status int, items ...ImportCandidate) {
		t.Helper()
		body := folderPayload(t, map[string]any{"lease_token": run.LeaseToken, "candidates": items})
		f.call("POST", url+"/items", body, status, nil)
	}
	send(204, a)
	send(204, a)
	send(400, b, changed)
	send(400, b, b)
	var listed ImportRun
	f.call("GET", url, "", 200, &listed)
	if listed.Total != 1 || listed.LeaseToken != "" {
		t.Fatal(listed)
	}
	send(204, b)
	check := func(status, count int, items ...ImportCandidate) {
		t.Helper()
		f.call("POST", url+"/resume-check", folderPayload(t, ImportRunResumeRequest{TotalCount: count, Candidates: items}), status, nil)
	}
	check(204, 2, a, b)
	check(400, 2, changed)
	check(400, 1, a)
	check(400, 2, a, a)
	token := folderPayload(t, map[string]string{"lease_token": run.LeaseToken})
	f.call("PATCH", url+"/lease", token, 200, nil)
	f.call("POST", url+"/start", token, 200, nil)
	f.call("POST", url+"/start", token, 409, nil)
	f.call("POST", url+"/resume", "", 409, nil)
	f.call("GET", url+"/items?cursor=invalid", "", 400, nil)
	if _, _, err := f.repo.ListImportRunItems(f.ctx, "other", f.library, run.ID, 10, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestUploadRepairQueueAndLeaseFencing(t *testing.T) {
	f := newGalleryFixture(t)
	a, b := ImportCandidate{RelativePath: "a.png", SizeBytes: 9}, ImportCandidate{RelativePath: "b.png", SizeBytes: 14}
	run := runningUpload(t, f, a, b)
	url := "/runs/" + run.ID
	patch := func(token string, state string, code int) {
		t.Helper()
		f.call("PATCH", url, folderPayload(t, map[string]string{"lease_token": token, "status": state}), code, nil)
	}
	patch(run.LeaseToken, "completed", 409)
	updates := ImportRunItemsUpdateRequest{LeaseToken: run.LeaseToken, Items: []ImportRunItemUpdate{
		{RelativePath: a.RelativePath, State: "failed", OutcomeCode: "upload_failed"},
		{RelativePath: b.RelativePath, State: "failed", OutcomeCode: "invalid_image"},
	}}
	f.call("PATCH", url+"/items", folderPayload(t, updates), 204, nil)
	patch(run.LeaseToken, "failed", 204)
	checkFailedPhotos(t, f)
	f.call("POST", url+"/resume", `{"relative_path":"b.png"}`, 404, nil)
	var lease ImportRunLease
	f.call("POST", url+"/resume", `{"relative_path":"a.png"}`, 200, &lease)
	patch(run.LeaseToken, "cancelled", 409)
	f.call("PATCH", url+"/items", folderPayload(t, updates), 409, nil)
	var summary ImportRun
	f.call("GET", url, "", 200, &summary)
	if summary.Pending != 1 || summary.Retryable != 0 || summary.Failed != 1 {
		t.Fatal(summary)
	}
	patch(lease.LeaseToken, "cancelled", 204)
}

func TestFolderRelinkChecksLocationAndRetainsBothOriginals(t *testing.T) {
	f := newGalleryFixture(t)
	owner, ctx, r, lib := f.owner, f.ctx, f.repo, f.library
	raw := solid(t, 7)
	asset := f.upload("old.png", raw, 201, nil)
	other := f.upload("occupied.png", solid(t, 11), 201, nil)
	m := RelinkSourceFolderLocationRequest{FromRelativePath: "old.png", ToRelativePath: "occupied.png", SourceModifiedAt: time.Now(), SizeBytes: int64(len(raw)), SHA256: digestOf(raw)}
	move := func(code int) {
		t.Helper()
		f.call("POST", "/folders/"+f.folder+"/relink", folderPayload(t, m), code, nil)
	}
	move(409)
	m.ToRelativePath = "new.png"
	if err := r.RelinkSourceFolderLocation(ctx, "other", lib, f.folder, m); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	m.SHA256 = other.SHA256
	move(400)
	m.SHA256 = asset.SHA256
	f.call("DELETE", "/folders/"+f.folder, "", 204, nil)
	move(404)
	f.call("POST", "/folders/"+f.folder+"/restore", "", 204, nil)
	move(204)
	for id, path := range map[string]string{asset.ID: "new.png", other.ID: "occupied.png"} {
		locations, _, err := r.ListAssetLocations(ctx, owner, lib, id, 10, "")
		if err != nil || len(locations) != 1 || locations[0].RelativePath != path {
			t.Fatal(locations, err)
		}
	}
	c := ImportCandidate{RelativePath: m.ToRelativePath, SizeBytes: m.SizeBytes, SourceModifiedAt: m.SourceModifiedAt, SHA256: m.SHA256}
	for _, digest := range []string{"", other.SHA256, asset.SHA256} {
		c.SHA256 = digest
		pending, err := r.FindUnimportedPaths(ctx, owner, lib, f.folder, []ImportCandidate{c})
		if err != nil || slices.Contains(pending, "new.png") != (digest != asset.SHA256) {
			t.Fatal(pending, err)
		}
	}
	f.list("", 2)
}

func TestFolderComparisonOnlyPairsUniqueMoves(t *testing.T) {
	f := newGalleryFixture(t)
	raw := solid(t, 12)
	f.upload("one.png", raw, 201, nil)
	f.upload("two.png", raw, 200, nil)
	f.upload("changed.png", solid(t, 2), 201, nil)
	f.upload("old.png", solid(t, 1), 201, nil)
	file := func(path string, raw []byte) FolderReconciliationScanItem {
		return FolderReconciliationScanItem{RelativePath: path, Disposition: "importable", SizeBytes: int64(len(raw)), SHA256: digestOf(raw)}
	}
	route := "/folders/" + f.folder + "/reconciliations"
	var run FolderReconciliationRun
	f.call("POST", route, `{"expected_item_count":3}`, 201, &run)
	base := route + "/" + run.ID
	send := func(code int, items ...FolderReconciliationScanItem) {
		t.Helper()
		f.call("POST", base+"/items", folderPayload(t, map[string]any{"lease_token": run.LeaseToken, "items": items}), code, nil)
	}
	token := folderPayload(t, map[string]any{"lease_token": run.LeaseToken})
	send(204, file("three.png", raw))
	send(204, file("three.png", raw))
	send(400, file("three.png", solid(t, 1)))
	f.call("POST", base+"/complete", token, 400, nil)
	send(204, file("changed.png", solid(t, 3)), file("new.png", solid(t, 1)))
	var result FolderReconciliationRun
	f.call("POST", base+"/complete", token, 200, &result)
	f.call("POST", base+"/complete", token, 200, &result)
	if result.MoveCandidateCount != 1 || result.ChangedCount != 1 || result.AddedCount != 1 || result.MissingCount != 2 {
		t.Fatal(result)
	}
	verifyComparisonPages(t, f, run.ID)
	f.call("POST", route+"/unavailable", `{"reason_code":"unavailable"}`, 201, nil)
	runs, cursor, err := f.repo.ListFolderReconciliations(f.ctx, f.owner, f.library, f.folder, 1, "")
	if err != nil || len(runs) != 1 || runs[0].MissingCount != 0 || runs[0].Status != "unavailable" || cursor == "" {
		t.Fatal(runs, cursor, err)
	}
}

func verifyComparisonPages(t *testing.T, f *galleryFixture, run string) {
	t.Helper()
	cursor := ""
	var paths []string
	for {
		rows, next, err := f.repo.ListFolderReconciliationItems(f.ctx, f.owner, f.library, f.folder, run, 1, cursor)
		if err != nil || len(rows) != 1 || len(paths) > 6 {
			t.Fatal(rows, err)
		}
		paths = append(paths, rows[0].RelativePath)
		if rows[0].RelativePath == "new.png" && rows[0].RelatedPath != "old.png" {
			t.Fatal(rows[0])
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if strings.Join(paths, ",") != "changed.png,new.png,old.png,one.png,three.png,two.png" {
		t.Fatal(paths)
	}
}

func checkFailedPhotos(t *testing.T, f *galleryFixture) {
	t.Helper()
	r, ctx, owner, lib := f.repo, f.ctx, f.owner, f.library
	first, next, err := r.ListImportRepairQueue(ctx, owner, lib, 1, "")
	if err != nil || len(first) != 1 || !first[0].CanRetry || next == "" {
		t.Fatal(first, next, err)
	}
	second, next, err := r.ListImportRepairQueue(ctx, owner, lib, 1, next)
	if err != nil || len(second) != 1 || second[0].CanRetry || next != "" {
		t.Fatal(second, next, err)
	}
}

func TestFolderUnavailableSupersedesPartialScan(t *testing.T) {
	f := newGalleryFixture(t)
	f.upload("kept.png", solid(t, 5), 201, nil)
	base := "/folders/" + f.folder + "/reconciliations"
	var scan FolderReconciliationRun
	f.call("POST", base, `{"expected_item_count":0}`, 201, &scan)
	f.call("POST", base+"/unavailable", `{"reason_code":"permission_denied"}`, 201, nil)
	token := folderPayload(t, map[string]string{"lease_token": scan.LeaseToken})
	f.call("POST", base+"/"+scan.ID+"/complete", token, 409, nil)
	var page struct{ Reconciliations []FolderReconciliationRun }
	f.call("GET", base, "", 200, &page)
	if len(page.Reconciliations) != 2 {
		t.Fatal(page)
	}
	for _, run := range page.Reconciliations {
		if run.MissingCount != 0 || run.Status == "completed" {
			t.Fatal(run)
		}
	}
	f.list("", 1)
}

func TestFolderArchiveKeepsPathsAndReservedLabel(t *testing.T) {
	f := newGalleryFixture(t)
	var second SourceFolder
	f.call("POST", "/folders", `{"label":"Trips"}`, 201, &second)
	route := "/folders/" + f.folder
	f.call("PUT", route, `{"label":"Camera","settings":{"include_patterns":["../secret"]}}`, 400, nil)
	var camera SourceFolder
	f.call("PUT", route, `{"label":"Camera","settings":{"accepted_formats":["JPG","jpeg","png"],"default_tags":["Coast","coast"]}}`, 200, &camera)
	if !slices.Equal(camera.Settings.AcceptedFormats, []string{"jpeg", "png"}) || !slices.Equal(camera.Settings.DefaultTags, []string{"Coast"}) {
		t.Fatal(camera.Settings)
	}
	raw := solid(t, 14)
	a := f.upload("a.png", raw, 201, nil)
	f.upload("b.png", raw, 200, nil)
	owner, lib, r, ctx := f.owner, f.library, f.repo, f.ctx
	f.call("DELETE", route, "", 204, nil)
	f.call("PUT", "/folders/"+second.ID, `{"label":"Camera"}`, 409, nil)
	archived, err := r.ListRemovedSourceFolders(ctx, owner, lib)
	if err != nil || len(archived) != 1 || archived[0].RemovedAt == nil {
		t.Fatal(archived, err)
	}
	locations, next, err := r.ListAssetLocations(ctx, owner, lib, a.ID, 1, "")
	if err != nil || len(locations) != 1 || !locations[0].SourceFolderRemoved || next == "" {
		t.Fatal(locations, next, err)
	}
	checkFolderLocations(t, f, a.ID, next)
	f.call("POST", route+"/restore", "", 204, nil)
}

func checkFolderLocations(t *testing.T, f *galleryFixture, asset, cursor string) {
	t.Helper()
	ctx, owner, r, lib := f.ctx, f.owner, f.repo, f.library
	page, _, err := r.ListAssetLocations(ctx, owner, lib, asset, 1, cursor)
	if err != nil || len(page) != 1 || page[0].RelativePath != "b.png" {
		t.Fatal(page, err)
	}
	var paths struct{ Locations []SourceFolderLocation }
	f.call("GET", "/folders/"+f.folder+"/locations", "", 200, &paths)
	if len(paths.Locations) != 2 {
		t.Fatal(paths)
	}
	if _, _, err := r.ListSourceFolderLocations(ctx, "other", lib, f.folder, 1, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	f.call("GET", "/folders/"+f.folder+"/locations?limit=-1", "", 400, nil)
}
