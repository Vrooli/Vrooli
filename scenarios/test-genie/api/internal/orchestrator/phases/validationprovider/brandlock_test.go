package validationprovider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/brandlock"
)

func TestOfflineBrandingDetectsChangedIcon(t *testing.T) {
	prev := ResolveBaseURL
	t.Cleanup(func() { ResolveBaseURL = prev })
	ResolveBaseURL = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".vrooli"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(".vrooli/service.json", []byte(`{"branding":{"brand":"book","version":4}}`))
	write("icon.png", []byte("approved"))
	release := brandlock.New("book", 4, map[string][]byte{"icon.png": []byte("approved")})
	save := func() {
		data, err := json.Marshal(release)
		if err != nil {
			t.Fatal(err)
		}
		write(brandlock.Path, data)
	}
	save()
	run := func() *Result {
		return Run(context.Background(), Provider{Phase: "branding", ProviderScenario: "brand-manager", Optional: true}, "books", dir)
	}
	if r := run(); !r.Success || !r.Summary.Skipped || r.Summary.Warnings != 0 || len(r.Observations) < 2 {
		t.Fatalf("clean: %+v", r)
	}
	write("icon.png", []byte("changed"))
	if r := run(); !r.Success || r.Summary.Warnings != 1 {
		t.Fatalf("internal: %+v", r)
	}
	release.Blocking = true
	save()
	if r := run(); r.Success || r.Error == nil || !strings.Contains(r.Error.Error(), "icon.png") {
		t.Fatalf("external: %+v", r)
	}
}
