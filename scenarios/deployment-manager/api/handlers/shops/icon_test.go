package shops

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppIconStaysInsideApp(t *testing.T) {
	dir := t.TempDir()
	public := filepath.Join(dir, "ui", "public")
	if err := os.MkdirAll(public, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(public, "icon-192.png")
	outside := filepath.Join(t.TempDir(), "private.png")
	f, err := os.Create(outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 192, 192))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if readIcon(dir, false) != nil {
		t.Fatal("served a file outside the app")
	}
	data, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(public, "icon-512.png"), data, 0644); err != nil {
		t.Fatal(err)
	}
	if readIcon(dir, false) == nil {
		t.Fatal("did not serve the public PNG")
	}
	if readIcon(dir, true) != nil {
		t.Fatal("blank template displayed as branding")
	}
}

func TestInitialsNeverIncludeMarkup(t *testing.T) {
	icon := initialsIcon("meal-planner<script>")
	if strings.Contains(icon, "script") || !strings.Contains(icon, ">MP</text>") {
		t.Fatal(icon)
	}
}
