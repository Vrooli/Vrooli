package checks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ui-health/internal/uiinterop"
)

func TestIsTestFile(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"api-internals.ts", false},
		{"connect.ts", false},
		{"App.tsx", false},
		{"useApi.ts", false},
		{"api.test.ts", true},
		{"Button.spec.tsx", true},
		{"handlers_test.go", true},
		{"foo_spec.ts", true},
		{"test-setup.ts", true},
		{"setup-tests.ts", true},
		{"setupTests.ts", true},
		{"vitest.setup.ts", true},
		{"jest.setup.ts", true},
		{"test-utils.ts", true},
	}
	for _, tc := range cases {
		if got := uiinterop.IsTestFile(tc.name); got != tc.want {
			t.Errorf("isTestFile(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFindUIEntryUsesHTMLModuleEntry(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ui/index.html", `<html><body><script type="module" src="/src/entry.ts"></script></body></html>`)
	write("ui/src/entry.ts", `initIframeBridgeChild({ appId: "fixture" }); await import("./main");`)
	write("ui/src/main.tsx", `ReactDOM.createRoot(root).render(<App />);`)

	content, relPath, _, err := findUIEntry(root)
	if err != nil {
		t.Fatalf("findUIEntry() error = %v", err)
	}
	if relPath != "ui/src/entry.ts" {
		t.Fatalf("entry path = %q, want ui/src/entry.ts", relPath)
	}
	if !strings.Contains(content, "initIframeBridgeChild") {
		t.Fatalf("entry content %q does not contain bridge initialization", content)
	}
}

func TestFindUIEntryRejectsHTMLModuleTraversal(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "ui", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ui", "index.html"), []byte(`<script type="module" src="../../outside.ts"></script>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ui", "src", "main.tsx"), []byte("main entry"), 0o644); err != nil {
		t.Fatal(err)
	}

	content, relPath, _, err := findUIEntry(root)
	if err != nil {
		t.Fatalf("findUIEntry() error = %v", err)
	}
	if relPath != "ui/src/main.tsx" || content != "main entry" {
		t.Fatalf("fallback = (%q, %q), want main.tsx fallback", relPath, content)
	}
}
