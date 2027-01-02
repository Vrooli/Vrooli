package candidateartifact

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type bundledFixture struct {
	files         map[string]string
	tamper        bool
	bundleVersion string
	checkErr      error
	check         func(root, scenario, platform string) error
}

func writeProject(root string, files map[string]string) error {
	for rel, v := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(v), 0600); err != nil {
			return err
		}
	}
	return nil
}
func (f bundledFixture) Checkout(_ context.Context, commit, root string) error {
	if commit != strings.Repeat("a", 40) {
		return os.ErrInvalid
	}
	if err := writeProject(root, f.files); err != nil {
		return err
	}
	if f.tamper {
		return writeProject(root, map[string]string{"scenarios/web-console/ui/pnpm-lock.yaml": "other"})
	}
	return nil
}
func (f bundledFixture) Check(_ context.Context, root, scenario, platform string) error {
	if f.check != nil {
		return f.check(root, scenario, platform)
	}
	return f.checkErr
}
func (f bundledFixture) Generate(_ context.Context, root, scenario, platform string) error {
	version := f.bundleVersion
	if version == "" {
		version = "1.2.3"
	}
	return writeProject(filepath.Join(root, "scenarios", scenario, "platforms", "electron"), map[string]string{
		"package.json":       `{"name":"web-console-desktop","license":"TEST","version":"1.2.3","main":"dist/main.js","build":{"appId":"com.vrooli.web-console"}}`,
		"assets/license.txt": testLicenseNotice,
		"src/main.ts":        "export {}",
		"bundle/bundle.json": `{"app":{"scenario":"web-console","version":"` + version + `"}}`,
	})
}
func (f bundledFixture) Build(_ context.Context, root string) error {
	return writeProject(root, map[string]string{"ui/dist/index.html": "<html></html>"})
}

type bundledBuilder struct{ *fakeBuilder }

func (b bundledBuilder) Build(_ context.Context, scenario, dir, target string) (string, error) {
	b.calls++
	lock, err := os.ReadFile(filepath.Join(dir, "package-lock.json"))
	if err != nil || string(lock) != "locked" || target != "linux-x64" || scenario != "web-console" {
		return "", os.ErrInvalid
	}
	return filepath.Join(dir, "dist-electron", "Aquila.AppImage"), writeProject(dir, map[string]string{"dist-electron/Aquila.AppImage": "bundled installer bytes"})
}
func TestMismatchedBundledVersionStopsBeforePackaging(t *testing.T) {
	files := map[string]string{
		"scenarios/web-console/.vrooli/service.json":          `{"service":{"name":"web-console","license":"TEST"}}`,
		"scenarios/web-console/LICENSE":                       testLicenseNotice,
		"scenarios/web-console/ui/package.json":               "package",
		"scenarios/web-console/ui/pnpm-lock.yaml":             "lock",
		"scenarios/web-console/ui/desktop/electron-lock.json": "locked",
	}
	s, _, _, builder, intent, _ := candidateFixture(t, WebConsoleScenario, sourceArchive(t, files))
	f := bundledFixture{files: files, bundleVersion: "0.0.1"}
	s.WithBundledProject(f)
	s.ui = f
	s.builder = bundledBuilder{builder}
	intent.ProfileID = "web-console/linux"
	intent.Channel = "stable"
	intent.Targets[0].Format = "appimage"
	_, err := s.Materialize(t.Context(), intent)
	if err == nil || !strings.Contains(err.Error(), "bundle version") || builder.calls != 0 || builder.signatures != 0 {
		t.Fatalf("version mismatch reached packaging or failed for another reason: %v, builds %d, signatures %d", err, builder.calls, builder.signatures)
	}
}

func TestWebConsoleStableBuildsBundledAppImageAndReplaysCustody(t *testing.T) {
	files := map[string]string{
		"scenarios/web-console/.vrooli/service.json":          `{"service":{"name":"web-console","license":"TEST"}}`,
		"scenarios/web-console/LICENSE":                       testLicenseNotice,
		"scenarios/web-console/ui/package.json":               "package",
		"scenarios/web-console/ui/pnpm-lock.yaml":             "lock",
		"scenarios/web-console/ui/desktop/electron-lock.json": "locked",
	}
	for _, tamper := range []bool{true, false} {
		s, source, _, builder, intent, _ := candidateFixture(t, WebConsoleScenario, sourceArchive(t, files))
		f := bundledFixture{files: files, tamper: tamper}
		s.WithBundledProject(f)
		s.ui = f
		s.builder = bundledBuilder{builder}
		intent.ProfileID = "web-console/linux"
		intent.Channel = "stable"
		intent.Targets[0].Format = "appimage"
		a, err := s.Materialize(t.Context(), intent)
		if tamper {
			if err == nil || builder.signatures != 0 || builder.calls != 0 {
				t.Fatal("changed lock reached signer")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.Materialize(t.Context(), intent)
		if err != nil || a.Artifacts[0].ObjectID != b.Artifacts[0].ObjectID || a.SourceBuildIdentity.BuildInputs["desktop.mode"] != "bundled" || string(builder.signed) != "bundled installer bytes" || source.downloads != 1 || builder.signatures != 1 {
			t.Fatal("candidate custody replay failed", err)
		}
	}
}

func TestBundledProjectCheckRunsBeforePackaging(t *testing.T) {
	files := map[string]string{
		"scenarios/web-console/.vrooli/service.json":          `{"service":{"name":"web-console","license":"TEST"}}`,
		"scenarios/web-console/LICENSE":                       testLicenseNotice,
		"scenarios/web-console/ui/package.json":               "package",
		"scenarios/web-console/ui/pnpm-lock.yaml":             "lock",
		"scenarios/web-console/ui/desktop/electron-lock.json": "locked",
	}
	s, _, _, builder, intent, _ := candidateFixture(t, WebConsoleScenario, sourceArchive(t, files))
	intent.ProfileID = "web-console/linux"
	intent.Channel = "stable"
	intent.Targets[0].Format = "appimage"
	incomplete := errors.New("incomplete pinned source")
	f := bundledFixture{files: files, check: func(root, scenario, platform string) error {
		if filepath.Base(root) != "desktop-source" || scenario != "web-console" || platform != "linux-amd64" {
			t.Fatalf("unexpected Check target root=%s scenario=%s platform=%s", root, scenario, platform)
		}
		return incomplete
	}}
	s.WithBundledProject(f)
	s.ui = f
	s.builder = bundledBuilder{builder}
	if _, err := s.Materialize(t.Context(), intent); !errors.Is(err, incomplete) || builder.calls != 0 || builder.signatures != 0 {
		t.Fatalf("incomplete source reached packaging: %v, builds %d, signatures %d", err, builder.calls, builder.signatures)
	}
}
