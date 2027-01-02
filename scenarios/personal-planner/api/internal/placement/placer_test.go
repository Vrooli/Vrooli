package placement

import (
	"reflect"
	"testing"
)

// week builds consecutive working days from 2026-12-21 (a Monday), each
// 9:00-17:00 minus the listed busy intervals, with a full-day budget.
func week(busy map[string][]Interval) []Day {
	dates := []string{"2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24", "2026-12-25"}
	days := make([]Day, len(dates))
	for i, date := range dates {
		days[i] = Day{Date: date, Weekday: i + 1, Free: Subtract([]Interval{{540, 1020}}, busy[date]), Budget: 480}
	}
	return days
}

func blocks(bs ...Block) []Block { return bs }

func TestPlace(t *testing.T) {
	cases := []struct {
		name  string
		days  []Day
		items []Item
		want  []Result
	}{{
		name:  "earliest free slot in working hours",
		days:  week(nil),
		items: []Item{{ID: "a", Minutes: 30, NeedsMe: true}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-21", 540, 30})}},
	}, {
		name:  "counted busy time and pinned blocks are obstacles",
		days:  week(map[string][]Interval{"2026-12-21": {{540, 600}, {600, 630}}}),
		items: []Item{{ID: "a", Minutes: 45, NeedsMe: true}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-21", 630, 45})}},
	}, {
		name: "needs-me blocks are obstacles for later items; others are not",
		days: week(nil),
		items: []Item{
			{ID: "fyi", Minutes: 60, Order: 1},
			{ID: "me", Minutes: 60, NeedsMe: true, Order: 2},
			{ID: "me2", Minutes: 30, NeedsMe: true, Order: 3},
		},
		want: []Result{
			{ID: "fyi", Blocks: blocks(Block{"2026-12-21", 540, 60})},
			{ID: "me", Blocks: blocks(Block{"2026-12-21", 540, 60})},
			{ID: "me2", Blocks: blocks(Block{"2026-12-21", 600, 30})},
		},
	}, {
		name: "earlier due day goes first",
		days: week(map[string][]Interval{"2026-12-21": {{570, 1020}}}),
		items: []Item{
			{ID: "later", Minutes: 30, NeedsMe: true, Order: 1},
			{ID: "urgent", Minutes: 30, NeedsMe: true, Due: "2026-12-21", Order: 2},
		},
		want: []Result{
			{ID: "later", Blocks: blocks(Block{"2026-12-22", 540, 30})},
			{ID: "urgent", Blocks: blocks(Block{"2026-12-21", 540, 30})},
		},
	}, {
		name:  "nothing before the due day: placed after it and late",
		days:  week(map[string][]Interval{"2026-12-21": {{540, 1020}}, "2026-12-22": {{540, 1020}}}),
		items: []Item{{ID: "a", Minutes: 30, NeedsMe: true, Due: "2026-12-22"}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-23", 540, 30}), Outcome: Late}},
	}, {
		name:  "no room in the horizon",
		days:  week(nil)[:1],
		items: []Item{{ID: "a", Minutes: 600, NeedsMe: true}},
		want:  []Result{{ID: "a", Outcome: Unplaced}},
	}, {
		name:  "earliest day and time-of-day bounds",
		days:  week(nil),
		items: []Item{{ID: "a", Minutes: 30, NeedsMe: true, Earliest: "2026-12-23", NotBefore: 840, NotAfter: 900}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-23", 840, 30})}},
	}, {
		name:  "preferred window wins on the same day",
		days:  week(nil),
		items: []Item{{ID: "a", Minutes: 60, NeedsMe: true, Preferred: []Window{{StartMinute: 900, EndMinute: 1020, Strength: 1}}}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-21", 900, 60})}},
	}, {
		name:  "preferred weekday within the preference reach",
		days:  week(nil),
		items: []Item{{ID: "a", Minutes: 60, NeedsMe: true, Preferred: []Window{{Weekdays: []int{2}, StartMinute: 600, EndMinute: 720, Strength: 1}}}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-22", 600, 60})}},
	}, {
		name:  "a weak preference does not delay by days",
		days:  week(nil),
		items: []Item{{ID: "a", Minutes: 60, NeedsMe: true, Preferred: []Window{{Weekdays: []int{5}, StartMinute: 600, EndMinute: 720, Strength: 0.2}}}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-21", 540, 60})}},
	}, {
		name:  "the preference never beats the due day",
		days:  week(nil),
		items: []Item{{ID: "a", Minutes: 60, NeedsMe: true, Due: "2026-12-21", Preferred: []Window{{Weekdays: []int{2}, StartMinute: 600, EndMinute: 720, Strength: 1}}}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-21", 540, 60})}},
	}, {
		name:  "too long for any gap: split across the earliest gaps",
		days:  week(map[string][]Interval{"2026-12-21": {{600, 960}}}),
		items: []Item{{ID: "a", Minutes: 120, NeedsMe: true, Due: "2026-12-21"}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-21", 540, 60}, Block{"2026-12-21", 960, 60})}},
	}, {
		name:  "the day's budget keeps its reserve",
		days:  []Day{{Date: "2026-12-21", Weekday: 1, Free: []Interval{{540, 1020}}, Budget: 20}, {Date: "2026-12-22", Weekday: 2, Free: []Interval{{540, 1020}}, Budget: 480}},
		items: []Item{{ID: "a", Minutes: 30, NeedsMe: true}},
		want:  []Result{{ID: "a", Blocks: blocks(Block{"2026-12-22", 540, 30})}},
	}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Place(tc.days, tc.items, Settings{})
			for i := range got {
				got[i].Kept = false
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("Place()\n got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestPlaceReflowIsStable(t *testing.T) {
	cases := []struct {
		name     string
		days     []Day
		item     Item
		want     []Block
		wantKept bool
	}{{
		name:     "a valid slot is kept even when an earlier one opens",
		days:     week(nil),
		item:     Item{ID: "a", Minutes: 30, NeedsMe: true, Current: blocks(Block{"2026-12-22", 660, 30})},
		want:     blocks(Block{"2026-12-22", 660, 30}),
		wantKept: true,
	}, {
		name: "an event over the slot moves only that item",
		days: week(map[string][]Interval{"2026-12-22": {{650, 700}}}),
		item: Item{ID: "a", Minutes: 30, NeedsMe: true, Current: blocks(Block{"2026-12-22", 660, 30})},
		want: blocks(Block{"2026-12-21", 540, 30}),
	}, {
		name: "a slot that has passed moves forward",
		days: week(nil)[1:],
		item: Item{ID: "a", Minutes: 30, NeedsMe: true, Current: blocks(Block{"2026-12-21", 540, 30})},
		want: blocks(Block{"2026-12-22", 540, 30}),
	}, {
		name: "a changed length re-places",
		days: week(nil),
		item: Item{ID: "a", Minutes: 45, NeedsMe: true, Current: blocks(Block{"2026-12-22", 660, 30})},
		want: blocks(Block{"2026-12-21", 540, 45}),
	}, {
		name: "a late item moves back before its due day once time opens",
		days: week(nil),
		item: Item{ID: "a", Minutes: 30, NeedsMe: true, Due: "2026-12-21", Current: blocks(Block{"2026-12-23", 540, 30})},
		want: blocks(Block{"2026-12-21", 540, 30}),
	}, {
		name: "a slot after the new due day re-places",
		days: week(nil),
		item: Item{ID: "a", Minutes: 30, NeedsMe: true, Due: "2026-12-22", Current: blocks(Block{"2026-12-24", 540, 30})},
		want: blocks(Block{"2026-12-21", 540, 30}),
	}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Place(tc.days, []Item{tc.item}, Settings{})[0]
			if !reflect.DeepEqual(got.Blocks, tc.want) || got.Kept != tc.wantKept {
				t.Fatalf("got %+v kept=%v, want %+v kept=%v", got.Blocks, got.Kept, tc.want, tc.wantKept)
			}
		})
	}
}

func TestPlaceKeepsTheMoreUrgentItemsSlot(t *testing.T) {
	// Both items hold the same slot (the schedule shrank). The urgent one
	// keeps it; the other moves.
	days := week(map[string][]Interval{"2026-12-21": {{570, 1020}}})
	items := []Item{
		{ID: "b", Minutes: 30, NeedsMe: true, Order: 1, Current: blocks(Block{"2026-12-21", 540, 30})},
		{ID: "a", Minutes: 30, NeedsMe: true, Due: "2026-12-21", Order: 2, Current: blocks(Block{"2026-12-21", 540, 30})},
	}
	got := Place(days, items, Settings{})
	if !got[1].Kept || !reflect.DeepEqual(got[1].Blocks, blocks(Block{"2026-12-21", 540, 30})) {
		t.Fatalf("urgent item = %+v", got[1])
	}
	if got[0].Kept || !reflect.DeepEqual(got[0].Blocks, blocks(Block{"2026-12-22", 540, 30})) {
		t.Fatalf("other item = %+v", got[0])
	}
}

func TestPlaceIsDeterministic(t *testing.T) {
	days := week(map[string][]Interval{"2026-12-21": {{600, 660}}})
	items := []Item{{ID: "c", Minutes: 90, NeedsMe: true}, {ID: "a", Minutes: 30, NeedsMe: true}, {ID: "b", Minutes: 60, NeedsMe: true, Due: "2026-12-22"}}
	first := Place(days, items, Settings{})
	for range 20 {
		if again := Place(days, items, Settings{}); !reflect.DeepEqual(first, again) {
			t.Fatalf("not deterministic:\n%+v\n%+v", first, again)
		}
	}
	// The input days are not modified.
	if !reflect.DeepEqual(days, week(map[string][]Interval{"2026-12-21": {{600, 660}}})) {
		t.Fatal("Place changed its input days")
	}
}

func TestIntervalAlgebra(t *testing.T) {
	free := Subtract([]Interval{{540, 1020}}, []Interval{{600, 660}, {650, 700}})
	if want := []Interval{{540, 600}, {700, 1020}}; !reflect.DeepEqual(free, want) {
		t.Fatalf("Subtract = %v, want %v", free, want)
	}
	if got := UnionMinutes([]Interval{{0, 30}, {20, 60}, {90, 100}}); got != 70 {
		t.Fatalf("UnionMinutes = %d", got)
	}
	if start, ok := FirstFit(free, 580, 30); !ok || start != 700 {
		t.Fatalf("FirstFit = %d %v", start, ok)
	}
	if start, ok := FirstFitStepping(free, 545, 30, 15); !ok || start != 545 {
		t.Fatalf("FirstFitStepping = %d %v", start, ok)
	}
	if got := Intersect([]Interval{{500, 620}}, free); !reflect.DeepEqual(got, []Interval{{540, 600}}) {
		t.Fatalf("Intersect = %v", got)
	}
}

func TestShortenOnlyToMeetDueDate(t *testing.T) {
	const due = "2026-12-21"
	for _, tc := range []struct {
		free, minimum, want int
		outcome             Outcome
	}{
		{40, 15, 30, Placed}, {22, 15, 20, Placed}, {14, 15, 30, Late}, {22, 0, 30, Late},
	} {
		days := week(nil)
		days[0].Budget = tc.free
		item := Item{ID: "review", Due: due, NeedsMe: true, Minutes: 30, MinMinutes: tc.minimum}
		got := Place(days, []Item{item}, Settings{})[0]
		if got.Outcome != tc.outcome || len(got.Blocks) != 1 || got.Blocks[0].Minutes != tc.want {
			t.Errorf("%+v got %+v", tc, got)
		}
	}
}
