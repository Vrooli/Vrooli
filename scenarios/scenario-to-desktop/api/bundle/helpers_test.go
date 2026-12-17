package bundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	bundlemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

func TestCollectPlatforms(t *testing.T) {
	tests := []struct {
		name     string
		manifest bundlemanifest.Manifest
		expected []string
	}{
		{
			name: "single service single platform",
			manifest: bundlemanifest.Manifest{
				Services: []bundlemanifest.Service{
					{ID: "svc1", Binaries: map[string]bundlemanifest.Binary{"linux": {Path: "/path/to/linux"}}},
				},
			},
			expected: []string{"linux"},
		},
		{
			name: "multiple services multiple platforms",
			manifest: bundlemanifest.Manifest{
				Services: []bundlemanifest.Service{
					{ID: "svc1", Binaries: map[string]bundlemanifest.Binary{"linux": {Path: "/path"}, "darwin": {Path: "/path"}}},
					{ID: "svc2", Binaries: map[string]bundlemanifest.Binary{"linux": {Path: "/path"}, "windows": {Path: "/path"}}},
				},
			},
			expected: []string{"darwin", "linux", "windows"},
		},
		{
			name: "empty services",
			manifest: bundlemanifest.Manifest{
				Services: []bundlemanifest.Service{},
			},
			expected: nil,
		},
		{
			name: "service with no binaries",
			manifest: bundlemanifest.Manifest{
				Services: []bundlemanifest.Service{
					{ID: "svc1", Binaries: map[string]bundlemanifest.Binary{}},
				},
			},
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := collectPlatforms(tt.manifest)
			if len(result) != len(tt.expected) {
				t.Errorf("collectPlatforms() = %v, want %v", result, tt.expected)
				return
			}
			for i, p := range result {
				if i < len(tt.expected) && p != tt.expected[i] {
					t.Errorf("collectPlatforms()[%d] = %q, want %q", i, p, tt.expected[i])
				}
			}
		})
	}
}

