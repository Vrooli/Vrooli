package home

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	codexrollout "github.com/vrooli/vrooli/packages/codex-rollout"
)

// A usage limit is a quota stall, not a worker stall (SYSTEM.md §6): the
// account is out of quota until a reset time Codex itself wrote into the
// thread's rollout, so the commission is resumed at that time, not by
// guesswork. The reading is the rollout's newest token_count record, the
// same frames Agent Manager ingests as quota observations; the rollout is
// read because it belongs to the exact thread's own account, which an
// account-scoped observation cannot be matched to.

// QuotaClass is the recovery class of a quota stall in LAUNCH.json's
// recoveries, apart from a halt's turn-error class.
const QuotaClass = "quota"

// QuotaRule names why an entry was made: the reset time was read, or it was
// not and the capacity backoff schedule applies.
const (
	QuotaRuleReset   = "usage-limit-reset"
	QuotaRuleBackoff = "usage-limit-backoff"
)

// limitSettle is how long after the reset the resume is made: the provider
// jitters the reset by seconds and the quota is read only after it.
const limitSettle = 2 * time.Minute

// limitPolicy is the turn_errors.json class whose backoff, cap, window and
// staleness a quota stall with no known reset follows. Until the table has a
// quota class of its own, capacity (the provider cannot serve the account
// now; later it can) is the nearest.
const limitPolicy = "capacity"

// rateTail bounds how much of a rollout is read back for its newest quota
// reading: Codex repeats it on every response.
const rateTail = 4 << 20

// RateReading is the newest quota reading in a rollout.
type RateReading struct {
	// At is the reading's record time.
	At time.Time
	// ResetAt is when the last exhausted window resets; zero when no window
	// was at 100%.
	ResetAt time.Time
}

type rateWindow struct {
	UsedPercent float64 `json:"used_percent"`
	ResetsAt    int64   `json:"resets_at"`
}

