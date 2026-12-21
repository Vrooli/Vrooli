package main

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/studioreview"
	"github.com/vrooli/cli-core/cliutil"
)

func TestReviewSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	get := func() studioreview.Settings {
		t.Helper()
		prefs, err := readReviewSettings(path)
		if err != nil {
			t.Fatal(err)
		}
		return prefs
	}
	if get() != studioreview.Defaults(10) {
		t.Fatal("wrong defaults")
	}
	put := func(body string, agent bool, want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", "/api/review-settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if agent {
			req.Header.Set(cliutil.HeaderHarnessKind, "codex")
		}
		w := httptest.NewRecorder()
		provenance.Middleware(nil)(reviewSettingsHandler(path, new(studioreview.Service))).ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got %d want %d: %s", w.Code, want, w.Body)
		}
	}
	const valid = `{"enabled":false,"notifications":true,"sessions":3,"maxMinutes":45,"minutesPerItem":15}`
	put(valid, true, 403)
	put(strings.Replace(valid, "45", "1", 1), false, 400)
	if get() != studioreview.Defaults(10) {
		t.Fatal("rejected writes persisted")
	}
	put(valid, false, 200)
	if got := get(); got.Enabled || !got.Notifications || got.Sessions != 3 || got.MaxMinutes != 45 || got.MinutesPerItem != 15 {
		t.Fatalf("lost settings %+v", got)
	}
}
