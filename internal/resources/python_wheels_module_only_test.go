package resources

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/binaryfetch"
)

func TestFinalizePythonWheelsModuleOnly(t *testing.T) {
	root := t.TempDir()
	record := filepath.Join(root, "example-1.dist-info", "RECORD")
	cache := filepath.Join(filepath.Dir(record), "uv_cache.json")
	for path, data := range map[string]string{
		record:                                "bin/example,sha256=host,7\nScripts/example.exe,sha256=host,7\nexample-1.dist-info/uv_cache.json,sha256=timestamp,7\nexample-1.dist-info/direct_url.json,sha256=source,7\nexample/module.py,sha256=portable,7\n",
		cache:                                 `{"timestamp":123}`,
		filepath.Join(root, "bin", "example"): "#!/host/python",
		filepath.Join(root, "Scripts", "example.exe"): "launcher",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := FinalizePythonWheels(binaryfetch.ComposeStep{}, root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "bin", "example")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatal(err)
	}
	if err := FinalizePythonWheels(binaryfetch.ComposeStep{ModuleOnly: true}, root); err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{"bin/example", "Scripts/example.exe", "example-1.dist-info/uv_cache.json"} {
		if _, err := os.Stat(filepath.Join(root, script)); !os.IsNotExist(err) {
			t.Fatalf("script %s remains: %v", script, err)
		}
	}
	data, err := os.ReadFile(record)
	if err != nil || string(data) != "example-1.dist-info/direct_url.json,sha256=source,7\nexample/module.py,sha256=portable,7\n" {
		t.Fatalf("record = %q, error = %v", data, err)
	}
}
