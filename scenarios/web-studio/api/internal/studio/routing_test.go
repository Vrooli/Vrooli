package studio

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/storage"
)

func TestPairedStorageIsolation(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	st, ctx := newTestStudio(t)
	handler := st.Handler()
	src := t.TempDir()
	writeFixture(t, src, "index.html", "leased snapshot")
	body, _ := json.Marshal(map[string]string{"path": src, "title": "Leased", "label": "v1"})
	open := func(want int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/works/open", strings.NewReader(string(body)))
		r.Header.Set(apihttp.TestModeHeader, "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("open: got %d want %d: %s", w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	open(503)
	dir := t.TempDir()
	if err := st.db.InstallTestPool(ctx, "file:"+filepath.Join(dir, "lease.sqlite"), "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	open(503)
	if err := st.roots.InstallTestRoots(storage.Paths{DataDir: dir}, "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	var out struct{ Version Version }
	if err := json.Unmarshal([]byte(open(201)), &out); err != nil {
		t.Fatal(err)
	}
	if ids, err := st.workIDs(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("primary works %v, %v", ids, err)
	}
	if _, err := os.Stat(st.versionSnapshotDir(out.Version.ID)); !os.IsNotExist(err) {
		t.Fatalf("unexpected primary snapshot: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "versions", out.Version.ID, "index.html"))
	if err != nil || string(data) != "leased snapshot" {
		t.Fatalf("leased snapshot %s %v", data, err)
	}
}

func TestExistingWorkSurvivesSchemaReconciliation(t *testing.T) {
	st, ctx := newTestStudio(t)
	if _, err := st.db.ExecContext(ctx, `ALTER TABLE works DROP COLUMN archived;
ALTER TABLE works DROP COLUMN primary_label;
INSERT INTO works(id,project_id,title,created_at,updated_at) VALUES ('old','p','Existing','a','b')`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := st.initSchema(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var title string
	var archived int
	if err := st.db.QueryRowContext(ctx, `SELECT title,archived FROM works WHERE id='old' AND primary_label IS NULL`).Scan(&title, &archived); err != nil || title != "Existing" || archived != 0 {
		t.Fatalf("reconciled work %q %d %v", title, archived, err)
	}
}
