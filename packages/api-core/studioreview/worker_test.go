package studioreview

import (
	"context"
	"errors"
	"github.com/vrooli/api-core/hubsender"
	tr "github.com/vrooli/api-core/timerequests"
	"testing"
	"time"
)

type fake struct {
	views             map[string]tr.View
	writes, withdraws int
	notices           []hubsender.Notice
	unavailable       bool
}

func (f *fake) List(context.Context, int64) (vs []tr.View, r int64, err error) {
	if f.unavailable {
		return nil, 0, tr.ErrPlannerUnavailable
	}
	for _, v := range f.views {
		vs = append(vs, v)
	}
	return
}
func (f *fake) Upsert(_ context.Context, r tr.Request) (tr.View, error) {
	f.writes++
	v := tr.View{ExternalID: r.ExternalID, SourceRevision: r.SourceRevision, Minutes: r.Minutes, State: tr.StatePlaced, PlannerReminds: true, Placements: []tr.Placement{{Minutes: r.Minutes}}}
	f.views[r.ExternalID] = v
	return v, nil
}
func (f *fake) Withdraw(_ context.Context, id string) (tr.View, error) {
	f.withdraws++
	delete(f.views, id)
	return tr.View{}, nil
}
func (f *fake) Send(_ context.Context, n hubsender.Notice) error {
	f.notices = append(f.notices, n)
	return nil
}
func TestQueue(t *testing.T) {
	f := &fake{views: map[string]tr.View{"review-else": {ExternalID: "review-else"}}}
	w := worker{"Web Studio", "https://example.org/", f, f, ""}
	cfg := Defaults(8)
	cfg.Sessions = 2
	n := 7
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, time.Local)
	run := func() Status {
		return w.check(t.Context(), now, func(context.Context) (Settings, int, error) { return cfg, n, nil })
	}
	if st := run(); st.Minutes != 54 || st.Reminder != "planner" {
		t.Fatal(st)
	}
	run()
	if f.writes != 2 || len(f.notices) != 0 || f.withdraws != 0 {
		t.Fatal(f)
	}
	if st := w.check(t.Context(), now, func(context.Context) (Settings, int, error) { return cfg, 0, errors.New("queue unavailable") }); st.State != "error" || f.withdraws != 0 {
		t.Fatal(st)
	}
	n = 1
	if st := run(); st.Minutes != 10 || f.withdraws != 1 {
		t.Fatal(st)
	}
	id := "review-2026-12-21-1"
	f.views[id] = tr.View{ExternalID: id, State: tr.StateDeclined}
	if st := run(); st.State != "declined" || len(f.notices) != 0 {
		t.Fatal(st)
	}
	now = now.AddDate(0, 0, 1)
	if st := run(); st.State != "placed" {
		t.Fatal(st)
	}
	n = 0
	if st := run(); st.State != "idle" || f.withdraws != 2 {
		t.Fatal(st)
	}
}
func TestReminder(t *testing.T) {
	f := &fake{unavailable: true}
	w := worker{"Book Studio", "https://example.org/review", f, f, ""}
	cfg := Defaults(10)
	now := time.Date(2026, 12, 21, 9, 59, 0, 0, time.Local)
	run := func() Status {
		return w.check(t.Context(), now, func(context.Context) (Settings, int, error) { return cfg, 1, nil })
	}
	if st := run(); st.Reminder != "pending" {
		t.Fatal(st)
	}
	now = now.Add(time.Minute)
	run()
	run()
	if len(f.notices) != 1 || f.notices[0].ContextURL != w.url {
		t.Fatal(f)
	}
	now = now.AddDate(0, 0, 1)
	cfg.Notifications = false
	run()
	if len(f.notices) != 1 {
		t.Fatal(f)
	}
}
func TestLateVisitSurvivesMidnight(t *testing.T) {
	f := &fake{views: map[string]tr.View{}}
	w := worker{"Web Studio", "https://example.org", f, f, ""}
	cfg := Defaults(5)
	now := time.Date(2026, 12, 21, 11, 0, 0, 0, time.Local)
	run := func() Status {
		return w.check(t.Context(), now, func(context.Context) (Settings, int, error) { return cfg, 2, nil })
	}
	run()
	id := "review-2026-12-21-1"
	v := f.views[id]
	v.PlannerReminds = false
	v.Placements = []tr.Placement{{LocalDate: "2026-12-22", StartMinute: 780, Minutes: 10, Pinned: true}}
	f.views[id] = v
	run()
	now = now.AddDate(0, 0, 1)
	st := run()
	if st.Schedule != "2026-12-22 13:00 (10 min)" || len(f.notices) > 0 || f.writes != 1 || f.withdraws != 0 {
		t.Fatal(st, f)
	}
	now = now.Add(2 * time.Hour)
	run()
	if len(f.notices) != 1 {
		t.Fatal(f)
	}
}
