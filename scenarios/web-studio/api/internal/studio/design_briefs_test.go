package studio

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDesignBriefLifecycle(t *testing.T) {
	s, ctx := newTestStudio(t)
	call := func(method, path, body string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(method, "/api/v1/briefs"+path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%d: %s", w.Code, w.Body)
		}
		return w.Body.String()
	}
	request := `"title":"Alpha","prompt":"Build","brief":{"format":"image","size":"full","refs":[42]}}`
	created := call("POST", "", `{"id":"first","project":"Custom",`+request, 201)
	var b DesignBrief
	if err := json.Unmarshal([]byte(created), &b); err != nil || b.WorkID == "" {
		t.Fatal(created)
	}
	if call("GET", "/first", "", 200) != created {
		t.Fatal("round trip")
	}
	call("POST", "", `{"id":"first","project":"Rollback",`+request, 400)
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM projects WHERE name='Rollback'").Scan(&n); err != nil || n != 0 {
		t.Fatal("partial project", err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM works WHERE id=? AND format_key='image' AND scope_key='full'", b.WorkID).Scan(&n); err != nil || n != 1 {
		t.Fatal("work metadata", err)
	}
	revision := `{"workId":"` + b.WorkID + `","parentLabel":"v1",` + request
	call("POST", "", revision, 400)
	if _, err := s.db.ExecContext(ctx, "INSERT INTO versions(id,work_id,label,created_at) VALUES('parent',?,'v1',?)", b.WorkID, nowISO()); err != nil {
		t.Fatal(err)
	}
	call("POST", "", revision, 201)
	if strings.Count(call("GET", "?workId="+b.WorkID, "", 200), `"prompt"`) != 2 {
		t.Fatal("expected two briefs")
	}
	if err := s.DeleteWork(ctx, b.WorkID); err != nil {
		t.Fatal(err)
	}
	call("GET", "/first", "", 404)
}
