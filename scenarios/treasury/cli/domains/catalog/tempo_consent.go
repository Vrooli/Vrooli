package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"time"
)

type trialRule struct {
	Policy  string
	Targets []string
}
type trialConsent struct {
	ID    string
	Run   string `json:"run_id"`
	State string
	Rules []trialRule
	Grant struct {
		Expires time.Time `json:"expires_at"`
		Rules   []trialRule
	}
}

// The random budget and two intent hashes are unique to this commission.
// Never accept a prior approval or a broader replacement on the same lease.
func (p requestPlan) matchesConsent(rules []trialRule) bool {
	if len(rules) != 2 || len(p.Targets) != 2 || p.BudgetTarget == "" {
		return false
	}
	read, spend := rules[0], rules[1]
	if read.Policy == p.Policy {
		read, spend = spend, read
	}
	return read.Policy == "treasury-wallet-reading" && slices.Equal(read.Targets, []string{p.BudgetTarget}) && spend.Policy == p.Policy && len(spend.Targets) == 2 && slices.Contains(spend.Targets, p.Targets[0]) && slices.Contains(spend.Targets, p.Targets[1])
}
func trialApproved(rows []trialConsent, run string, p requestPlan, now time.Time) (bool, error) {
	for _, r := range rows {
		if r.Run != run || !p.matchesConsent(r.Rules) {
			continue
		}
		switch r.State {
		case "pending":
			return false, nil
		case "approved":
			if p.matchesConsent(r.Grant.Rules) && r.Grant.Expires.After(now.Add(trialMandateTTL)) {
				return true, nil
			}
		}
		return false, errors.New("trial consent declined, expired or changed. No mandate issued")
	}
	return false, nil
}
func waitTrialConsent(parent context.Context, run string, p requestPlan, pay bool) error {
	ctx, cancel := context.WithTimeout(parent, 35*time.Minute)
	defer cancel()
	fmt.Fprintln(os.Stderr, "Review in this terminal within 35 minutes. The 15-minute mandate starts after approval.")
	interactive := false
	if info, err := os.Stdin.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
		if tty, err := os.Open("/dev/tty"); err == nil {
			tty.Close()
			interactive = true
		}
	}
	return reviewTrial(ctx, run, p, pay, interactive)
}

func reviewTrial(ctx context.Context, run string, p requestPlan, pay, interactive bool) error {
	if !interactive && pay {
		return errors.New("interactive payment review required. No mandate issued")
	}
	if !interactive {
		fmt.Fprintf(os.Stderr, "Keep this process running. In another operator terminal run agent-manager run review-access %s --local-owner\n", run)
	}
	reviewed := false
	unavailable := 0
poll:
	for {
		check, stop := context.WithTimeout(ctx, 12*time.Second)
		raw, err := exec.CommandContext(check, "vrooli", "agent", "authorization", run).Output()
		stop()
		var rows []trialConsent
		if err != nil || json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
			unavailable++
			if unavailable >= 3 {
				return errors.New("live consent request unavailable after three checks. No mandate issued")
			}
		} else {
			unavailable = 0
			if ok, err := trialApproved(rows, run, p, time.Now()); ok || err != nil {
				if ok && pay && !reviewed {
					return errors.New("local payment review missing. No mandate issued")
				}
				return err
			}
			if interactive {
				for _, row := range rows {
					if row.Run != run || row.State != "pending" || row.ID == "" || !p.matchesConsent(row.Rules) {
						continue
					}
					cmd := exec.CommandContext(ctx, "agent-manager", "run", "review-access", run, "--local-owner", "--request", row.ID)
					cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
					if cmd.Run() != nil {
						return errors.New("operator review cancelled or unavailable. No mandate issued")
					}
					reviewed = true
					interactive = false
					continue poll
				}
			}
		}
		if reviewed && unavailable == 0 {
			return errors.New("review receipt not confirmed. No mandate issued")
		}
		select {
		case <-ctx.Done():
			return errors.New("consent not confirmed in time. No mandate issued")
		case <-time.After(10 * time.Second):
		}
	}
}
