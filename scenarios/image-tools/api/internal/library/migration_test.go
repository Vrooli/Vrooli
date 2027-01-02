package library

import (
	"database/sql"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"image-tools/internal/steps"
)

// Retain the previous media constraint and column names in this fixture.
// Migrating by dropping the table under live foreign keys would silently
// cascade through albums, ratings and named-person assignments.
func TestGalleryUpgradesImageOnlyCatalogWithRelationships(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	const old = `PRAGMA foreign_keys=ON;
CREATE TABLE photo_asset(
 id TEXT PRIMARY KEY,library_id TEXT,sha256 TEXT,media_kind TEXT CHECK(media_kind='image'),media_type TEXT,
 format TEXT,width INTEGER,height INTEGER,exif_orientation INTEGER,size_bytes INTEGER,blob_ref TEXT,metadata_json TEXT,
 lifecycle_state TEXT,trashed_at TEXT,imported_at TEXT,UNIQUE(library_id,sha256),UNIQUE(id,library_id),
 FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE);`
	if _, err = db.Exec(old + schema + steps.Schema()); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Format(timestampFormat)
	_, err = db.Exec(`INSERT INTO photo_library(id,owner_key,name,created_at,updated_at) VALUES('lib','owner','Home',?1,?1);
INSERT INTO photo_asset VALUES('photo','lib',?2,'image','image/jpeg','jpeg',400,300,0,2000,'library/key','{}','active','',?1);
INSERT INTO photo_asset_review(library_id,asset_id,favorite,note,updated_at) VALUES('lib','photo',1,'shoreline',?1);
INSERT INTO photo_album VALUES('album','lib','Trips','trips',?1,?1);
INSERT INTO photo_album_asset VALUES('album','lib','photo',?1);
INSERT INTO photo_subject VALUES('subject','lib','person','Kofi','kofi',?1);
INSERT INTO photo_asset_subject VALUES('lib','photo','subject','user',?1);`, stamp, digestOf([]byte("image")))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = UpgradeAssets(ctx, db); err != nil {
			t.Fatal(err)
		}
		if err = database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)); err != nil {
			t.Fatal(err)
		}
	}
	var enabled int
	if err = db.QueryRow("PRAGMA foreign_keys").Scan(&enabled); err != nil || enabled != 1 {
		t.Fatalf("foreign keys disabled: %v", err)
	}
	repo := NewSQLRepository(db)
	items, _, err := repo.SearchAssets(ctx, "owner", "lib", "shoreline Trips Kofi", 200, "")
	if err != nil || len(items) != 1 || items[0].ID != "photo" || !items[0].Favorite {
		t.Fatalf("missing linked gallery data: %+v %v", items, err)
	}
	key, facts, err := repo.PhotoFacts(ctx, "owner", "photo")
	if err != nil || key != "library/key" || facts["person.real"] != "yes" || facts["picture.sexual"] != "unseen" || facts["person.agreed"] != "no" {
		t.Fatal(key, facts, err)
	}
	if _, err = db.Exec(`INSERT INTO photo_asset(id,library_id,sha256,media_kind,media_type,format,width,height,size_bytes,blob_ref,imported_at) VALUES('clip','lib','other','video','video/mp4','mp4',48,32,10,'library/video',?)`, stamp); err != nil {
		t.Fatalf("video refused after migration: %v", err)
	}
}
