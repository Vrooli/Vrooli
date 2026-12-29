package home

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetainedSupervisionDeadlineDoesNotDependOnTheManagerHeader(t *testing.T) {
	const id = "programme-three-20261111"
	f := newFixture(t)
	f.procs.window(f.codexHome(t, "s", []goalRow{{"t", f.programmeThreeGoal(), "active", base}}, nil))
	now := f.clock.Now()
	f.writeRel(t, filepath.Join("cohorts", id, StateFile),
		"Goal: active\nNext review: "+now.Add(time.Hour).Format(time.RFC3339)+"\n", now)
	f.writeRel(t, filepath.Join("cohorts", id, SupervisionFile), "owner ledger\n", now)
	due := now.Add(-time.Second)
	reader := NewReader(Config{ResearchDir: f.research, CodexDir: f.codex}, Deps{
		Clock: f.clock, Procs: f.procs,
		SupervisionReview: func(_ context.Context, dir string) (ReviewDeadline, error) {
			if dir != filepath.Join(f.research, "cohorts", id) {
				t.Fatalf("queried a home without a live ledger: %s", dir)
			}
			return ReviewDeadline{At: due, Subjects: []string{"planned-owner"}, DueSubjects: []string{"another-owner", "planned-owner"}}, nil
		},
	})
	snap, err := reader.Snapshot(context.Background(), Options{SupervisionReview: true})
	if err != nil {
		t.Fatal(err)
	}
	c := snap.Commission(id)
	if c.State != StateLive || c.Stalled || len(c.Flags) != 1 ||
		!strings.Contains(c.Flags[0], "due for another-owner, planned-owner (earliest deadline "+due.UTC().Format(time.RFC3339)+" from "+SupervisionFile+")") {
		t.Fatalf("want the retained deadline without changing manager state; state=%s stalled=%t flags=%q", c.State, c.Stalled, c.Flags)
	}
	review := c.RetainedSupervisionReview
	if review == nil || !review.Deadline.Known || !review.Deadline.Value.Equal(due) ||
		strings.Join(review.Subjects, ",") != "planned-owner" {
		t.Fatalf("next review should name only the earliest pending scope: %+v", review)
	}
}

func TestRetainedSupervisionReviewPreservesUnknownAndEmpty(t *testing.T) {
	c := &Commission{Dir: "/research/commission", State: StateLive}
	now := time.Now()
	r := &Reader{}
	r.checkSupervisionReview(context.Background(), c, now)
	if got := c.RetainedSupervisionReview.Deadline; got.Known || got.Reason == "" {
		t.Fatalf("missing ledger = %+v", got)
	}
	path := filepath.Join(c.Dir, SupervisionFile)
	c.Files = []FileFact{{Name: SupervisionFile, Path: path, Modified: now}}
	r.deps.SupervisionReview = func(context.Context, string) (ReviewDeadline, error) {
		return ReviewDeadline{}, errors.New("malformed ledger")
	}
	r.checkSupervisionReview(context.Background(), c, now)
	if got := c.RetainedSupervisionReview.Deadline; got.Known || got.Reason != "malformed ledger" || got.Source != path {
		t.Fatalf("failed query = %+v", got)
	}
	r.deps.SupervisionReview = func(context.Context, string) (ReviewDeadline, error) {
		return ReviewDeadline{}, nil
	}
	r.checkSupervisionReview(context.Background(), c, now)
	if got := c.RetainedSupervisionReview.Deadline; !got.Known || !got.Value.IsZero() || got.Source != path {
		t.Fatalf("observed empty ledger review = %+v", got)
	}
}

func TestMissedManagerReviewSurfacesDespiteFreshActivity(t *testing.T) {
	const id = "programme-three-20261111"
	f := newFixture(t)
	f.procs.window(f.codexHome(t, "s", []goalRow{{"t", f.programmeThreeGoal(), "active", base}}, nil))
	state := filepath.Join("cohorts", id, StateFile)
	due := f.clock.Now().Add(-reviewGrace - time.Minute)
	f.writeRel(t, state, "# State\n\nGoal: active\nNext review: "+due.UTC().Format("2006-01-02T15:04Z")+" (hourly)\n", due.Add(-time.Hour))
	f.touch(t, filepath.Join("cohorts", id, "README.md"), f.clock.Now().Add(-time.Minute))

	c := f.snapshot(t, Options{}).Commission(id)
	if c.State != StateLive || c.Stalled || !strings.Contains(strings.Join(c.Flags, "\n"), "manager review overdue") {
		t.Fatalf("want the missed review independently of general activity; state=%s stalled=%t flags=%q", c.State, c.Stalled, c.Flags)
	}

	// A fresh manager writes the next deadline after reviewing the retained
	// checkpoint. The old deadline in a history section cannot trigger it.
	next := f.clock.Now().Add(time.Hour)
	f.writeRel(t, state, "# State\n\nGoal: active\nNext review: "+next.UTC().Format(time.RFC3339)+"\n\n## History\nNext review: "+due.UTC().Format(time.RFC3339)+"\n", f.clock.Now())
	c = f.snapshot(t, Options{}).Commission(id)
	if len(c.Flags) != 0 {
		t.Fatalf("want no flags after the manager reviewed; got %q", c.Flags)
	}
}

func TestManagedReviewExposesMissingOrInvalidClock(t *testing.T) {
	now := time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC)
	cases := []struct {
		header, problem string
	}{
		{"Goal: active\n", ""},
		{"Goal: active\nLast sweep: 2026-12-07T04:58:00Z.\nNext review: 2026-12-07T05:58:00Z.\n", ""},
		{"Goal: active\nLast sweep: 2026-12-07T04:58:00Z\nNext review: 2026-12-07T05:58:01Z\n", "beyond the hourly sweep"},
		{"Goal: active\nLast sweep: 2026-12-07T04:58:00Z\n", "no Next review"},
		{"Goal: active\nNext review: soon\n", "timestamp with an offset"},
		{"Goal: active\nLast sweep: 2026-12-07T05:02:00Z\nNext review: 2026-12-07T05:03:00Z\n", "at or before now"},
		{"Goal: active\nLast sweep: 2026-12-07T04:58:00Z\nNext review: 2026-12-07T05:03:00Z\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.header, func(t *testing.T) {
			got := missedReview(tc.header, now)
			if tc.problem == "" && got != "" || tc.problem != "" && !strings.Contains(got, tc.problem) {
				t.Fatalf("review flag = %q, want %q", got, tc.problem)
			}
		})
	}
}

func TestMissingAssignmentDecisionHasNoReviewDeadline(t *testing.T) {
	c := &Commission{State: StateLive, Launch: &LaunchRecord{WebConsoleSessionID: "session", ThreadID: "thread"}}
	r := &Reader{}
	r.deps.SupervisionReview = func(context.Context, string) (ReviewDeadline, error) {
		return ReviewDeadline{WithoutDecision: []string{"writer (topic:audio-tools/AU1)"}}, errors.New("no observed supervision history")
	}
	r.checkSupervisionReview(context.Background(), c, time.Now())
	if c.SupervisionDue != nil || c.RetainedSupervisionReview.Deadline.Known ||
		!strings.Contains(strings.Join(c.Flags, " "), "writer (topic:audio-tools/AU1)") {
		t.Fatalf("missing coverage must remain distinct from deadlines: %+v", c)
	}
}
