package backupage

import (
	"testing"
	"time"
)

func TestListPutsTheAppThatWaitsLongestFirst(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	ago := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	items := []Item{
		{App: "notes", LastGood: ago(7)},
		{App: "mail", LastGood: ago(1)},
		{App: "mail", LastGood: ago(23)}, // One old item makes the app old.
		{App: "wallet"},
		{App: "photos", LastGood: ago(9)},
		{App: "photos"},
		{App: "clock", LastGood: now.Add(-3 * time.Hour)},
	}
	apps := ByApp(items)
	if got, want := List(apps, now, 9, "; "), "wallet: never; photos: 9 days, 1 of 2 items never; mail: 23 days; notes: 7 days; clock: 3 hours"; got != want {
		t.Fatalf("list = %q\nwant   %q", got, want)
	}
	if got, want := List(apps, now, 1, "; "), "wallet: never; and 4 more"; got != want {
		t.Fatalf("short list = %q, want %q", got, want)
	}
}
