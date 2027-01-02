package requests

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"personal-planner/internal/placement/autoplace"
)

// legacyKinds are the Inbox item kinds that, before time requests, held the
// owner's decision on work Portfolio or an app asked for. Their ids are the
// same external ids requests use.
var legacyKinds = map[string]string{"portfolio": "portfolio_action", "content-desk": "owner_work"}

// applyLegacyDecision carries an earlier Inbox decision onto the request's
// new work: dropped declines the request, someday files the work under
// Someday. The decision row is then retired.
func applyLegacyDecision(ctx context.Context, pass *autoplace.Pass, r row) error {
	kind, ok := legacyKinds[r.app]
	if !ok {
		return nil
	}
	var decision string
	err := pass.Tx.QueryRowContext(ctx, `SELECT decision FROM inbox_decisions WHERE item_kind=? AND item_id=?`, kind, r.externalID).Scan(&decision)
	if errors.Is(err, sql.ErrNoRows) || isMissingTable(err) {
		return nil
	}
	if err != nil {
		return err
	}
	stamp := pass.Now.UTC().Format(time.RFC3339Nano)
	switch decision {
	case "dropped":
		if _, err := pass.Tx.ExecContext(ctx, `UPDATE time_requests SET status='declined',updated_at=? WHERE id=?`, stamp, r.id); err != nil {
			return err
		}
		if _, err := pass.Tx.ExecContext(ctx, `UPDATE work_items SET status='cancelled',updated_at=? WHERE origin_ref=? AND status IN ('open','in_progress','blocked')`,
			stamp, r.originRef()); err != nil {
			return err
		}
	case "someday":
		if _, err := pass.Tx.ExecContext(ctx, `UPDATE work_items SET triage_decision='someday',updated_at=? WHERE origin_ref=? AND status IN ('open','in_progress','blocked')`,
			stamp, r.originRef()); err != nil {
			return err
		}
	}
	_, err = pass.Tx.ExecContext(ctx, `DELETE FROM inbox_decisions WHERE item_kind=? AND item_id=?`, kind, r.externalID)
	return err
}

func isMissingTable(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no such table")
}
