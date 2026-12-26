package launch

import (
	"context"
	"errors"
	"fmt"
	"time"

	codexrollout "github.com/vrooli/vrooli/packages/codex-rollout"

	"research-desk/internal/home"
)

// RecoverEvery is the interval between recovery passes. The shortest
// backoff in turn_errors.json is a minute.
const RecoverEvery = time.Minute

// RunRecovery runs a recovery pass every interval until ctx ends.
func (s *Service) RunRecovery(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		for _, line := range s.Recover(ctx) {
			s.Logger.Printf("recovery: %s", line)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// pending is the one act the recovery pass may owe a commission: resume a
// halted goal (a turn error) or a limited one (a quota stall), or escalate it.
// The two differ in what they record, not in how they are carried out.
type pending struct {
	turnID, class, rule string
	plan                codexrollout.Plan
	escalated           bool
	maxAttempts         int
}

func pendingOf(c *home.Commission) *pending {
	switch {
	case c.State == home.StateHalted && c.Halt != nil:
		h := c.Halt
		return &pending{turnID: h.TurnID, class: h.Class, rule: h.Rule, plan: h.Plan, escalated: h.Escalated, maxAttempts: h.Recovery.MaxAttempts}
	case c.State == home.StateLimited && c.Limit != nil:
		l := c.Limit
		rule := home.QuotaRuleBackoff
		if !l.ResetAt.IsZero() {
			rule = home.QuotaRuleReset
		}
		return &pending{turnID: l.TurnID, class: home.QuotaClass, rule: rule, plan: l.Plan, escalated: l.Escalated, maxAttempts: l.MaxAttempts}
	}
	return nil
}

// Recover is one pass over the halted and quota-limited commissions (SYSTEM.md
// §6): one whose plan is resume and whose resume is due gets /goal resume
// typed into its own thread, and one whose plan is escalate gets its
// escalation recorded once. Every act is a LAUNCH.json recovery entry. Each
// commission is re-read under its claim before anything is typed, so an act
// is never repeated for a halt or limit that changed or was already answered.
// It returns one line per act.
func (s *Service) Recover(ctx context.Context) []string {
	if err := s.Writer.Held(); err != nil {
		return nil
	}
	snap, err := s.Reader.Snapshot(ctx, home.Options{})
	if err != nil {
		return []string{"pass skipped: " + err.Error()}
	}
	var out []string
	for _, c := range snap.Commissions {
		p := pendingOf(c)
		if p == nil {
			continue
		}
		due := p.plan.Action == codexrollout.ActionResume && !snap.Now.Before(p.plan.Due)
		escalate := p.plan.Action == codexrollout.ActionEscalate && !p.escalated
		if !due && !escalate {
			continue
		}
		if line := s.recoverOne(ctx, c.ID, p); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// recoverOne acts on one pending act seen in the pass's snapshot, after
// re-reading the commission under its claim.
func (s *Service) recoverOne(ctx context.Context, id string, seen *pending) string {
	if !s.claim(id) {
		return ""
	}
	defer s.release(id)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), controlTime)
	defer cancel()
	_, c, err := s.find(ctx, id)
	if err != nil {
		return id + ": not re-read: " + err.Error()
	}
	p := pendingOf(c)
	now := s.Clock.Now().UTC()
	if p == nil || p.turnID != seen.turnID || p.class != seen.class || p.plan.Action != seen.plan.Action || p.plan.Attempt != seen.plan.Attempt {
		return ""
	}
	record := launchRecord(c)
	if record.ManagerRuntime == agentManagerRuntime && p.plan.Action == codexrollout.ActionResume {
		return id + ": recovery needs Agent Manager control"
	}
	t := targetOf(c)
	entry := home.RecoveryEntry{At: now, TurnID: p.turnID, Class: p.class, Rule: p.rule, Action: p.plan.Action}
	switch {
	case p.plan.Action == codexrollout.ActionEscalate && !p.escalated:
		entry.Outcome = "escalated to the steward: " + p.plan.Escalation
	case p.plan.Action == codexrollout.ActionResume && !now.Before(p.plan.Due):
		entry.Attempt = p.plan.Attempt
		status, rerr := s.Launcher.Resume(ctx, t)
		entry.GoalStatus = status
		switch {
		case rerr == nil && (status == "blocked" || status == "paused" || status == "usage_limited" || status == "budget_limited"):
			entry.Outcome = fmt.Sprintf("typed /goal resume (attempt %d of %d), but the goal is still %s", p.plan.Attempt, p.maxAttempts, status)
		case rerr == nil:
			entry.Outcome = fmt.Sprintf("resumed (attempt %d of %d); goal %s", p.plan.Attempt, p.maxAttempts, orUnknown(status))
		case errors.Is(rerr, ErrNotReady):
			entry.Outcome = fmt.Sprintf("not resumed (attempt %d of %d): %v", p.plan.Attempt, p.maxAttempts, rerr)
		default:
			entry.Outcome = fmt.Sprintf("resume failed (attempt %d of %d): %v", p.plan.Attempt, p.maxAttempts, rerr)
		}
	default:
		return ""
	}
	fillTarget(record, t)
	record.Recoveries = append(record.Recoveries, entry)
	if _, err := s.Writer.WriteLaunch(id, record); err != nil {
		return fmt.Sprintf("%s: %s, but LAUNCH.json was not written: %v", id, entry.Outcome, err)
	}
	return fmt.Sprintf("%s: %s at %s: %s", id, p.class, now.Format("2006-01-02 15:04Z"), entry.Outcome)
}

func orUnknown(s string) string {
	if s == "" {
		return "status unknown"
	}
	return s
}
