package candidateartifact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPublisherNoticeBindsOnlyThePinnedSourceAndGeneratedAsset(t *testing.T) {
	const manifest = "platforms/electron/package.json"
	const packaged = "platforms/electron/assets/license.txt"
	const service = ".vrooli/service.json"
	for _, test := range []struct {
		name  string
		extra map[string]string
		ok    bool
	}{
		{"verified", nil, true},
		{"default MIT", map[string]string{service: `{"service":{}}`}, false},
		{"label", map[string]string{"LICENSE": "MIT\n", packaged: "MIT\n"}, false},
		{"title only", map[string]string{"LICENSE": "\ufeff# MIT License\r\n", packaged: "\ufeff# MIT License\r\n"}, false},
		{"headings only", map[string]string{"LICENSE": "License: MIT\nSPDX-License-Identifier: MIT\n", packaged: "License: MIT\nSPDX-License-Identifier: MIT\n"}, false},
		{"empty", map[string]string{"LICENSE": "", packaged: ""}, false},
		{"metadata", map[string]string{"LICENSE": "SPDX-License-Identifier: MIT\n", packaged: "SPDX-License-Identifier: MIT\n"}, false},
		{"different terms", map[string]string{packaged: "different notice"}, false},
		{"wrong path", map[string]string{manifest: `{"license":"MIT","version":"1.2.3","build":{"nsis":{"license":"default.txt"}}}`}, false},
		{"different declaration", map[string]string{manifest: `{"license":"other","build":{"nsis":{"license":"assets/license.txt"}}}`}, false},
		{"matching UI declaration", map[string]string{"ui/package.json": `{"license":"MIT"}`}, true},
		{"conflicting UI declaration", map[string]string{"ui/package.json": `{"license":"Apache-2.0"}`}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			files := map[string]string{service: `{"service":{"license":"MIT"}}`, manifest: `{"license":"MIT","version":"1.2.3","build":{"nsis":{"license":"assets/license.txt"}}}`, packaged: testLicenseNotice}
			if err := writeProject(root, files); err != nil {
				t.Fatal(err)
			}
			if _, err := publisherNotice(root, "windows"); err == nil {
				t.Fatal("generated fallback qualified without source LICENSE")
			}
			if err := writeProject(root, map[string]string{"LICENSE": testLicenseNotice}); err != nil {
				t.Fatal(err)
			}
			if err := writeProject(root, test.extra); err != nil {
				t.Fatal(err)
			}
			inputs, err := publisherNotice(root, "windows")
			if (err == nil) != test.ok {
				t.Fatalf("expected valid=%t, got %v", test.ok, err)
			}
			if !test.ok {
				return
			}
			if inputs["desktop.license"] != "MIT" || !strings.HasPrefix(inputs["desktop.notice_sha256"], "sha256:") {
				t.Fatal("missing publisher identity")
			}
			if err := writeProject(root, map[string]string{"LICENSE": "new terms\n", packaged: "new terms\n"}); err != nil {
				t.Fatal(err)
			}
			if err := verifyPublisherNotice(root, "windows", inputs); err == nil {
				t.Fatal("changed notice qualified")
			}
			if err := os.Remove(filepath.Join(root, "LICENSE")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, packaged), filepath.Join(root, "LICENSE")); err == nil {
				if _, err := publisherNotice(root, "windows"); err == nil {
					t.Fatal("linked generated notice qualified")
				}
			}
		})
	}
}

func TestPublisherNoticeRejectsActualOnboardingDeclarationWithoutScenarioLicense(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(repoRoot, "scenarios", "vrooli-onboarding")
	if _, err := publisherNotice(app, "windows"); err == nil || !strings.Contains(err.Error(), "LICENSE") {
		t.Fatalf("actual onboarding declaration qualified without a scenario LICENSE: %v", err)
	}
	rootLicense, err := os.ReadFile(filepath.Join(repoRoot, "LICENSE"))
	if err != nil || !strings.Contains(string(rootLicense), "GNU AFFERO GENERAL PUBLIC LICENSE") {
		t.Fatalf("unexpected repository root LICENSE fixture: %v", err)
	}
}

func TestPublisherNoticeRejectsLinkedPublisherInputs(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "package.json")
	if err := os.WriteFile(outside, []byte(`{"license":"MIT","version":"1.2.3","build":{"nsis":{"license":"assets/license.txt"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeProject(root, map[string]string{
		".vrooli/service.json":                  `{"service":{"license":"MIT"}}`,
		"LICENSE":                               testLicenseNotice,
		"platforms/electron/assets/license.txt": testLicenseNotice,
		"ui/package.json":                       `{"license":"MIT"}`,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "platforms", "electron", "package.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := publisherNotice(root, "windows"); err == nil {
		t.Fatal("linked desktop manifest qualified")
	}
}
