package browserclosure

import (
	"os"
	"path/filepath"
	"testing"
)

// The framing of existing artifact identities stays stable across delivery methods.
func TestRuntimeDigestStableFraming(t *testing.T) {
	root := t.TempDir()
	for _, item := range []struct{ dir, file string }{
		{"chromium-1169", "chrome-linux/chrome"},
		{"chromium_headless_shell-1169", "chrome-linux/headless_shell"},
		{"ffmpeg-1011", "ffmpeg-linux"},
	} {
		path := filepath.Join(root, item.dir, filepath.FromSlash(item.file))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture "+item.dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := ComputeRuntimeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	const want = "209def461e976572bba7f722fc1f5f1c010653d3ef11e9b78677ad2d4c4359f5"
	if got != want {
		t.Fatalf("runtime digest = %s, want pinned file digest %s", got, want)
	}
}
