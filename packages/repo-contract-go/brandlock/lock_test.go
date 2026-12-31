package brandlock

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyPinAndReceipt(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		target := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(message string) {
		t.Helper()
		err := Verify(dir)
		if message == "" && err != nil || message != "" && (err == nil || !strings.Contains(err.Error(), message)) {
			t.Fatalf("expected %q, got %v", message, err)
		}
	}
	pin := func(r Release) {
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		write(Path, data)
	}
	write(".vrooli/service.json", []byte(`{"branding":{"brand":"books"}}`))
	expect("")
	write(".vrooli/service.json", []byte(`{"branding":{"brand":"books","version":2}}`))
	expect("read brand lock")
	files := map[string][]byte{Master: []byte("approved")}
	pin(New("books", 1, files))
	expect("disagree")
	pin(New("books", 2, nil))
	expect("no delivered files")
	pin(New("books", 2, map[string][]byte{"../escape": nil}))
	expect("invalid brand file")
	pin(New("books", 2, files))
	expect("missing")
	write(Master, files[Master])
	expect("")
	write(Master, []byte("changed"))
	expect("differs")
}
