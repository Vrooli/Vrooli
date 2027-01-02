package deliveryramp

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreIdentity(t *testing.T) {
	root := t.TempDir()
	req := BuildRequest{SourceRef: root, Parameters: map[string]string{"app_name": "Books", "bundle_id": "org.example.books", "version_name": "2.0", "version_code": "1", "store_prep": "true"}}
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("books"), 0644); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"bundle_id": "com.vrooli.generated.app", "app_name": "", "distribution": "sideload", "version_code": "-1", "version_name": "1.x"} {
		old := req.Parameters[key]
		req.Parameters[key] = value
		if _, err := MobileIdentity(req, "bundle_id"); err == nil || strings.Contains(err.Error(), "mobile-icon") {
			t.Fatalf("accepted %s=%q", key, value)
		}
		req.Parameters[key] = old
	}
	for _, size := range []int{256, 1024} {
		f, err := os.Create(filepath.Join(root, "mobile-icon.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, size, size))); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err = MobileIdentity(req, "bundle_id"); err == nil {
			t.Fatal("accepted small or transparent icon")
		}
	}
}
