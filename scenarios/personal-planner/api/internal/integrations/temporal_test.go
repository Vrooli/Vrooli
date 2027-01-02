package integrations

import (
	"slices"
	"testing"
	"time"
)

func TestGoogleProviderProjectionUsesWorkspaceCivilTime(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	window := CalendarWindow{
		Start: time.Date(2026, 1, 1, 0, 0, 0, 0, loc),
		End:   time.Date(2027, 1, 1, 0, 0, 0, 0, loc),
	}
	cases := []struct {
		name, start, end string
		want             []daySlice
	}{
		{"midnight", "2026-02-04T04:45:00Z", "2026-02-04T05:10:00Z", []daySlice{{"2026-02-03", 1425, 15}, {"2026-02-04", 0, 10}}},
		{"fall back", "2026-11-01T05:55:00Z", "2026-11-01T06:05:00Z", []daySlice{{"2026-11-01", 115, 5}, {"2026-11-01", 60, 5}}},
		{"spring forward", "2026-03-08T06:55:00Z", "2026-03-08T07:05:00Z", []daySlice{{"2026-03-08", 115, 5}, {"2026-03-08", 180, 5}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start, err := time.Parse(time.RFC3339, tc.start)
			if err != nil {
				t.Fatal(err)
			}
			end, err := time.Parse(time.RFC3339, tc.end)
			if err != nil {
				t.Fatal(err)
			}
			got := eventDays(ImportedEvent{StartAt: start, EndAt: end}, loc, window)
			if !slices.Equal(tc.want, got) {
				t.Fatalf("slices=%+v, want %+v", got, tc.want)
			}
		})
	}
}
