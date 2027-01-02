package integrations

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"

	_ "modernc.org/sqlite"
)

// One Google account syncs every selected calendar, keeps each calendar's
// identity on its events, and drops a calendar the owner deselects.
func TestProviderRefreshSyncsEverySelectedCalendar(t *testing.T) {
	ctx := t.Context()
	clock := schedule.NewFake(time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	var familySelected atomic.Bool
	familySelected.Store(true)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/users/me/calendarList":
			fmt.Fprintf(w, `{"items":[
				{"id":"work","summary":"Work","primary":true,"accessRole":"owner"},
				{"id":"family","summary":"Family","accessRole":"reader","selected":%t},
				{"id":"holidays","summary":"Holidays","accessRole":"reader"}]}`, familySelected.Load())
		case "/calendars/work/events":
			fmt.Fprint(w, `{"items":[{"id":"standup","status":"confirmed","summary":"Standup","location":"Room 4","htmlLink":"https://www.google.com/calendar/event?eid=1",
				"start":{"dateTime":"2026-12-02T11:00:00Z"},"end":{"dateTime":"2026-12-02T11:30:00Z"}}],"nextSyncToken":"work-1"}`)
		case "/calendars/family/events":
			fmt.Fprint(w, `{"items":[{"id":"pickup","status":"confirmed","summary":"Pickup","start":{"dateTime":"2026-12-02T15:00:00Z"},"end":{"dateTime":"2026-12-02T16:00:00Z"}}],"nextSyncToken":"family-1"}`)
		default:
			t.Errorf("unexpected provider read %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(provider.Close)
	adapter := NewGoogleAdapter(provider.Client(), "disposable-token")
	adapter.baseURL = provider.URL
	config := ProviderConfig{
		Enabled: func(context.Context) bool { return true }, Now: clock.Now,
		Open:     func(context.Context) (CalendarProvider, error) { return adapter, nil },
		Location: func(context.Context) (*time.Location, error) { return time.UTC, nil },
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "owner.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(Schema() + calendar.Schema())
	require.NoError(t, err)
	service := NewProviderService(NewSQLiteRepository(database.NewFromPrimary(db), clock), config)

	require.NoError(t, service.RefreshIfDue(ctx))
	events := func() map[string][3]string {
		rows, err := db.Query(`SELECT calendar_id,title,location,link FROM imported_events WHERE status='active'`)
		require.NoError(t, err)
		defer rows.Close()
		out := map[string][3]string{}
		for rows.Next() {
			var calendarID, title, place, link string
			require.NoError(t, rows.Scan(&calendarID, &title, &place, &link))
			out[title] = [3]string{calendarID, place, link}
		}
		return out
	}
	require.Equal(t, map[string][3]string{
		"Standup": {"work", "Room 4", "https://www.google.com/calendar/event?eid=1"},
		"Pickup":  {"family", "", ""},
	}, events(), "the primary and selected calendars sync; the unselected one does not")
	var calendars, counted int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM provider_calendars`).Scan(&calendars))
	require.NoError(t, db.QueryRow(`SELECT calendar_count FROM provider_connections`).Scan(&counted))
	require.Equal(t, 2, calendars)
	require.Equal(t, 2, counted)

	familySelected.Store(false)
	clock.Advance(refreshInterval + time.Second)
	require.NoError(t, service.RefreshIfDue(ctx))
	require.Equal(t, map[string][3]string{"Standup": {"work", "Room 4", "https://www.google.com/calendar/event?eid=1"}}, events(),
		"a deselected calendar's events leave with it")
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM provider_calendars`).Scan(&calendars))
	require.Equal(t, 1, calendars)
}
