package timing

import (
	"testing"
	"time"
)

// weekdayDates returns n weekday dates ending before asOf (2026-12-18 is a Friday).
func weekdayDates(n int) []string {
	var dates []string
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	for len(dates) < n {
		if GroupOfWeekday(day.Weekday()) == Weekday {
			dates = append(dates, day.Format(time.DateOnly))
		}
		day = day.AddDate(0, 0, -1)
	}
	return dates
}

func dinners(minutes ...int) []Observation {
	dates := weekdayDates(len(minutes))
	result := make([]Observation, len(minutes))
	for i, minute := range minutes {
		result[i] = Observation{Activity: Eat, Slot: "Dinner", Date: dates[i], Minute: minute}
	}
	return result
}

func TestLearnUsesDefaultsBeforeEvidence(t *testing.T) {
	profile := Learn(nil, "2026-12-19")
	dinner := profile.Window(Key{Eat, "dinner", Weekday})
	if dinner.Basis != BasisDefault || dinner.Start != 18*60 || dinner.End != 19*60+30 || dinner.Strength != defaultStrength {
		t.Fatalf("default dinner = %+v", dinner)
	}
	if got := dinner.Explain(); got != "18:00–19:30 until I learn your weekday dinners" {
		t.Fatalf("explain = %q", got)
	}
	cook := profile.Window(Key{Cook, "dinner", Weekday})
	if cook.Basis != BasisDerived || cook.End != dinner.End-nominalReadyMinutes {
		t.Fatalf("cook without records should end when dinner does, minus cooking time: %+v", cook)
	}
	if len(profile.Windows()) != len(slotOrder)*len(DayGroups)*len(Activities) {
		t.Fatalf("profile should cover every slot, group and activity")
	}
}

func TestEvidenceMovesNarrowsAndStrengthensTheWindow(t *testing.T) {
	few := Learn(dinners(18*60+30, 18*60+35, 18*60+25), "2026-12-19").Window(Key{Eat, "dinner", Weekday})
	many := Learn(dinners(18*60+30, 18*60+35, 18*60+25, 18*60+30, 18*60+40, 18*60+20, 18*60+30, 18*60+35, 18*60+25), "2026-12-19").Window(Key{Eat, "dinner", Weekday})
	for _, window := range []Window{few, many} {
		if window.Basis != BasisLearned || window.Start > 18*60+30 || window.End < 18*60+30 {
			t.Fatalf("window should contain the usual time: %+v", window)
		}
	}
	if !(many.End-many.Start < few.End-few.Start && few.End-few.Start < 90) {
		t.Fatalf("more evidence should narrow the window: few=%+v many=%+v", few, many)
	}
	if !(many.Strength > few.Strength && few.Strength > defaultStrength) {
		t.Fatalf("strength should grow with evidence: few=%v many=%v", few.Strength, many.Strength)
	}
	if got := many.Explain(); got != "usually "+Clock(many.Start)+"–"+Clock(many.End)+" on weekdays, from 9 dinners" {
		t.Fatalf("explain = %q", got)
	}
	if many.Start != 18*60+10 || many.End != 19*60 {
		t.Fatalf("nine dinners around 18:30 = %s–%s", Clock(many.Start), Clock(many.End))
	}
}

func TestScatteredRecordsStayWeak(t *testing.T) {
	steady := Learn(dinners(18*60, 18*60+10, 18*60+5, 18*60, 18*60+10, 18*60+5), "2026-12-19").Window(Key{Eat, "dinner", Weekday})
	scattered := Learn(dinners(16*60+30, 21*60+30, 17*60, 22*60, 19*60, 20*60+30), "2026-12-19").Window(Key{Eat, "dinner", Weekday})
	if scattered.Strength >= steady.Strength || scattered.End-scattered.Start <= steady.End-steady.Start {
		t.Fatalf("inconsistent records should give a wider, weaker window: steady=%+v scattered=%+v", steady, scattered)
	}
}

