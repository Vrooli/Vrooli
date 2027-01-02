package builds

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func TestStoreArtworkAndIdentity(t *testing.T) {
	web := t.TempDir()
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("books"), 0644); err != nil {
		t.Fatal(err)
	}
	b := Builder{BuildRoot: t.TempDir()}
	ctx := context.Background()
	req := ramp.BuildRequest{SourceRef: web, Parameters: map[string]string{"app_name": "Books & Me", "package_name": "org.example.books", "version_name": "1.0.2", "version_code": "12", "store_prep": "true"}}
	if _, err := b.Build(ctx, req); err == nil || !strings.Contains(err.Error(), "signing=required") {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 241, A: 255}), image.Point{}, draw.Src)
	f, err := os.Create(filepath.Join(web, "mobile-icon.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(web, "public"), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(web, "public", "site.webmanifest"), []byte(`{"name":"Books & Me","_brand":{"slug":"books","version":3}}`), 0644); err != nil {
		t.Fatal(err)
	}
	a, err := b.Generate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Branded || a.BrandSource != "brand-manager:books@3" || a.BrandName != "Books & Me" {
		t.Fatal("unbranded project")
	}
	for path, size := range map[string]int{"app/src/main/res/drawable-xxxhdpi/ic_launcher_legacy.png": 192, "store/google-play-icon.png": 512} {
		f, err := os.Open(filepath.Join(a.ProjectPath, path))
		if err != nil {
			t.Fatal(err)
		}
		out, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		r, _, _, _ := out.At(0, 0).RGBA()
		if out.Bounds() != image.Rect(0, 0, size, size) || r>>8 != 241 {
			t.Fatal(path)
		}
	}
	manifest, err := os.ReadFile(filepath.Join(a.ProjectPath, "app/src/main/AndroidManifest.xml"))
	if err != nil || !containsAll(string(manifest), "Books &amp; Me", "org.example.books") || strings.Contains(string(manifest), "vrooli-hello") {
		t.Fatal(string(manifest), err)
	}
	req.Parameters["version_code"] = "13"
	c, err := b.Generate(ctx, req)
	if err != nil || a.ProjectPath == c.ProjectPath {
		t.Fatal("different versions shared a project", err)
	}
}
