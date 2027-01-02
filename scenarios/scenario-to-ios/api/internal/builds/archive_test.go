package builds

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBrandedArchive(t *testing.T) {
	web := t.TempDir()
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("<main>Welcome</main>"), 0644); err != nil {
		t.Fatal(err)
	}
	req := request(web)
	req.Parameters = map[string]string{"app_name": "Books & Me", "bundle_id": "org.example.books", "version_name": "2.3.1", "version_code": "89", "store_prep": "true", "team_id": "ABCDEF1234"}
	ctx := context.Background()
	b := Builder{BuildRoot: t.TempDir(), GOOS: "darwin"}
	if _, err := b.Generate(ctx, req); err == nil || !strings.Contains(err.Error(), "mobile-icon.png") {
		t.Fatalf("missing artwork accepted: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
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
	project, err := b.Generate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	for path, tokens := range map[string][]string{
		"ios/App/Info.plist": {"Books &amp; Me"},
		"ios/App.xcodeproj/xcshareddata/xcschemes/App.xcscheme": {"ArchiveAction"},
		"ios/ExportOptions.plist":                               {"app-store-connect", "export"},
		"ios/App.xcodeproj/project.pbxproj":                     {"PBXNativeTarget", "productName = Capacitor", "../capacitor.config.json", "org.example.books", "App/App.swift", "../public", "AppIcon", "CURRENT_PROJECT_VERSION = 89", "MARKETING_VERSION = 2.3.1"},
		"ios/App/Assets.xcassets/AppIcon.appiconset/Icon.png":   {},
	} {
		data, err := os.ReadFile(filepath.Join(project.ProjectPath, path))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(path, ".plist") || strings.HasSuffix(path, ".xcscheme") {
			var root struct{ XMLName xml.Name }
			if err := xml.Unmarshal(data, &root); err != nil {
				t.Fatal(err)
			}
		}
		for _, token := range tokens {
			if !strings.Contains(string(data), token) {
				t.Fatalf("%s missing %s", path, token)
			}
		}
	}
	var steps []string
	b.Run = func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "xcodebuild" || slices.Contains(args, "-allowProvisioningUpdates") {
			t.Fatal(name, args)
		}
		if args[0] == "-exportArchive" {
			steps = append(steps, "export")
			export := args[slices.Index(args, "-exportPath")+1]
			if err := os.MkdirAll(export, 0700); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(export, "App.ipa"))
			if err != nil {
				t.Fatal(err)
			}
			z := zip.NewWriter(f)
			for _, item := range []string{"App", "Info.plist", "public/index.html", "_CodeSignature/CodeResources"} {
				out, err := z.Create("Payload/App.app/" + item)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = out.Write([]byte("fixture")); err != nil {
					t.Fatal(err)
				}
			}
			if err = z.Close(); err != nil {
				t.Fatal(err)
			}
			return nil, f.Close()
		}
		if !slices.Contains(args, "DEVELOPMENT_TEAM=ABCDEF1234") || !slices.Contains(args, "archive") {
			t.Fatal(args)
		}
		steps = append(steps, "archive")
		return nil, nil
	}
	artifact, err := b.Build(ctx, req)
	if err != nil || !slices.Equal(steps, []string{"archive", "export"}) || len(artifact.Metadata["sha256"]) != 64 {
		t.Fatal(steps, artifact, err)
	}
	b.Run = func(context.Context, string, ...string) ([]byte, error) { return nil, nil }
	if _, err = b.Build(ctx, req); err == nil || !strings.Contains(err.Error(), "missing exported IPA") {
		t.Fatalf("stale export accepted: %v", err)
	}
}
