package home

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A usage limit is read from a real rollout: the three records that ended
// thread 01a08790 on 2026-09-10 (the account's weekly window at 100%, the
// "premium" record with no window Codex wrote after it, and the task_complete
// that carries usage_limit_exceeded), kept in testdata/. Only their times are
// moved to the test's clock: every record to limitedAt, the window's reset to
// resetAt (zero keeps the real reset out of the picture by dropping the
// windows, as a rollout whose reading was lost).
func usageLimitRollout(t *testing.T, limitedAt, resetAt time.Time) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "rollout-usage-limit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	data = regexp.MustCompile(`"timestamp":"[^"]+"`).ReplaceAll(data, []byte(`"timestamp":"`+limitedAt.UTC().Format(time.RFC3339Nano)+`"`))
	if resetAt.IsZero() {
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		return []byte(lines[len(lines)-2] + "\n" + lines[len(lines)-1] + "\n") // premium record, task_complete
	}
	return regexp.MustCompile(`"resets_at":\d+`).ReplaceAll(data, []byte(fmt.Sprintf(`"resets_at":%d`, resetAt.Unix())))
}

func limitedCommission(t *testing.T, f *fixture, status string, rollout []byte, launch string) *Commission {
	t.Helper()
	f.blockedWindow(t, status, rollout)
	f.touch(t, filepath.Join("cohorts", p3, "README.md"), base.Add(30*time.Minute)) // the manager worked: no dead-window flag
	if launch != "" {
		writeFile(t, filepath.Join(f.research, "cohorts", p3, LaunchFile), launch)
	}
	return f.snapshot(t, Options{}).Commission(p3)
}

func quotaLaunch(entries string) string {
	return `{"schema":"research-desk.launch/v1","commission_id":"` + p3 + `","launched_by":"desk","web_console_session_id":"s","thread_id":"t","steps":[],"controls":[],"recoveries":[` + entries + `]}`
}

func TestAUsageLimitResumesAtTheResetTimeCodexWroteNotBefore(t *testing.T) {
	f := newFixture(t)
	now := f.clock.Now()
	reset := now.Add(3 * time.Hour)
	c := limitedCommission(t, f, "usage_limited", usageLimitRollout(t, now.Add(-time.Minute), reset), "")
	l := c.Limit
	if c.State != StateLimited || l == nil || !l.ResetAt.Equal(reset.Truncate(time.Second)) {
		t.Fatalf("state %s limit %+v: the reset time is the window at 100%%, skipping the later record with no window", c.State, l)
	}
	if l.Plan.Action != "resume" || !l.Plan.Due.Equal(l.ResetAt.Add(limitSettle)) || l.TurnID == "" {
		t.Fatalf("resume at the reset plus the settle time: %+v", l.Plan)
	}
	if !strings.Contains(c.StateRule, "goal usage_limited") || !strings.Contains(c.StateRule, "the desk resumes it at") {
		t.Fatalf("the state's rule says when it resumes: %q", c.StateRule)
	}
	if len(c.Flags) != 0 {
		t.Fatalf("a limit the desk will resume is not flagged: %q", c.Flags)
	}
	// Past the reset the resume is due, and a late pass is flagged like a late halt.
	f.clock.Advance(3*time.Hour + limitSettle)
	if due := f.snapshot(t, Options{}).Commission(p3).Limit; due.Plan.Action != "resume" || f.clock.Now().Before(due.Plan.Due) {
		t.Fatalf("due after the reset: %+v at %s", due.Plan, f.clock.Now())
	}
	f.clock.Advance(RecoveryOverdue + time.Minute)
	if flags := strings.Join(f.snapshot(t, Options{}).Commission(p3).Flags, "\n"); !strings.Contains(flags, "has not happened") {
		t.Fatalf("an overdue quota resume is flagged: %q", flags)
	}
}

func TestAUsageLimitWithNoResetTimeFollowsTheBackoffThenSaysResumeUnknown(t *testing.T) {
	f := newFixture(t)
	now := f.clock.Now()
	c := limitedCommission(t, f, "usage_limited", usageLimitRollout(t, now.Add(-time.Minute), time.Time{}), "")
	l := c.Limit
	if l == nil || !l.ResetAt.IsZero() || l.Plan.Action != "resume" || !l.Plan.Due.Equal(l.At.Add(10*time.Minute)) {
		t.Fatalf("no reset: the capacity schedule's first backoff (10m) from the limit: %+v", l)
	}
	if !strings.Contains(c.StateRule, "limited (resume unknown)") || len(c.Flags) != 0 {
		t.Fatalf("visibly limited, still resumed by the schedule: %q %q", c.StateRule, c.Flags)
	}
	// Past the capacity class's stale_after (2h) nobody has resumed it: the steward is told.
	f.clock.Advance(3 * time.Hour)
	c = f.snapshot(t, Options{}).Commission(p3)
	if c.Limit.Plan.Action != "escalate" || !strings.Contains(strings.Join(c.Flags, "\n"), "limited (resume unknown)") {
		t.Fatalf("a limit with no reset time escalates once the schedule is stale: %+v %q", c.Limit.Plan, c.Flags)
	}
}

func TestTheDeskResumesOnlyWhatQuotaStoppedAndNeverPastItsCaps(t *testing.T) {
	f := newFixture(t)
	now := f.clock.Now()
	limited := now.Add(-time.Minute)
	resumed := func(at time.Time) string {
		return `{"at":"` + at.UTC().Format(time.RFC3339) + `","turn_id":"x","class":"quota","rule":"usage-limit-reset","action":"resume","attempt":1,"outcome":"typed /goal resume, but the goal is still usage_limited"}`
	}
	cases := []struct {
		name, status string
		reset        time.Duration
		launch       string
		wantAction   string
		wantWhy      string
	}{
		{"a goal's own budget is not a quota", "budget_limited", time.Hour, "", "escalate", "token budget is spent"},
		{"paused through the desk after the limit", "usage_limited", time.Hour,
			`{"schema":"research-desk.launch/v1","commission_id":"` + p3 + `","launched_by":"desk","steps":[],"controls":[{"action":"pause","at":"` + now.Add(-30*time.Second).UTC().Format(time.RFC3339) + `"}]}`,
			"escalate", "does not resume what a person paused"},
		{"the limit lifts after the allowance ends", "usage_limited", 30 * time.Hour, "", "escalate", "after its allowance ends"},
		{"three resumes since the limit began", "usage_limited", -time.Hour,
			quotaLaunch(resumed(limited.Add(10*time.Second)) + "," + resumed(limited.Add(20*time.Second)) + "," + resumed(limited.Add(30*time.Second))),
			"escalate", "resumed 3 of 3 times"},
		{"one resume that failed: the next waits its backoff", "usage_limited", -time.Hour,
			quotaLaunch(resumed(now.Add(-time.Minute + time.Second))), "resume", "9m"},
		{"a resume from before this limit is not counted", "usage_limited", -time.Hour,
			quotaLaunch(resumed(limited.Add(-5 * time.Hour))), "resume", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			c := limitedCommission(t, f, tc.status, usageLimitRollout(t, limited, now.Add(tc.reset)), tc.launch)
			if c.Limit == nil || c.Limit.Plan.Action != tc.wantAction || (tc.wantAction == "escalate" && !strings.Contains(c.Limit.Plan.Escalation, tc.wantWhy)) {
				t.Fatalf("plan %+v", c.Limit)
			}
			if tc.wantWhy == "9m" && c.Limit.Plan.Due.Sub(now) < 9*time.Minute {
				t.Fatalf("the next resume waits the 10m backoff after the failed one, due in %s", c.Limit.Plan.Due.Sub(now))
			}
			if tc.wantAction == "escalate" && !strings.Contains(strings.Join(c.Flags, "\n"), "the steward decides") {
				t.Fatalf("an escalation must reach the steward: %q", c.Flags)
			}
		})
	}
}

// After the 2026-12 host restart no window was open for any commission. One
// whose goal was running and that nothing ended is recoverable, listed with a
// flag for the steward; a paused one, an ended one and one an operator
// stopped are not.
func TestAStoppedCommissionNothingEndedIsRecoverableForTheSteward(t *testing.T) {
	cases := []struct {
		name   string
		status string
		launch string
		want   bool
	}{
		{"goal was active", "active", "", true},
		{"goal was usage limited", "usage_limited", "", true},
		{"goal was paused by someone", "paused", "", false},
		{"goal complete", "complete", "", false},
		{"stopped through the desk", "active", `{"schema":"research-desk.launch/v1","commission_id":"` + p3 + `","launched_by":"desk","steps":[],"controls":[{"action":"stop","at":"2026-11-10T13:00:00Z","outcome":"window stopped"}]}`, false},
		{"a later launch replaced it", "active", `{"schema":"research-desk.launch/v1","commission_id":"` + p3 + `","launched_by":"desk","steps":[],"controls":[],"superseded_by":"programme-four-20261112"}`, false},
		{"Agent Manager runs it", "active", `{"schema":"research-desk.launch/v1","commission_id":"` + p3 + `","launched_by":"desk","manager_runtime":"agent-manager","steps":[],"controls":[]}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.codexHome(t, "s", []goalRow{{"t", f.programmeThreeGoal(), tc.status, base}}, nil) // no window: the host restarted
			if tc.launch != "" {
				writeFile(t, filepath.Join(f.research, "cohorts", p3, LaunchFile), tc.launch)
			}
			c := f.snapshot(t, Options{}).Commission(p3)
			if got := c.Recoverable != nil; got != tc.want {
				t.Fatalf("state %s recoverable %v, want %v", c.State, c.Recoverable, tc.want)
			}
			flags := strings.Join(c.Flags, "\n")
			if tc.want != strings.Contains(flags, "recoverable:") || (tc.want && !strings.Contains(flags, "does not relaunch by itself")) {
				t.Fatalf("flags %q", flags)
			}
		})
	}
}

func TestACommissionWhoseAllowanceMayHaveEndedIsNotRecoverable(t *testing.T) {
	f := newFixture(t)
	f.clock.Advance(25 * time.Hour)
	f.codexHome(t, "s", []goalRow{{"t", f.programmeThreeGoal(), "active", base}}, nil)
	if c := f.snapshot(t, Options{}).Commission(p3); c.State != StateEnded || c.Recoverable != nil {
		t.Fatalf("state %s recoverable %v: past its allowance it ended", c.State, c.Recoverable)
	}
}
