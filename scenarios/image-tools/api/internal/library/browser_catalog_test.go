//go:build image_tools_browser

package library

import (
	"database/sql"
	"github.com/vrooli/api-core/identity"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"image-tools/internal/steps"
	"image-tools/internal/storage"
)

func TestScaleBrowserCatalog(t *testing.T) {
	const namespace = "image-tools_browserfixture"
	count := 512
	if os.Getenv("IMAGE_TOOLS_SCALE") == "1" {
		count = scalePhotoCount
	}
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_STORAGE_NAMESPACE", namespace)
	if err := seedCatalog(t.Context(), root, namespace, count); err != nil {
		t.Fatal(err)
	}
	if err := seedCatalog(t.Context(), root, namespace, count); err == nil {
		t.Fatal("fixture accepted a nonempty destination")
	}
	paths, err := storage.ResolvePaths(namespace)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(paths.DataDir, "image-tools.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(steps.Schema()); err != nil {
		t.Fatal(err)
	}
	r := NewSQLRepository(db)
	libs, err := r.ListLibraries(t.Context(), localOwnerKey)
	if err != nil || len(libs) != 1 {
		t.Fatal(libs, err)
	}
	items, next, err := r.ListAssets(t.Context(), localOwnerKey, libs[0].ID, 120, "")
	if err != nil || len(items) != 120 || next == "" || items[0].RelativePath != "frame-0.jpg" {
		t.Fatal(len(items), err)
	}
	status, err := r.Summary(t.Context(), localOwnerKey, libs[0].ID)
	if err != nil || status.Active != int64(count) {
		t.Fatal(status, err)
	}
	blobs, err := storage.NewWithRoutedRoots(paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHTTPHandler(r, blobs, nil, nil, nil, nil, nil)
	if os.Getenv("IMAGE_TOOLS_COLD") != "1" {
		req := httptest.NewRequestWithContext(t.Context(), "GET", "/assets?preview=true", nil)
		h.attachPreviews(req, items)
		for _, a := range items {
			if a.Preview == "" {
				t.Fatalf("missing indexed preview on %q", a.RelativePath)
			}
		}
	}
	for _, name := range []string{"0", "119", strconv.Itoa(count - 1)} {
		hits, _, err := r.SearchAssets(t.Context(), localOwnerKey, libs[0].ID, "frame "+name, 120, "")
		if err != nil || len(hits) == 0 {
			t.Fatal(name, len(hits), err)
		}
		if _, err = h.thumbnail(t.Context(), hits[0]); err != nil {
			t.Fatal(name, err)
		}
	}
}

func TestColdThumbnailPage(t *testing.T) {
	const namespace = "image-tools_browserfixture"
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("VROOLI_STORAGE_NAMESPACE", namespace)
	if err := seedCatalog(t.Context(), root, namespace, 120); err != nil {
		t.Fatal(err)
	}
	paths, err := storage.ResolvePaths(namespace)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(paths.DataDir, "image-tools.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(steps.Schema()); err != nil {
		t.Fatal(err)
	}
	r := NewSQLRepository(db)
	libs, err := r.ListLibraries(t.Context(), localOwnerKey)
	if err != nil || len(libs) != 1 {
		t.Fatal(libs, err)
	}
	items, _, err := r.ListAssets(t.Context(), localOwnerKey, libs[0].ID, 120, "")
	if err != nil || len(items) != 120 {
		t.Fatal(len(items), err)
	}
	blobs, err := storage.NewWithRoutedRoots(paths, nil)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHTTPHandler(r, blobs, nil, nil, nil, nil, nil)
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourceUIFailOpen, Subject: "owner", CanonicalSubject: "test:owner", Scopes: []string{ReadCapability, WriteCapability}, ExpiresAt: time.Now().Add(time.Hour)})
	for round := range 2 {
		started := time.Now()
		parallel := make(chan struct{}, 6)
		var wg sync.WaitGroup
		for _, item := range items {
			parallel <- struct{}{}
			wg.Go(func() {
				defer func() { <-parallel }()
				req := httptest.NewRequestWithContext(ctx, "GET", "/api/v1/library/libraries/"+item.LibraryID+"/assets/"+item.ID+"/thumbnail", nil)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != 200 || !validPhotoThumbnail(rec.Body.Bytes()) {
					t.Errorf("thumbnail status %d", rec.Code)
				}
			})
		}
		wg.Wait()
		t.Logf("pass %d, %d previews in %v", round+1, len(items), time.Since(started))
	}
}
