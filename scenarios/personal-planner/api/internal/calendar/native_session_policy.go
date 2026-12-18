package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"
	"personal-planner/internal/sessionpolicy"
)

type sessionRules struct {
	minimum, preferred, maximum, setup int
	split, shortFinal                  bool
}

type ErrSessionPolicy struct{ Reason string }

func (e ErrSessionPolicy) Error() string { return e.Reason }

type ErrStaleSessionPolicy struct{ WorkItemID string }

func (e ErrStaleSessionPolicy) Error() string {
	return fmt.Sprintf("Session rules changed for work item %q. Refresh the proposal before accepting it.", e.WorkItemID)
}

func nativeSessionPolicy(ctx context.Context, db database.SQLExecutor, workID string) (sessionpolicy.State, error) {
	// Registered source adapters supply their verified slot constraints through
	// the source command. They cannot acquire or inherit native item rules.
	if mayScheduleSource(ctx) {
		return sessionpolicy.State{}, nil
	}
	return sessionpolicy.Read(ctx, db, workID)
}

func nativeSessionRules(saved *sessionpolicy.Policy, draft ScheduleWorkPolicy, override bool) (sessionRules, error) {
	rules := sessionRules{maximum: maximumProposedSessionMinutes}
	if saved != nil {
		rules.minimum, rules.preferred, rules.setup = saved.MinimumMinutes, saved.PreferredMinutes, saved.SetupMinutes
		rules.split, rules.shortFinal = saved.AllowSplit, saved.AllowShortFinal
		if saved.MaximumMinutes > 0 {
			rules.maximum = saved.MaximumMinutes
		}
	}
	if override {
		if saved != nil && ((draft.MinimumChunkMinutes > 0 && (!saved.AllowSplit || draft.MinimumChunkMinutes < saved.MinimumMinutes)) || draft.SetupMinutes < saved.SetupMinutes) {
			return sessionRules{}, ErrSessionPolicy{"Draft session rules cannot relax the saved split, minimum, or setup rules."}
		}
		rules.split = draft.MinimumChunkMinutes > 0
		rules.minimum, rules.setup = draft.MinimumChunkMinutes, draft.SetupMinutes
		// An explicit draft minimum does not implicitly permit an exception.
		rules.shortFinal = false
	}
	return rules, nil
}

func checkNativeSession(policy *sessionpolicy.Policy, allocation Allocation, remaining int, known bool) error {
	if policy == nil || allocation.Dated {
		return nil
	}
	duration := allocation.DurationMinutes
	switch {
	case allocation.SetupMinutes < policy.SetupMinutes:
		return ErrSessionPolicy{fmt.Sprintf("This session needs %d minutes of setup.", policy.SetupMinutes)}
	case policy.MaximumMinutes > 0 && duration > policy.MaximumMinutes:
		return ErrSessionPolicy{fmt.Sprintf("This session exceeds the %d-minute maximum.", policy.MaximumMinutes)}
	case !policy.AllowSplit && (!known || duration != remaining):
		return ErrSessionPolicy{"Keep all known remaining work together in one session."}
	case duration < policy.MinimumMinutes && (!policy.AllowShortFinal || !known || duration != remaining):
		return ErrSessionPolicy{fmt.Sprintf("This session needs at least %d work minutes.", policy.MinimumMinutes)}
	}
	return nil
}

func (r *sqliteRepository) checkExistingSession(ctx context.Context, db database.SQLExecutor, a *Allocation, credit int, defaultSetup bool) error {
	if a.Dated {
		return nil
	}
	saved, err := nativeSessionPolicy(ctx, db, a.WorkItemID)
	if err != nil || saved.Policy == nil {
		return err
	}
	remaining, known, err := r.remainingSchedulableMinutesOn(ctx, db, a.WorkItemID)
	if err != nil {
		return err
	}
	if defaultSetup && a.SetupMinutes == 0 {
		a.SetupMinutes = saved.Policy.SetupMinutes
	}
	return checkNativeSession(saved.Policy, *a, remaining+credit, known)
}

func recordProposalPolicy(ctx context.Context, tx *sql.Tx, proposalID, workID string, revision int64) error {
	if revision == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO calendar_proposal_policy_revisions(proposal_id,work_item_id,revision) VALUES(?,?,?)`, proposalID, workID, revision)
	return err
}

func checkProposalPolicy(ctx context.Context, tx *sql.Tx, proposalID, workID string, revision int64) error {
	var expected int64
	err := tx.QueryRowContext(ctx, `SELECT revision FROM calendar_proposal_policy_revisions WHERE proposal_id=? AND work_item_id=?`, proposalID, workID).Scan(&expected)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if expected != revision {
		return ErrStaleSessionPolicy{workID}
	}
	return nil
}