func TestFewGroupRecordsBorrowTheWholeWeek(t *testing.T) {
	records := dinners(19*60, 19*60+10, 19*60+5)
	records = append(records, Observation{Activity: Eat, Slot: "dinner", Date: "2026-12-13", Minute: 19 * 60}) // Sunday
	weekend := Learn(records, "2026-12-19").Window(Key{Eat, "dinner", Weekend})
	if weekend.Basis != BasisPooled || weekend.Samples != 4 {
		t.Fatalf("weekend with one record should pool the week: %+v", weekend)
	}
	if got := weekend.Explain(); got != "usually "+Clock(weekend.Start)+"–"+Clock(weekend.End)+", from 4 dinners across the week" {
		t.Fatalf("explain = %q", got)
	}
}

func TestLateDinnersAfterMidnightStayInTheEvening(t *testing.T) {
	window := Learn(dinners(23*60+50, 10, 23*60+40, 20, 23*60+55, 5), "2026-12-19").Window(Key{Eat, "dinner", Weekday})
	if window.Start < 21*60 {
		t.Fatalf("records around midnight should not drag dinner to the morning: %s–%s", Clock(window.Start), Clock(window.End))
	}
}

func TestOldAndInvalidRecordsAreIgnored(t *testing.T) {
	records := []Observation{
		{Activity: Eat, Slot: "dinner", Date: "2026-01-02", Minute: 17 * 60},       // outside the lookback
		{Activity: Eat, Slot: "dinner", Date: "2026-12-25", Minute: 17 * 60},       // after asOf
		{Activity: Eat, Slot: "elevenses", Date: "2026-12-17", Minute: 11 * 60},    // not a learned slot
		{Activity: Eat, Slot: "dinner", Date: "2026-12-17", Minute: minutesPerDay}, // not a minute of the day
	}
	if window := Learn(records, "2026-12-19").Window(Key{Eat, "dinner", Weekday}); window.Basis != BasisDefault {
		t.Fatalf("no usable record should keep the default: %+v", window)
	}
}

func TestCookRecordsWinOverDerivedWindows(t *testing.T) {
	var records []Observation
	for _, date := range weekdayDates(6) {
		records = append(records,
			Observation{Activity: Eat, Slot: "dinner", Date: date, Minute: 19 * 60},
			Observation{Activity: Cook, Slot: "dinner", Date: date, Minute: 17*60 + 30})
	}
	profile := Learn(records, "2026-12-19")
	cook := profile.Preferred(Cook, "dinner", "2026-12-21", 30)
	if cook.Basis != BasisLearned || cook.Start > 17*60+30 || cook.End < 17*60+30 {
		t.Fatalf("cook records should set the cook window: %+v", cook)
	}
	prep := profile.Preferred(Prep, "dinner", "2026-12-21", 60)
	eat := profile.Window(Key{Eat, "dinner", Weekday})
	if prep.Basis != BasisDerived || prep.End != eat.End-60 || prep.Strength >= eat.Strength {
		t.Fatalf("prep without records should finish when dinner usually starts: prep=%+v eat=%+v", prep, eat)
	}
}

func TestDefaultEatenMinute(t *testing.T) {
	zone := time.FixedZone("UTC-5", -5*3600)
	cases := []struct {
		name   string
		slot   string
		date   string
		logged time.Time
		want   int
		ok     bool
	}{
		{"logged during dinner", "dinner", "2026-12-18", time.Date(2026, 12, 18, 18, 42, 0, 0, zone), 18*60 + 42, true},
		{"logged the next morning", "dinner", "2026-12-18", time.Date(2026, 12, 19, 8, 0, 0, 0, zone), 0, false},
		{"breakfast logged at night", "breakfast", "2026-12-18", time.Date(2026, 12, 18, 21, 0, 0, 0, zone), 0, false},
		{"snack any time that day", "snack", "2026-12-18", time.Date(2026, 12, 18, 22, 15, 0, 0, zone), 22*60 + 15, true},
		{"no capture time", "lunch", "2026-12-18", time.Time{}, 0, false},
	}
	for _, tc := range cases {
		got, ok := DefaultEatenMinute(tc.slot, tc.date, tc.logged)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %d %v, want %d %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}
