package guides

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brand-manager/internal/guides"
)

func TestSharedGuide(t *testing.T) {
	dir := t.TempDir()
	mux := http.NewServeMux()
	Register(mux, guides.Shares{Root: func() (string, error) { return dir, nil }, Now: time.Now})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/guides", strings.NewReader(`{"title":"Coast","text":"<script>bad()</script> Tide"}`)))
	var reply struct{ ID string }
	if json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.ID) != 26 {
		t.Fatalf("unexpected response %s", w.Body.String())
	}
	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/guides/"+reply.ID, nil))
		return rec
	}
	view := get()
	if view.Code != 200 || strings.Contains(view.Body.String(), "<script>") || !strings.Contains(view.Body.String(), "Tide") || view.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(view.Body.String())
	}
	past := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "shares", reply.ID), past, past); err != nil {
		t.Fatal(err)
	}
	if get().Code != 404 {
		t.Fatal("expired guide still available")
	}
}
