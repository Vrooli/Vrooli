package storage

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/blobstore"
	"image-tools/internal/access"
)

func TestOwnerPartitionsEveryBlobKey(t *testing.T) {
	root := t.TempDir()
	for _, s := range []*Store{newTestStore(t), NewWithBlobStore(blobstore.NewFilesystemBlobStore(root), root)} {
		a, b := access.WithOwner(t.Context(), "a"), access.WithOwner(t.Context(), "b")
		for _, key := range []string{"input/same.png", "out/same.png", "plain", "mask/same.png"} {
			if err := s.Put(a, key, strings.NewReader("first"), "image/png"); err != nil {
				t.Fatal(err)
			}
			for _, ctx := range []context.Context{t.Context(), b} {
				if _, _, err := s.Get(ctx, key); err == nil {
					t.Fatalf("foreign owner got %s", key)
				}
				if err := s.Put(ctx, key, strings.NewReader("second"), "image/png"); err != nil {
					t.Fatal(err)
				}
				if err := s.Delete(ctx, key); err != nil {
					t.Fatal(err)
				}
			}
			rc, _, err := s.Get(a, key)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(rc)
			rc.Close()
			if string(got) != "first" {
				t.Fatalf("owner data overwritten: %s", got)
			}
			full, err := s.PathForKeyContext(a, key)
			if err != nil {
				t.Fatal(err)
			}
			relative, err := filepath.Rel(s.Root(), full)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := s.Get(t.Context(), filepath.ToSlash(relative)); err == nil {
				t.Errorf("physical key leaked %s", relative)
			}
		}
		if _, err := s.Write(b, OutputTarget{LocalPath: filepath.Join(t.TempDir(), "host.png")}, strings.NewReader("host"), "image/png"); err == nil {
			t.Fatal("shared user wrote host file")
		}
	}
}