func TestBundleExtraExists(t *testing.T) {
	tests := []struct {
		name     string
		entries  []interface{}
		expected bool
	}{
		{
			name:     "empty entries",
			entries:  []interface{}{},
			expected: false,
		},
		{
			name:     "nil entries",
			entries:  nil,
			expected: false,
		},
		{
			name: "bundle from exists",
			entries: []interface{}{
				map[string]interface{}{"from": "bundle", "to": "output"},
			},
			expected: true,
		},
		{
			name: "bundle to exists",
			entries: []interface{}{
				map[string]interface{}{"from": "source", "to": "bundle"},
			},
			expected: true,
		},
		{
			name: "no bundle entry",
			entries: []interface{}{
				map[string]interface{}{"from": "source", "to": "dest"},
			},
			expected: false,
		},
		{
			name: "non-map entry",
			entries: []interface{}{
				"string entry",
				map[string]interface{}{"from": "bundle", "to": "dest"},
			},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := bundleExtraExists(tt.entries)
			if result != tt.expected {
				t.Errorf("bundleExtraExists() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestConfigureBundlePackage(t *testing.T) {
	t.Run("package.json not found returns nil", func(t *testing.T) {
		// ConfigureBundlePackage gracefully handles missing package.json
		// (e.g., Go-only scenarios don't have package.json)
		err := ConfigureBundlePackage("/nonexistent/path")
		if err != nil {
			t.Errorf("expected no error for nonexistent path, got: %v", err)
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkgPath := filepath.Join(tmpDir, "platforms", "electron", "package.json")
		if err := os.MkdirAll(filepath.Dir(pkgPath), 0o755); err != nil {
			t.Fatalf("failed to create package.json directory: %v", err)
		}
		if err := os.WriteFile(pkgPath, []byte("not valid json"), 0o644); err != nil {
			t.Fatalf("failed to write package.json: %v", err)
		}

		err := ConfigureBundlePackage(filepath.Dir(pkgPath))
		if err == nil {
			t.Error("expected error for invalid JSON")
		}
	})

	t.Run("adds bundle extra resources", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkgPath := filepath.Join(tmpDir, "platforms", "electron", "package.json")
		if err := os.MkdirAll(filepath.Dir(pkgPath), 0o755); err != nil {
			t.Fatalf("failed to create package.json directory: %v", err)
		}
		initial := []byte(`{"name": "test"}`)
		if err := os.WriteFile(pkgPath, initial, 0o644); err != nil {
			t.Fatalf("failed to write package.json: %v", err)
		}

		err := ConfigureBundlePackage(filepath.Dir(pkgPath))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		// Verify the file was updated
		data, err := os.ReadFile(pkgPath)
		if err != nil {
			t.Fatalf("failed to read updated package.json: %v", err)
		}
		// Should contain "bundle" in the updated file
		if len(data) <= len(initial) {
			t.Error("expected package.json to be updated with extra resources")
		}
	})

	t.Run("preserves existing bundle entry", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkgPath := filepath.Join(tmpDir, "platforms", "electron", "package.json")
		if err := os.MkdirAll(filepath.Dir(pkgPath), 0o755); err != nil {
			t.Fatalf("failed to create package.json directory: %v", err)
		}
		initial := []byte(`{"name":"test","build":{"extraResources":[{"from":"bundle","to":"bundle"}]}}`)
		if err := os.WriteFile(pkgPath, initial, 0o644); err != nil {
			t.Fatalf("failed to write package.json: %v", err)
		}

		err := ConfigureBundlePackage(filepath.Dir(pkgPath))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestManagedBrowserAppImagePolicy(t *testing.T) {
	root := t.TempDir()
	pkgPath := filepath.Join(root, "platforms", "electron", "package.json")
	if err := os.MkdirAll(filepath.Dir(pkgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	const original = `{"name":"studio","build":{"toolsets":{"other":"existing"},"linux":{"icon":"my-icon"},"appImage":{"license":null}}}`
	if err := os.WriteFile(pkgPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(managed bool) map[string]any {
		t.Helper()
		dir := filepath.Dir(pkgPath)
		if managed {
			if err := os.MkdirAll(filepath.Join(dir, "bundle"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "bundle", "bundle.json"), []byte(`{"services":[{"id":"api","env":{"PLAYWRIGHT_BROWSERS_PATH":"resources/managed-browser"}}]}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := ConfigureBundlePackage(dir); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(pkgPath)
		if err != nil {
			t.Fatal(err)
		}
		var pkg map[string]any
		if err := json.Unmarshal(data, &pkg); err != nil {
			t.Fatal(err)
		}
		return pkg
	}
	ordinary := read(false)
	ordinaryBuild := ordinary["build"].(map[string]any)
	if ordinary["desktopName"] != nil || ordinaryBuild["toolsets"].(map[string]any)["appimage"] != nil ||
		ordinaryBuild["appImage"].(map[string]any)["compression"] != nil || ordinaryBuild["linux"].(map[string]any)["syncDesktopName"] != nil {
		t.Fatalf("unrelated application changed: %v", ordinary)
	}
	managed := read(true)
	build := managed["build"].(map[string]any)
	if managed["desktopName"] != "studio.desktop" ||
		!reflect.DeepEqual(build["toolsets"], map[string]any{"other": "existing", "appimage": "1.0.3"}) ||
		!reflect.DeepEqual(build["appImage"], map[string]any{"license": nil, "compression": "zstd", "executableArgs": []any{}}) ||
		!reflect.DeepEqual(build["linux"], map[string]any{"icon": "my-icon", "syncDesktopName": true}) ||
		!reflect.DeepEqual(managed, read(true)) {
		t.Fatalf("unexpected managed AppImage policy: %v", managed)
	}
}

func TestResolveManifestPath(t *testing.T) {
	fileOps := &defaultFileOperations{}

	t.Run("valid path", func(t *testing.T) {
		root := t.TempDir()
		result, err := resolveManifestPath(fileOps, root, "subdir/file.json")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		expected := filepath.Join(root, "subdir/file.json")
		if result != expected {
			t.Errorf("resolveManifestPath() = %q, want %q", result, expected)
		}
	})

	t.Run("path traversal attempt", func(t *testing.T) {
		root := t.TempDir()
		_, err := resolveManifestPath(fileOps, root, "../etc/passwd")
		if err == nil {
			t.Error("expected error for path traversal")
		}
	})
}

func TestResolveBundlePath(t *testing.T) {
	fileOps := &defaultFileOperations{}
	tmpDir := t.TempDir()

	t.Run("valid path creates directory", func(t *testing.T) {
		result, err := resolveBundlePath(fileOps, tmpDir, "subdir/file.bin")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		expected := filepath.Join(tmpDir, "subdir/file.bin")
		if result != expected {
			t.Errorf("resolveBundlePath() = %q, want %q", result, expected)
		}

		// Verify parent directory was created
		parentDir := filepath.Dir(result)
		if _, err := os.Stat(parentDir); os.IsNotExist(err) {
			t.Error("expected parent directory to be created")
		}
	})

	t.Run("path traversal attempt", func(t *testing.T) {
		_, err := resolveBundlePath(fileOps, tmpDir, "../escape/file.bin")
		if err == nil {
			t.Error("expected error for path traversal")
		}
	})
}
