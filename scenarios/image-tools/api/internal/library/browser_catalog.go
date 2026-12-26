//go:build image_tools_browser

package library

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
)

const scalePhotoCount = 200000

// SeedBrowserCatalog prepares only the disposable root supplied by boottest.
// This is a steady-state browsing benchmark. It omits import, model work and
// cold indexing from browser timings. The API serves real files and renders
// thumbnails using the same code it uses for a phone import.
func SeedBrowserCatalog(ctx context.Context, root, namespace string) error {
	return seedCatalog(ctx, root, namespace, scalePhotoCount)
}

func seedCatalog(ctx context.Context, root, namespace string, count int) error {
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 || !filepath.IsAbs(root) {
		return errors.New("gallery fixture requires a new, empty test root")
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto, EnvGet: func(key string) string {
		if key == "VROOLI_STORAGE_ROOT" {
			return root
		}
		return ""
	}})
	if err != nil {
		return err
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: namespace})
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, paths.DataDir); err != nil || !filepath.IsLocal(rel) || rel == "." {
		return errors.New("fixture storage escaped test root")
	}
	media := filepath.Join(paths.DataDir, "blobs", "library")
	for i := range 256 {
		if err = storage.EnsureDirectory(filepath.Join(media, fmt.Sprintf("%02x", i)), 0700); err != nil {
			return err
		}
	}
	dsn, err := storage.SQLiteDSNAt(filepath.Join(paths.DataDir, "image-tools.db"), storage.SQLiteTuning{})
	if err != nil {
		return err
	}
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		return err
	}
	defer db.Close()
	// This newly created, disposable fixture is built in one bulk load.
	// Only the benchmark process uses these connection-local settings.
	if _, err = db.ExecContext(ctx, "PRAGMA journal_mode=OFF; PRAGMA synchronous=OFF; BEGIN;"+assetDDL+schema+"COMMIT;"); err != nil {
		return err
	}
	repo := NewSQLRepository(db)
	lib, err := repo.CreateLibrary(ctx, localOwnerKey, "Photos", "UTC")
	if err != nil {
		return err
	}
	folder, err := repo.useFolder(ctx, localOwnerKey, lib.ID, "Scale fixture")
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	insert, err := tx.PrepareContext(ctx, `INSERT INTO photo_asset(id,library_id,sha256,media_kind,media_type,format,width,height,exif_orientation,size_bytes,blob_ref,imported_at,original_path)
VALUES(?,?,?,'image','image/jpeg','jpeg',192,128,1,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer insert.Close()
	images, err := fixtureJPEGs()
	if err != nil {
		return err
	}
	indexed := os.Getenv("IMAGE_TOOLS_COLD") != "1" && count > 120
	firstPreview := make([]string, len(images))
	previewRoot := filepath.Join(paths.CacheDir, "blobs")
	cache := blobstore.NewFilesystemCacheBlobStore(previewRoot)
	taken := time.Date(2025, 12, 31, 12, 0, 0, 0, time.UTC)
	for i := range count {
		if err = ctx.Err(); err != nil {
			return err
		}
		raw := images[i%len(images)]
		// A JPEG comment carries the fixture ordinal. Each digest names a
		// distinct byte sequence even where the generated colors repeat.
		binary.BigEndian.PutUint32(raw[6:10], uint32(i))
		sha := digestOf(raw)
		if indexed {
			preview := filepath.Join(previewRoot, tinyKey(sha))
			prev := firstPreview[i%len(images)]
			// The serial marker never changes pixels. Share both parts of
			// identical cache entries. A JPEG without its MIME receipt is a miss.
			if prev == "" || os.Link(prev, preview) != nil || os.Link(prev+".meta", preview+".meta") != nil {
				full, err := previewJPEG(raw, photoThumbnailSize)
				if err != nil {
					return err
				}
				tiny, err := tinyPreview(full)
				if err != nil {
					return err
				}
				if err = cache.Put(ctx, tinyKey(sha), bytes.NewReader(tiny), "image/jpeg"); err != nil {
					return err
				}
				firstPreview[i%len(images)] = preview
			}
		}
		path := filepath.Join(media, sha[:2], sha)
		if err = writeFixture(path, raw); err != nil {
			return err
		}
		if err = writeFixture(path+".meta", []byte(`{"mime":"image/jpeg"}`)); err != nil {
			return err
		}
		date := taken.Add(-time.Duration(i) * 30 * time.Minute).Format(timestampFormat)
		if _, err = insert.ExecContext(ctx, uuid.NewString(), lib.ID, sha, len(raw), originalKey(sha), date, "frame-"+strconv.Itoa(i)+".jpg"); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO photo_asset_location(id,library_id,source_folder_id,asset_id,relative_path,imported_at)
SELECT id,library_id,?,id,original_path,imported_at FROM photo_asset`, folder.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, galleryDDL+searchTriggers()); err != nil {
		return err
	}
	// Browser timing should never trigger downloads, queue inference or
	// compete with a 1.4-million-record background backfill.
	for _, item := range lookers {
		if _, err = tx.ExecContext(ctx, `INSERT INTO photo_analysis_versions(looker,version) VALUES(?,?)`, item.name, item.version); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Every file in this disposable, single-process fixture must be new. No
// other process can open the tree until the entire seed transaction commits.
func writeFixture(path string, raw []byte) error {
	file, err := storage.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, storage.SecretFilePerm)
	if err != nil {
		return err
	}
	_, err = file.Write(raw)
	return errors.Join(err, file.Close())
}

func fixtureJPEGs() ([][]byte, error) {
	pictures := make([][]byte, 257)
	for i := range pictures {
		im := image.NewRGBA(image.Rect(0, 0, 192, 128))
		for y := range 128 {
			for x := range 192 {
				r := uint8((i*41+x/4)%192 + 32)
				g := uint8((i*13+y/4)%158 + 60)
				b := uint8((i*107+x/8)%124 + 100)
				im.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
			}
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, im, nil); err != nil {
			return nil, err
		}
		pictures[i] = append([]byte{0xff, 0xd8, 0xff, 0xfe, 0, 6, 0, 0, 0, 0}, b.Bytes()[2:]...)
	}
	return pictures, nil
}
