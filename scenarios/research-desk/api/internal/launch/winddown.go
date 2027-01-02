package launch

import (
	"context"
	"fmt"
	"strings"
	"time"

	"research-desk/internal/home"
	"research-desk/internal/skillscripts"
)

// Automatic wind-down is the control side of the charter's allowance end
// (SYSTEM.md §6): a manager that is still active near its allowance gets the
// same OPERATOR.md wind-down the operator would write, then, if it still has
// not stopped after the grace, the desk pauses its goal. A pause is not a
// kill: the session and every owner stay available for a resumed closeout.
const (
	WindDownEvery = time.Minute
	// WindDownLead is how early the manager gets the wind-down. It is longer
	// than the 20-minute unit wait in the current charter, so a manager
	// blocked on an owner still wakes to read it.
	WindDownLead = 30 * time.Minute
	// WindDownGrace is the wrap-up time after the allowance before the desk
	// pauses a goal that ignored the wind-down. The manager's own step 7
	// writes the closeout and pauses it in this window.
	WindDownGrace = 15 * time.Minute
	// autoPauseRetry is how soon a failed pause is tried again. A readiness
	// failure is usually a transient screen/transcript read.
	autoPauseRetry = 5 * time.Minute
)

// RunWindDown runs a wind-down pass every interval until ctx ends.
func (s *Service) RunWindDown(ctx context.Context, every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		for _, line := range s.WindDown(ctx) {
			s.Logger.Printf("wind-down: %s", line)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// WindDown gives every active manager whose allowance is near or over the
// existing wind-down control once, then pauses a goal that ignored it past
// the grace. A commission that already has a wind-down after its start, or
// an auto-pause after that wind-down, is left alone.
func (s *Service) WindDown(ctx context.Context) []string {
	if err := s.Writer.Held(); err != nil {
		return nil
	}
	snap, err := s.Reader.Snapshot(ctx, home.Options{SupervisionReview: true})
	if err != nil {
		return []string{"pass skipped: " + err.Error()}
	}
	var out []string
	check := skillscripts.CloseoutCheck{Now: snap.Now, Midpoint: true}
	for _, c := range snap.Commissions {
		if c.State == home.StateLive && c.Spec != nil && c.Spec.Closeout != "" {
			check.Commissions = append(check.Commissions, closeoutCommission(c))
		}
	}
	holds, checkErr := s.checkCloseouts(ctx, check)
	if checkErr != nil {
		out = append(out, "midpoint check unavailable: "+checkErr.Error())
	}
	byID := make(map[string]string, len(holds))
	for _, hold := range holds {
		byID[hold.CommissionID] = hold.Message
	}
	for _, c := range snap.Commissions {
		if c.State != home.StateLive {
			continue
		}
		if c.SupervisionDue != nil {
			if line := s.recordMissedReview(ctx, c.ID); line != "" {
				out = append(out, line)
			}
		}
		midpoint := byID[c.ID]
		if checkErr != nil && c.Spec != nil && c.Spec.Closeout != "" && c.Started.Known && c.Allowance > 0 &&
			!snap.Now.Before(c.Started.Value.Add(c.Allowance/2+WindDownGrace)) {
			midpoint = "exact midpoint receipt could not be checked"
		}
		if midpoint == "" && !windDownDue(c, snap.Now) {
			continue
		}
		if line := s.windDownOne(ctx, c.ID, midpoint); line != "" {
			out = append(out, line)
		}
	}
	return append(out, s.sweepCloseouts(ctx, snap)...)
}

// recordMissedReview posts the independent detector result to the exact
// manager's inbox. It does not type into or change the state of the run.
func (s *Service) recordMissedReview(ctx context.Context, id string) string {
	if !s.claim(id) {
		return ""
	}
	defer s.release(id)
	snap, err := s.Reader.Snapshot(ctx, home.Options{SupervisionReview: true, SupervisionCommission: id})
	if err != nil {
		return fmt.Sprintf("%s: review due not re-read: %v", id, err)
	}
	c := snap.Commission(id)
	if c == nil || c.State != home.StateLive || c.SupervisionDue == nil {
		return ""
	}
	due := c.SupervisionDue
	body := fmt.Sprintf("Re-read %s for overdue reviews of %s. Earliest deadline %s.",
		due.LedgerReference(), strings.Join(due.Subjects, ", "), due.At.UTC().Format(time.RFC3339Nano))
	if last := c.Operator.Newest(home.EntryReviewDue, ""); last != nil && last.Body == body &&
		(!c.Started.Known || !last.At.Before(c.Started.Value)) {
		return ""
	}
	entry := home.Entry{At: snap.Now.UTC(), Kind: home.EntryReviewDue, Via: home.ViaDesk, Body: body}
	if _, err := s.Writer.AppendOperator(id, entry); err != nil {
		return fmt.Sprintf("%s: review due not written: %v", id, err)
	}
	return id + ": review due written"
}

// ManagedReview reads evidence only on the requested commission detail.
// The manager stopping is never itself evidence of success.
func (s *Service) ManagedReview(ctx context.Context, c *home.Commission, now time.Time) []string {
	if c.Spec == nil || c.Spec.Closeout != "" || c.Spec.ManagerRuntime != "agent-manager" ||
		(c.State != home.StateStopped && c.State != home.StateEnded) || !c.Started.Known ||
		c.Launch == nil || c.Launch.Discarded != nil || c.Launch.Failed != nil || c.Launch.SupersededBy != "" {
		return nil
	}
	// A free-form historical CLOSURE.json cannot attest managed targets.
	if c.HistoricalSettlement != nil {
		return nil
	}
	rows, err := s.checkCloseouts(ctx, skillscripts.CloseoutCheck{
		Now: now, ManagedReview: true, Commissions: []skillscripts.CloseoutCommission{closeoutCommission(c)},
	})
	var flags []string
	for _, row := range rows {
		if row.CommissionID == c.ID && row.Message != "" {
			flags = append(flags, row.Message)
		}
	}
	if err != nil || len(flags) == 0 {
		return []string{"Finish evidence unavailable. Run closeout.py check " + c.ID + " before settlement."}
	}
	return flags
}

// sweepCloseouts is the safety net after the allowance: a contracted
// commission that ended without its structured closeout gets one written by
// closeout.py from what its pinned test observes now, so it reads as landed
// or incomplete instead of silently undisposed (FILE-CONTRACT.md, bounded
// evidence and closeout). The script is the rule; the desk only calls it.
func (s *Service) sweepCloseouts(ctx context.Context, snap *home.Snapshot) []string {
	check := skillscripts.CloseoutCheck{Now: snap.Now, Sweep: true}
	for _, c := range snap.Commissions {
		_, closed := c.File(home.CloseoutFile)
		settled := c.HistoricalSettlement != nil
		if c.Spec != nil && c.Spec.Closeout != "" && (c.State == home.StateEnded || c.State == home.StateStopped) && !closed && !settled {
			check.Commissions = append(check.Commissions, closeoutCommission(c))
		}
	}
	lines, err := s.checkCloseouts(ctx, check)
	if err != nil {
		return []string{"closeout sweep unavailable: " + err.Error()}
	}
	var out []string
	for _, line := range lines {
		out = append(out, fmt.Sprintf("%s: closeout sweep: %s", line.CommissionID, line.Message))
	}
	return out
}

func windDownDue(c *home.Commission, now time.Time) bool {
	if !c.AllowanceEnd.Known {
		return false
	}
	lead := WindDownLead
	if c.Spec != nil && c.Spec.Closeout != "" && c.Allowance > 0 {
		lead = min(lead, c.Allowance/4)
	}
	return !now.Before(c.AllowanceEnd.Value.Add(-lead))
}

// windDownOne re-reads one commission under its claim before writing the
// wind-down or pausing, so a manager that stopped in the meantime is not
// touched.
func (s *Service) windDownOne(ctx context.Context, id, midpoint string) string {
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
	if c.State != home.StateLive {
		return ""
	}
	now := s.Clock.Now().UTC()
	if midpoint == "" && !windDownDue(c, now) {
		return ""
	}
	windDown := c.Operator.Newest(home.EntryWindDown, "")
	if windDown == nil || (c.Started.Known && windDown.At.Before(c.Started.Value)) {
		body := home.WindDownText
		if midpoint != "" {
			body = "Stop new work and file the structured closeout. " + midpoint + "."
		}
		entry := home.Entry{At: now, Kind: home.EntryWindDown, Via: home.ViaDesk, Body: body}
		if _, err := s.Writer.AppendOperator(id, entry); err != nil {
			return fmt.Sprintf("%s: wind-down not written: %v", id, err)
		}
		if midpoint != "" {
			return fmt.Sprintf("%s: wind-down written (%s)", id, midpoint)
		}
		return fmt.Sprintf("%s: wind-down written (allowance ended %s)", id, c.AllowanceEnd.Value.UTC().Format("2006-01-02 15:04Z"))
	}
	if (midpoint == "" && now.Before(c.AllowanceEnd.Value.Add(WindDownGrace))) || now.Before(windDown.At.Add(WindDownGrace)) || pausedAfter(c, windDown.At, now) {
		return ""
	}
	if c.Launch != nil && c.Launch.ManagerRuntime == agentManagerRuntime {
		return id + ": wind-down still needs Agent Manager control for run " + c.Launch.ManagedRunID
	}
	status, pauseErr := s.Launcher.Pause(ctx, targetOf(c))
	outcome := "auto-pause after wind-down; goal " + orUnknown(status)
	if pauseErr != nil {
		outcome = "auto-pause after wind-down failed: " + pauseErr.Error()
	}
	record := launchRecord(c)
	fillTarget(record, targetOf(c))
	record.Controls = append(record.Controls, home.ControlEntry{
		Action: "auto-pause", At: now, Outcome: outcome,
		Authority: &home.EffectAuthority{Source: "desk_policy", Target: "research-desk:commission/" + id, CheckedAt: now},
	})
	if _, err := s.Writer.WriteLaunch(id, record); err != nil {
		return fmt.Sprintf("%s: %s, but LAUNCH.json was not written: %v", id, outcome, err)
	}
	return fmt.Sprintf("%s: %s", id, outcome)
}

// pausedAfter reports whether the desk already recorded a successful
// auto-pause after the wind-down. A failed attempt is retried after a short
// interval, so a transient readiness failure does not leave the goal open.
func pausedAfter(c *home.Commission, windDownAt, now time.Time) bool {
	if c.Launch == nil {
		return false
	}
	for i := len(c.Launch.Controls) - 1; i >= 0; i-- {
		control := c.Launch.Controls[i]
		if control.Action != "auto-pause" || control.At.Before(windDownAt) {
			continue
		}
		if !strings.Contains(control.Outcome, "failed") || now.Sub(control.At) < autoPauseRetry {
			return true
		}
	}
	return false
}
