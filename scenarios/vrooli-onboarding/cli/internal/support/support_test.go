package support

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadJSONFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "value.json")
	for text, good := range map[string]bool{`{"ok":true}`: true, `{"ok":`: false} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadJSONFile(path); (err == nil) != good || (good && string(got) != text) {
			t.Errorf("%s: %s, %v", text, got, err)
		}
	}
	for _, missing := range []string{"", filepath.Join(t.TempDir(), "gone.json")} {
		if _, err := ReadJSONFile(missing); err == nil {
			t.Errorf("%q was read", missing)
		}
	}
}
