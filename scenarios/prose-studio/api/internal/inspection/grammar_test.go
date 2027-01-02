package inspection

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"prose-studio/internal/harper"
)

func TestGrammarUnavailable(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	got := grammarFindings(context.Background(), "She go.")
	if len(got) != 1 || got[0].ID != "grammar-unavailable" {
		t.Fatalf("expected unavailable: %+v", got)
	}
}

func TestGrammarUsesManagedCheckerWithNoPath(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	_, dest, err := harper.Managed()
	if err != nil {
		t.Skip(err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		t.Fatal(err)
	}
	tool := `#!/bin/sh
[ "$*" = "lint --format json --quiet" ] || exit 2
read -r input
[ "$input" = "She go." ] || exit 2
echo '[{"file":"<stdin>","lint_count":1,"lints":[{"kind":"Grammar","line":1,"message":"Subject and verb","matched_text":"go","suggestions":["goes"]}]}]'
exit 1
`
	if err := os.WriteFile(dest, []byte(tool), 0700); err != nil {
		t.Fatal(err)
	}
	got := grammarFindings(context.Background(), "She go.")
	if len(got) != 2 || got[0].ID != "grammar-scope" || got[1].Evidence != "go" {
		t.Fatalf("expected a local grammar result, got %+v", got)
	}
}

func TestGrammarLiveInspection(t *testing.T) {
	if _, err := exec.LookPath(harper.Binary()); err != nil {
		t.Skip("harper-cli not installed")
	}
	h := New()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/inspection/analyze", strings.NewReader(`{"text":"First line.\nShe go to the store."}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"grammar-scope"`) || !strings.Contains(w.Body.String(), `"evidence":"go"`) || !strings.Contains(w.Body.String(), `"line":2`) {
		t.Fatalf("grammar missing: %d %s", w.Code, w.Body.String())
	}
}
