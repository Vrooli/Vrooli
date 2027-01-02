package channelmanager

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	core "channel-manager/internal/channelmanager"
	"github.com/vrooli/api-core/scheduletest"
)

func TestResultsEvidence(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	store := core.NewStore(db)
	_, err = store.SaveWorkspace(context.Background(), core.Workspace{State: json.RawMessage(`{"s":{"name":"New launch","accounts":[{"p":"X"}],"posts":[{"id":14,"campaign":"Fall launch","d":"2026-12-25","st":"Published","a":0,"link":"https://example.org/start"},{"id":15,"st":"Draft","a":0}]}}`)})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 5, 0, 0, 0, time.UTC)
	h := &api{store: store, clock: scheduletest.New(now)}
	call := func(payload string, status int) string {
		t.Helper()
		method := http.MethodPost
		if payload == "" {
			method = http.MethodGet
		}
		w := httptest.NewRecorder()
		h.results(w, httptest.NewRequest(method, "/api/v1/results", strings.NewReader(payload)))
		if w.Code != status {
			t.Fatalf("%s status %d, want %d: %s", payload, w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	visit := `{"kind":"visit","ref":"session-1","at":"2026-12-31T23:00:00Z","taggedUrl":"https://example.org/start?utm_source=x&utm_content=14&utm_campaign=fall-launch"}`
	order := `{"kind":"order","ref":"payment-9","at":"2027-01-01T05:15:00+01:00","visit":"session-1"}`
	views := `{"kind":"views","ref":"report-2","at":"2026-12-26T00:00:00Z","postId":14,"count":57}`
	call(order, 422)
	for _, tag := range [][2]string{{"example.org", "elsewhere.org"}, {"fall-launch", "fall"}, {"source=x", "source=y"}, {"14", "15"}, {"content=14", "content=14&utm_content=14"}} {
		call(strings.Replace(visit, tag[0], tag[1], 1), 422)
	}
	call(visit+" {}", 400)
	call(visit, 201)
	call(visit, 200)
	call(strings.Replace(order, "+01:00", "+08:00", 1), 422)
	call(strings.Replace(order, "+01:00", "-01:00", 1), 422)
	call(order, 201)
	call(order, 200)
	call(strings.Replace(order, ":15:", ":16:", 1), 409)
	call(strings.Replace(views, "57", "0", 1), 422)
	call(strings.Replace(views, "14", "15", 1), 422)
	call(strings.Replace(views, "12-26", "12-23", 1), 422)
	call(views, 201)
	call(strings.Replace(views, "report-2", "report-3", 1), 201)
	call(strings.NewReplacer("report-2", "report-4", "12-26", "12-25").Replace(views), 201)
	assertResultsReport(t, call("", 200))
}

func assertResultsReport(t *testing.T, body string) {
	t.Helper()
	var report struct {
		Days []struct {
			PostID, Count               int
			Day, Kind, LatestRef, Visit string
		}
	}

	if err := json.Unmarshal([]byte(body), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Days) != 3 || strings.Contains(body, "example.org") {
		t.Fatal(body)
	}
	expected := map[string]int{"views": 114, "visit": 1, "order": 1}
	for _, row := range report.Days {
		if row.PostID != 14 || row.Count != expected[row.Kind] || row.LatestRef == "" {
			t.Fatal(row)
		}
		if row.Kind == "order" {
			assertOrderReceipt(t, row.Day, row.Visit)
		}
		delete(expected, row.Kind)
	}
	if len(expected) > 0 {
		t.Fatal(expected)
	}
}
func assertOrderReceipt(t *testing.T, day, visit string) {
	t.Helper()
	if day != "2027-01-01" || visit != "session-1" {
		t.Fatal(day, visit)
	}
}
