package library

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"image-tools/internal/steps"
)

// Benchmark the actual page and search queries on a large, on-disk catalog
// without requiring personal photos or running models. Fixture preparation is
// outside the timed section. Equal capture dates exercise the cursor tie-break.
func BenchmarkGalleryTwoHundredThousand(b *testing.B) {
	db, err := sql.Open("sqlite", filepath.Join(b.TempDir(), "catalog.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := b.Context()
	if _, err = db.ExecContext(ctx, assetDDL+schema+steps.Schema()); err != nil {
		b.Fatal(err)
	}
	repo := NewSQLRepository(db)
	lib, err := repo.CreateLibrary(ctx, "owner", "Photos", "UTC")
	if err != nil {
		b.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `WITH RECURSIVE numbers(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM numbers WHERE i<200000)
INSERT INTO photo_asset(id,library_id,sha256,media_kind,media_type,format,width,height,exif_orientation,size_bytes,blob_ref,imported_at,original_path)
SELECT printf('%08d',i),?,printf('%064x',i),'image','image/jpeg','jpeg',3200,1800,1,1024,'fixture',?,CASE WHEN i=1 THEN 'dolphin.jpg' ELSE 'frame-'||i||'.jpg' END FROM numbers`, lib.ID, time.Now().UTC().Format(timestampFormat)); err != nil {
		b.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, galleryDDL+searchTriggers()); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	var first, next, search, summary time.Duration
	for range b.N {
		started := time.Now()
		page, cursor, err := repo.ListAssets(ctx, "owner", lib.ID, 120, "")
		first += time.Since(started)
		if err != nil || len(page) != 120 || cursor == "" || page[0].ID != "00200000" {
			b.Fatalf("first page of %d: %v", len(page), err)
		}
		started = time.Now()
		page, _, err = repo.ListAssets(ctx, "owner", lib.ID, 120, cursor)
		next += time.Since(started)
		if err != nil || len(page) != 120 || page[0].ID != "00199880" {
			b.Fatalf("next page of %d: %v", len(page), err)
		}
		started = time.Now()
		hits, _, err := repo.SearchAssets(ctx, "owner", lib.ID, "dolphin", 120, "")
		search += time.Since(started)
		if err != nil || len(hits) != 1 || hits[0].ID != "00000001" {
			b.Fatalf("search hits %d: %v", len(hits), err)
		}
		started = time.Now()
		status, err := repo.Summary(ctx, "owner", lib.ID)
		summary += time.Since(started)
		if err != nil || status.Active != 200000 {
			b.Fatalf("summary: %+v %v", status, err)
		}
	}
	b.StopTimer()
	for name, duration := range map[string]time.Duration{"first": first, "next": next, "search": search, "summary": summary} {
		b.ReportMetric(float64(duration.Microseconds())/float64(b.N)/1000, name+"-ms")
	}
}
