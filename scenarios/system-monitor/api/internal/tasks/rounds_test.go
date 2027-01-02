package tasks

import (
	"testing"
	"time"

	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	zone, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return zone
}

func rounds(t *testing.T, every tasksv1.RepeatRule, first time.Time, n int, skip ...time.Time) []string {
	t.Helper()
	repeat := &tasksv1.Repeat{Rule: every, TimeZone: first.Location().String()}
	for _, at := range skip {
		repeat.Skipped = append(repeat.Skipped, timestamppb.New(at))
	}
	r, err := newRule(repeat, first)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, at := range r.next(first.Add(-time.Second), n) {
		out = append(out, at.Format("Mon 2 15:04 MST"))
	}
	return out
}

// A nightly task keeps its hour on the wall when the clocks change, runs once
// on the night an hour comes twice, and still runs on the night its hour does
// not exist.
func TestRoundsKeepTheirHourWhenTheClocksChange(t *testing.T) {
	zone := mustZone(t, "America/New_York")
	for name, tc := range map[string]struct {
		first time.Time
		want  []string
	}{
		"back in November":     {time.Date(2026, 10, 31, 2, 0, 0, 0, zone), []string{"Sat 31 02:00 EDT", "Sun 1 02:00 EST", "Mon 2 02:00 EST"}},
		"an hour that repeats": {time.Date(2026, 10, 31, 1, 30, 0, 0, zone), []string{"Sat 31 01:30 EDT", "Sun 1 01:30 EDT", "Mon 2 01:30 EST"}},
		"forward in March":     {time.Date(2027, 3, 13, 3, 30, 0, 0, zone), []string{"Sat 13 03:30 EST", "Sun 14 03:30 EDT", "Mon 15 03:30 EDT"}},
		"an hour that is lost": {time.Date(2027, 3, 13, 2, 30, 0, 0, zone), []string{"Sat 13 02:30 EST", "Sun 14 03:30 EDT", "Mon 15 02:30 EDT"}},
	} {
		got := rounds(t, tasksv1.RepeatRule_REPEAT_RULE_DAILY, tc.first, 3)
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("%s: %v, want %v", name, got, tc.want)
				break
			}
		}
	}
}

func TestRoundsFollowTheRuleAndLeaveOutTheSkipped(t *testing.T) {
	zone := mustZone(t, "Europe/Amsterdam")
	friday := time.Date(2026, 6, 5, 22, 0, 0, 0, zone)
	if got := rounds(t, tasksv1.RepeatRule_REPEAT_RULE_WEEKDAYS, friday, 3); got[1] != "Mon 8 22:00 CEST" || got[2] != "Tue 9 22:00 CEST" {
		t.Errorf("weekdays = %v", got)
	}
	if got := rounds(t, tasksv1.RepeatRule_REPEAT_RULE_WEEKLY, friday, 2); got[1] != "Fri 12 22:00 CEST" {
		t.Errorf("weekly = %v", got)
	}
	if got := rounds(t, tasksv1.RepeatRule_REPEAT_RULE_DAILY, friday, 2, friday.AddDate(0, 0, 1)); got[1] != "Sun 7 22:00 CEST" {
		t.Errorf("Saturday skipped = %v", got)
	}
}
