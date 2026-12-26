package library

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image-tools/internal/jobs"
	"image-tools/internal/steps"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newLibraryRepository(t *testing.T) (*SQLRepository, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(jobs.Schema() + steps.Schema()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(context.Background(), Schema()); err != nil {
		t.Fatalf("apply library schema: %v", err)
	}
	if _, err := db.ExecContext(context.Background(), Schema()); err != nil {
		t.Fatalf("reapply library schema: %v", err)
	}
	return NewSQLRepository(db), db
}

func TestPhotoLibraryImportDeduplicatesAndPagesAssets(t *testing.T) {
	ctx := context.Background()
	repo, _ := newLibraryRepository(t)
	lib, err := repo.CreateLibrary(ctx, "owner-a", "Family photos", "America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := repo.CreateSourceFolder(ctx, "owner-a", lib.ID, "Camera roll", FolderSettings{Recursive: true, PreserveHierarchy: true})
	if err != nil {
		t.Fatal(err)
	}

	first, deduplicated, err := repo.ImportAsset(ctx, "owner-a", testAsset(lib.ID, folder.ID, "2026/trip/a.jpg", "same bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if deduplicated || first.LocationCount != 1 || first.RelativePath != "2026/trip/a.jpg" {
		t.Fatalf("first import = %+v, deduplicated=%v", first, deduplicated)
	}
	secondPath := testAsset(lib.ID, folder.ID, `2026\trip\copy.jpg`, "same bytes")
	second, deduplicated, err := repo.ImportAsset(ctx, "owner-a", secondPath)
	if err != nil {
		t.Fatal(err)
	}
	if !deduplicated || second.ID != first.ID || second.LocationCount != 2 || second.RelativePath != "2026/trip/copy.jpg" {
		t.Fatalf("duplicate import = %+v, deduplicated=%v", second, deduplicated)
	}

	third, deduplicated, err := repo.ImportAsset(ctx, "owner-a", testAsset(lib.ID, folder.ID, "2026/trip/b.jpg", "different bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if deduplicated || third.ID == first.ID {
		t.Fatalf("different content reused an asset: first=%+v third=%+v deduplicated=%v", first, third, deduplicated)
	}

	page1, cursor, err := repo.ListAssets(ctx, "owner-a", lib.ID, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page1) != 1 || cursor == "" {
		t.Fatalf("first page = %+v, cursor=%q", page1, cursor)
	}
	page2, next, err := repo.ListAssets(ctx, "owner-a", lib.ID, 1, cursor)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 1 || page2[0].ID == page1[0].ID || next != "" {
		t.Fatalf("second page = %+v, next=%q", page2, next)
	}
	if _, _, err := repo.ListAssets(ctx, "owner-a", lib.ID, 1, "invalid"); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("invalid cursor error = %v", err)
	}
}

func TestPhotoLibraryOwnerIsolationAndPathReplacement(t *testing.T) {
	ctx := context.Background()
	repo, _ := newLibraryRepository(t)
	libA, err := repo.CreateLibrary(ctx, "owner-a", "Private", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateSourceFolder(ctx, "owner-b", libA.ID, "stolen", FolderSettings{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign folder create error = %v", err)
	}
	folder, err := repo.CreateSourceFolder(ctx, "owner-a", libA.ID, "Local selection", FolderSettings{})
	if err != nil {
		t.Fatal(err)
	}
	oldAsset, _, err := repo.ImportAsset(ctx, "owner-a", testAsset(libA.ID, folder.ID, "photo.jpg", "old contents"))
	if err != nil {
		t.Fatal(err)
	}
	newAsset, _, err := repo.ImportAsset(ctx, "owner-a", testAsset(libA.ID, folder.ID, "photo.jpg", "new contents"))
	if err != nil {
		t.Fatal(err)
	}
	if oldAsset.ID == newAsset.ID {
		t.Fatal("reimporting changed bytes mutated the original asset identity")
	}
	if _, err := repo.GetLibrary(ctx, "owner-b", libA.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign library read error = %v", err)
	}
	foreignAssets, _, err := repo.ListAssets(ctx, "owner-b", libA.ID, 10, "")
	if err != nil || len(foreignAssets) != 0 {
		t.Fatalf("foreign asset list = %+v, %v", foreignAssets, err)
	}
	if _, _, err := repo.ImportAsset(ctx, "owner-b", testAsset(libA.ID, folder.ID, "foreign.jpg", "private")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign asset import error = %v", err)
	}
}

func TestImportRejectsInvalidRelativePathAndHash(t *testing.T) {
	ctx := context.Background()
	repo, _ := newLibraryRepository(t)
	lib, err := repo.CreateLibrary(ctx, "owner-a", "Private", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	folder, err := repo.CreateSourceFolder(ctx, "owner-a", lib.ID, "Selection", FolderSettings{})
	if err != nil {
		t.Fatal(err)
	}
	input := testAsset(lib.ID, folder.ID, "../outside.jpg", "bytes")
	if _, _, err := repo.ImportAsset(ctx, "owner-a", input); !errors.Is(err, ErrInvalid) {
		t.Fatalf("traversal import error = %v", err)
	}
	input = testAsset(lib.ID, folder.ID, "photo.jpg", "bytes")
	input.SHA256 = "not-a-hash"
	if _, _, err := repo.ImportAsset(ctx, "owner-a", input); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid hash import error = %v", err)
	}
}

func testAsset(libraryID, folderID, relativePath, content string) AssetInput {
	digest := sha256.Sum256([]byte(content))
	return AssetInput{
		LibraryID: libraryID, SourceFolderID: folderID,
		RelativePath: relativePath, SHA256: hex.EncodeToString(digest[:]), MediaType: "image/jpeg",
		Format: "jpeg", Width: 640, Height: 480, SizeBytes: int64(len(content)),
		BlobRef: "input/library/" + hex.EncodeToString(digest[:]) + ".jpg", MetadataJSON: "{}",
		SourceModifiedAt: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC),
	}
}
