package communication

import (
	"context"
	"strings"
)

// SQLReplyCandidateCounter counts current captured header matches within the
// already-authorized proposal scope. It does not claim complete mailbox sync.
type SQLReplyCandidateCounter struct{ DB LedgerDB }

func (c SQLReplyCandidateCounter) Count(ctx context.Context, scope ProposalScope, command string) (int64, error) {
	if c.DB == nil || !scope.valid() || strings.TrimSpace(command) == "" {
		return 0, ErrFollowUpUnavailable
	}
	var count int64
	err := c.DB.QueryRowContext(ctx, `SELECT count(*) FROM mail_reply_candidates WHERE owner_subject=? AND account_id=? AND command_id=? AND active=1`, scope.OwnerSubject, scope.AccountID, command).Scan(&count)
	return count, err
}
