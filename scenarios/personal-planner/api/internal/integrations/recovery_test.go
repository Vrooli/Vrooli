package integrations

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
)

// [REQ:PLAN-P1-008]
func TestGoogleIntakeAndRecovery(t *testing.T) {
	const (
		old    = `{"id":"old-occurrence","recurringEventId":"series","originalStartTime":{"dateTime":"2026-11-02T09:00:00-05:00"},"status":"confirmed","start":{"dateTime":"2026-11-02T09:00:00-05:00"},"end":{"dateTime":"2026-11-02T09:30:00-05:00"}}`
		moved  = `{"id":"moved-occurrence","recurringEventId":"series","originalStartTime":{"dateTime":"2026-11-02T14:00:00Z"},"status":"confirmed","start":{"dateTime":"2026-11-02T11:00:00-05:00"},"end":{"dateTime":"2026-11-02T11:30:00-05:00"}}`
		remove = `{"id":"deleted","status":"confirmed","start":{"dateTime":"2026-11-02T10:00:00-05:00"},"end":{"dateTime":"2026-11-02T10:30:00-05:00"}}`
		other  = `{"id":"all-day","status":"confirmed","start":{"date":"2026-11-03"},"end":{"date":"2026-11-05"}}`
	)
	var phase, throttled atomic.Int32
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	clock := schedule.NewFake(now)
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer synthetic-read-grant" {
			t.Errorf("unexpected read method or authorization")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		query := r.URL.Query()
		if r.URL.Path == "/users/me/calendarList" {
			if query.Get("pageToken") == "calendar-page" {
				fmt.Fprint(w, `{"items":[{"id":"selected","primary":true}]}`)
			} else {
				fmt.Fprint(w, `{"items":[{"id":"unselected"}],"nextPageToken":"calendar-page"}`)
			}
			return
		}
		if r.URL.Path != "/calendars/selected/events" || query.Get("singleEvents") != "true" || query.Get("showDeleted") != "true" {
			t.Errorf("unexpected provider query %s", r.URL.RequestURI())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		cursor, page := query.Get("syncToken"), query.Get("pageToken")
		if cursor == "" && (query.Get("timeMin") == "" || query.Get("timeMax") == "") ||
			cursor != "" && (query.Get("timeMin") != "" || query.Get("timeMax") != "") {
			t.Errorf("bounds do not match request type: %s", r.URL.RequestURI())
		}
		switch phase.Load() {
		case 0:
			if cursor != "" {
				t.Errorf("first sync uses cursor %q", cursor)
			}
			if page == "p2" {
				fmt.Fprintf(w, `{"items":[%s,%s],"nextSyncToken":"c1"}`, remove, other)
			} else {
				fmt.Fprintf(w, `{"items":[%s],"nextPageToken":"p2"}`, old)
			}
		case 1:
			if cursor != "c1" {
				t.Errorf("restart lost cursor: %q", cursor)
			}
			if throttled.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			if page == "p2" {
				fmt.Fprint(w, `{"items":[{"id":"deleted","status":"cancelled"}],"nextSyncToken":"c2"}`)
			} else {
				fmt.Fprintf(w, `{"items":[%s],"nextPageToken":"p2"}`, moved)
			}
		case 2:
			if cursor == "c2" {
				w.WriteHeader(http.StatusGone)
			} else if page == "p2" {
				w.Header().Set("Retry-After", "20")
				w.WriteHeader(http.StatusServiceUnavailable)
			} else {
				fmt.Fprint(w, `{"items":[],"nextPageToken":"p2"}`)
			}
		case 3:
			w.WriteHeader(http.StatusUnauthorized)
		case 4:
			if cursor != "" {
				t.Errorf("reconnect reused rejected cursor %q", cursor)
			}
			fmt.Fprintf(w, `{"items":[%s],"nextSyncToken":"c3"}`, moved)
		}
	}))
	defer google.Close()
	adapter := NewGoogleAdapter(google.Client(), "synthetic-read-grant")
	adapter.baseURL = google.URL
	config := ProviderConfig{
		Enabled:  func(context.Context) bool { return true },
		Open:     func(context.Context) (CalendarProvider, error) { return adapter, nil },
		Location: func(context.Context) (*time.Location, error) { return zone, nil },
		Now:      clock.Now,
	}
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "provider.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		if _, err := db.Exec(Schema() + calendar.Schema() + work.Schema() + workspace.Schema()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	db := open()
	service := NewProviderService(NewSQLiteRepository(database.NewFromPrimary(db), clock), config)
	list, err := service.List(ctx)
	if err != nil || len(list) != 1 || list[0].Status != "ready" {
		t.Fatalf("configured connections=%+v, error=%v", list, err)
	}
	var rawRows int
	if err := db.QueryRow("SELECT COUNT(*) FROM provider_connections").Scan(&rawRows); err != nil || rawRows != 0 {
		t.Fatalf("list unexpectedly mutated state, count=%d err=%v", rawRows, err)
	}

	current := list[0]
	sync := func(wantStatus string, wantCount int32) {
		t.Helper()
		input := SyncInput{ID: current.ID, ExpectedRevision: current.Revision}
		next, err := service.Sync(ctx, input)
		if err != nil || next.Status != wantStatus || next.ImportedEventCount != wantCount || next.Revision != current.Revision+1 {
			t.Fatalf("want status=%s count=%d next=%+v err=%v", wantStatus, wantCount, next, err)
		}
		current = next
	}
	capacity := func(date string, minutes int, freshness string) {
		t.Helper()
		today, err := calendar.NewSQLiteRepository(db, clock).ListToday(ctx, date)
		if err != nil || today.ExternalBusyMinutes != minutes || today.ExternalFreshness != freshness {
			t.Fatalf("want %s %d for %s; got busy=%d freshness=%s err=%v", freshness, minutes, date, today.ExternalBusyMinutes, today.ExternalFreshness, err)
		}
	}
	sync("synced", 3)
	capacity("2026-11-02", 60, "fresh")
	capacity("2026-11-03", 1440, "fresh")
	capacity("2026-11-04", 1440, "fresh")
	capacity("2040-02-02", 0, "stale")
	clock.Advance(31 * time.Minute)
	capacity("2026-11-02", 60, "stale")

	if _, err := db.Exec(`INSERT INTO provider_connections(id,provider,display_name,source_kind,status) VALUES ('unrelated','fixture','Unrelated','fixture','connected');
	INSERT INTO work_items (id,title,remaining_minutes,created_at,updated_at) VALUES ('native-task','Native task',120,'2026-11-02T09:00:00Z','2026-11-02T09:00:00Z');
	INSERT INTO calendar_allocations VALUES ('native-allocation','native-task','2026-11-20',720,30,'accepted','2026-11-02T09:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	service = NewProviderService(NewSQLiteRepository(database.NewFromPrimary(db), clock), config)
	phase.Store(1)
	sync("synced", 2)
	capacity("2026-11-02", 30, "fresh")
	var minute int
	if err := db.QueryRow("SELECT start_minutes FROM imported_events WHERE local_date='2026-11-02'").Scan(&minute); err != nil || minute != 660 {
		t.Fatalf("imported start=%d err=%v", minute, err)
	}

	lastGood := current.LastSyncAt
	clock.Advance(time.Minute)
	phase.Store(2)
	sync("stale", 2)
	capacity("2026-11-02", 30, "stale")
	placement, err := calendar.NewSQLiteRepository(db, clock).Preview(ctx, calendar.PreviewInput{
		WorkItemID: "native-task", LocalDate: "2026-11-02", StartMinutes: 660, DurationMinutes: 15,
	})
	if err != nil || placement.StartMinutes != 690 || !strings.Contains(placement.Reason, "coverage is stale") {
		t.Fatalf("stale busy time was not reserved in proposal: %+v, err=%v", placement, err)
	}
	if !current.LastSyncAt.Equal(lastGood) {
		t.Fatal("failed reset advanced last successful time")
	}
	var cursor string
	if err := db.QueryRow("SELECT sync_token FROM provider_calendar_sync WHERE connection_id=?", current.ID).Scan(&cursor); err != nil || cursor != "c2" {
		t.Fatalf("failed reset changed durable cursor, cursor=%q err=%v", cursor, err)
	}

	phase.Store(3)
	sync("reauth_required", 2)
	capacity("2026-11-02", 30, "stale")
	phase.Store(4)
	if _, err := db.Exec(`CREATE TRIGGER fail_provider_cursor BEFORE INSERT ON provider_calendar_sync BEGIN SELECT RAISE(ABORT,'synthetic cursor commit failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Sync(ctx, SyncInput{ID: current.ID, ExpectedRevision: current.Revision}); err == nil {
		t.Fatal("data and connection status committed without cursor")
	}
	capacity("2026-11-03", 1440, "stale")
	if _, err := db.Exec(`DROP TRIGGER fail_provider_cursor`); err != nil {
		t.Fatal(err)
	}
	sync("synced", 1)
	capacity("2026-11-02", 30, "fresh")
	capacity("2026-11-03", 0, "fresh")
	if _, err := service.Sync(ctx, SyncInput{ID: current.ID, ExpectedRevision: current.Revision - 1}); err == nil {
		t.Fatal("stale revision permitted a refresh")
	}
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM calendar_allocations WHERE id='native-allocation') + (SELECT COUNT(*) FROM provider_connections WHERE id='unrelated')`).Scan(&rawRows); err != nil || rawRows != 2 {
		t.Fatalf("reset changed native or unrelated facts, count=%d err=%v", rawRows, err)
	}

	current, err = service.Disconnect(ctx, SyncInput{ID: current.ID, ExpectedRevision: current.Revision})
	if err != nil {
		t.Fatal(err)
	}
	capacity("2026-11-02", 0, "disconnected")
	sync("synced", 1)
	capacity("2026-11-02", 30, "fresh")
}