type rateRecord struct {
	Timestamp string `json:"timestamp"`
	Payload   struct {
		Type       string `json:"type"`
		RateLimits *struct {
			Primary   *rateWindow `json:"primary"`
			Secondary *rateWindow `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

// readRateLimits reads the newest token_count record of the rollout at path
// that carries a quota window, within its last rateTail bytes. A record with
// no window (another limit id, such as "premium") is skipped.
func readRateLimits(path string) (RateReading, error) {
	f, err := os.Open(path)
	if err != nil {
		return RateReading{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return RateReading{}, err
	}
	start := max(info.Size()-rateTail, 0)
	data := make([]byte, info.Size()-start)
	if _, err := f.ReadAt(data, start); err != nil && err != io.EOF {
		return RateReading{}, err
	}
	lines := bytes.Split(data, []byte("\n"))
	if start > 0 {
		lines = lines[1:] // the first line is cut
	}
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		if !bytes.Contains(line, []byte(`"token_count"`)) || !bytes.Contains(line, []byte(`"rate_limits"`)) {
			continue
		}
		var rec rateRecord
		if json.Unmarshal(line, &rec) != nil || rec.Payload.Type != "token_count" || rec.Payload.RateLimits == nil {
			continue
		}
		windows := []*rateWindow{rec.Payload.RateLimits.Primary, rec.Payload.RateLimits.Secondary}
		out, seen := RateReading{}, false
		out.At, _ = time.Parse(time.RFC3339Nano, rec.Timestamp)
		for _, w := range windows {
			if w == nil {
				continue
			}
			seen = true
			if reset := time.Unix(w.ResetsAt, 0).UTC(); w.UsedPercent >= 100 && w.ResetsAt > 0 && reset.After(out.ResetAt) {
				out.ResetAt = reset
			}
		}
		if seen {
			return out, nil
		}
	}
	return RateReading{}, fmt.Errorf("no quota reading in the last %d bytes of %s", rateTail, path)
}

// Limit is why a limited commission's goal stopped and when the desk resumes
// it. It is set for a goal Codex marked usage_limited or budget_limited; a
// goal blocked for a reason the desk cannot read stays limited without one.
type Limit struct {
	// Status is the goal status: usage_limited or budget_limited.
	Status string
	// TurnID and At are the turn the limit ended and when; At is the
	// rollout's last write when the newest turn did not end on the limit.
	TurnID string
	At     time.Time
	Source string
	// ResetAt is the reset time the rollout's quota reading gives; zero when
	// it gives none (Basis then is the backoff schedule).
	ResetAt time.Time
	// Attempts counts the desk's resumes recorded since this limit began.
	Attempts    int
	MaxAttempts int
	// Plan is resume at Due, or escalate with why.
	Plan      codexrollout.Plan
	Escalated bool
	// Last is the newest recovery entry for this limit, nil when none.
	Last       *RecoveryEntry
	lastResume time.Time
}

// usageLimitInfo is codex_error_info of a turn that ended on the usage limit.
const usageLimitInfo = "usage_limit_exceeded"

// limit reads why a limited goal stopped and plans its resume; nil when the
// goal is not limited by usage or budget.
func (c *Commission) limit(env deriveEnv) *Limit {
	s := c.Session
	if s == nil || (s.GoalStatus != "usage_limited" && s.GoalStatus != "budget_limited") {
		return nil
	}
	l := &Limit{Status: s.GoalStatus}
	if rollout, ok := rolloutFor(env.codexDir, s.SessionID, s.ThreadID); ok {
		l.Source, l.At = rollout.Path, rollout.Modified
		if o, err := env.lastTurn(rollout.Path); err == nil {
			l.TurnID = o.TurnID
			if o.EndedOnError() && o.Error.Info == usageLimitInfo {
				l.At = o.At
			}
		}
		if r, err := env.rateLimits(rollout.Path); err == nil {
			l.ResetAt = r.ResetAt
		}
	}
	l.plan(c, env)
	return l
}

// plan decides the resume: at the reset time when it is known, else by the
// capacity backoff schedule; escalated when the desk may not or cannot.
func (l *Limit) plan(c *Commission, env deriveEnv) {
	escalate := func(format string, args ...any) {
		l.Plan = codexrollout.Plan{Action: codexrollout.ActionEscalate, Attempt: l.Attempts, Escalation: fmt.Sprintf(format, args...)}
	}
	var policy *codexrollout.Recovery
	if env.turnErrors != nil {
		for i := range env.turnErrors.Classes {
			if class := &env.turnErrors.Classes[i]; class.ID == limitPolicy {
				policy = &class.Recovery
			}
		}
	}
	if policy == nil {
		escalate("the turn-error table has no %q class to take the backoff from", limitPolicy)
		return
	}
	l.MaxAttempts = policy.MaxAttempts
	l.account(c.Launch, env.now, time.Duration(policy.Window))
	switch {
	case l.Status == "budget_limited":
		// A quota resets by itself; a goal's own budget does not, and resuming it overrides what someone set.
		escalate("the goal's own token budget is spent, which no reset lifts; the steward decides whether to raise it, resume or stop")
	case l.pausedSince(c.Launch):
		escalate("it was paused or stopped through the desk after the limit; the desk does not resume what a person paused")
	case l.At.IsZero():
		escalate("its rollout cannot be read, so when it was limited is unknown")
	case !c.AllowanceEnd.Known:
		escalate("its allowance is unknown (%s), so it is not resumed automatically", c.AllowanceEnd.Reason)
	case l.Attempts >= policy.MaxAttempts:
		escalate("resumed %d of %d times since the limit began and the goal is limited again", l.Attempts, policy.MaxAttempts)
	default:
		due := l.At.Add(time.Duration(policy.Backoff[min(l.Attempts, len(policy.Backoff)-1)]))
		if !l.ResetAt.IsZero() {
			due = l.ResetAt.Add(limitSettle)
		} else if age := env.now.Sub(l.At); age > time.Duration(policy.StaleAfter) {
			escalate("limited for %s with no reset time in the rollout (resume unknown), past the %s the backoff schedule is followed", age.Round(time.Minute), time.Duration(policy.StaleAfter))
			return
		}
		if l.Attempts > 0 {
			due = laterOf(due, l.lastResume.Add(time.Duration(policy.Backoff[min(l.Attempts-1, len(policy.Backoff)-1)])))
		}
		if !c.AllowanceEnd.Value.After(due) {
			escalate("the limit lifts at %s, after its allowance ends at %s; the steward relaunches it", due.UTC().Format("2006-01-02 15:04Z"), c.AllowanceEnd.Value.UTC().Format("2006-01-02 15:04Z"))
			return
		}
		l.Plan = codexrollout.Plan{Action: codexrollout.ActionResume, Attempt: l.Attempts + 1, Due: due}
	}
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// account reads this limit's recovery history from LAUNCH.json: the desk's
// quota resumes since the limit began, within the policy's window; an
// escalation for this turn.
func (l *Limit) account(record *LaunchRecord, now time.Time, window time.Duration) {
	if record == nil {
		return
	}
	for i := range record.Recoveries {
		r := &record.Recoveries[i]
		if r.Class != QuotaClass || !r.At.After(l.At) {
			continue
		}
		if r.Action == codexrollout.ActionResume && r.At.After(now.Add(-window)) {
			l.Attempts++
			l.lastResume = r.At
		}
		l.Last = r
		if r.Action == codexrollout.ActionEscalate && r.TurnID == l.TurnID {
			l.Escalated = true
		}
	}
}

// pausedSince reports whether a pause or stop was made through the desk after
// the limit began: someone meant it to stay stopped.
func (l *Limit) pausedSince(record *LaunchRecord) bool {
	if record == nil {
		return false
	}
	for _, e := range record.Controls {
		if e.At.After(l.At) && (e.Action == "pause" || e.Action == "stop" || e.Action == "auto-pause") {
			return true
		}
	}
	return false
}

// Said is the limit in one line, for the state's rule.
func (l *Limit) Said() string {
	switch {
	case l.Plan.Action == codexrollout.ActionResume && !l.ResetAt.IsZero():
		return fmt.Sprintf("quota resets %s; the desk resumes it at %s", l.ResetAt.UTC().Format("2006-01-02 15:04Z"), l.Plan.Due.UTC().Format("15:04Z"))
	case l.Plan.Action == codexrollout.ActionResume:
		return fmt.Sprintf("limited (resume unknown): no reset time in its rollout; the desk tries again at %s on the capacity backoff schedule", l.Plan.Due.UTC().Format("15:04Z"))
	case l.ResetAt.IsZero() && l.Status == "usage_limited":
		return "limited (resume unknown): " + l.Plan.Escalation
	}
	return "limited: " + l.Plan.Escalation
}

// flags are the limit's lines for `now` and the steward: a limit the desk
// does not resume, or an automatic resume that is overdue. A limit the desk
// is about to resume is not flagged; nobody needs to act on it.
func (l *Limit) flags(now time.Time) []string {
	switch {
	case l.Plan.Action == codexrollout.ActionEscalate:
		return []string{fmt.Sprintf("%s; not resumed automatically: the steward decides whether to resume, relaunch or stop it", l.Said())}
	case now.After(l.Plan.Due.Add(RecoveryOverdue)):
		return []string{fmt.Sprintf("%s; the resume was due at %s and has not happened, so the desk's recovery pass may not be running", l.Said(), l.Plan.Due.UTC().Format("2006-01-02 15:04Z"))}
	}
	return nil
}
