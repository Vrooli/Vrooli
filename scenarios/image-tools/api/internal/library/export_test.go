package library

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestSelectedArchiveReadsOnceAndChecksOriginal(t *testing.T) {
	f := newGalleryFixture(t)
	raw := solid(t, 3)
	original := f.upload("trip/blue.png", raw, 201, nil)
	body := `{"asset_ids":["` + original.ID + `"]}`
	reads := 0
	f.h.blobs.BeforeRead = func(context.Context, string) error { reads++; return nil }
	response := f.call("POST", "/assets/export", body, 200, nil)
	if reads != 1 {
		t.Errorf("opened original %d times", reads)
	}
	if !strings.Contains(response.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("cacheable export")
	}
	zr, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, entry := range zr.File {
		source, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name], err = io.ReadAll(source)
		source.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	var manifest photoExportManifest
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil || len(manifest.Assets) != 1 {
		t.Fatal(err)
	}
	item := manifest.Assets[0]
	if !bytes.Equal(raw, files[item.ArchivePath]) || len(files[item.SidecarPath]) == 0 || item.SHA256 != original.SHA256 || len(item.Locations) != 1 {
		t.Errorf("bad archive record: %+v", item)
	}
}

func TestSelectedArchiveRejectsBrokenOrMismatchedOriginal(t *testing.T) {
	for _, alter := range []string{"truncate", "append", "replace", "missing"} {
		t.Run(alter, func(t *testing.T) {
			f := newGalleryFixture(t)
			raw := solid(t, 1)
			first := f.upload("blue.png", raw, 201, nil)
			body := `{"asset_ids":["` + first.ID + `"]}`
			switch alter {
			case "truncate":
				raw = raw[:4]
			case "append":
				raw = append(raw, 0)
			case "replace":
				raw[10] ^= 1
			case "missing":
				raw = nil
			}
			if raw == nil {
				if err := f.h.blobs.Delete(f.ctx, first.BlobRef); err != nil {
					t.Fatal(err)
				}
			} else if err := f.h.blobs.Put(f.ctx, first.BlobRef, bytes.NewReader(raw), "image/png"); err != nil {
				t.Fatal(err)
			}
			f.call("POST", "/assets/export", body, 404, nil)
		})
	}
}
func TestSelectedArchiveRejectsAmbiguousRequests(t *testing.T) {
	f := newGalleryFixture(t)
	a := f.upload("a.png", solid(t, 8), 201, nil)
	body := `{"asset_ids":["` + a.ID + `"]}`
	f.call("POST", "/assets/export", body+"{}", 400, nil)
	f.call("POST", "/assets/export", `{"asset_ids":["`+a.ID+`","`+a.ID+`"]}`, 400, nil)
	f.call("POST", "/assets/export", `{"asset_ids":["unknown"]}`, 404, nil)
}
