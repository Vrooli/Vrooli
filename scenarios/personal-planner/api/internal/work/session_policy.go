package work

import (
	"context"
	"database/sql"
	"math"
	"strings"

	"github.com/vrooli/api-core/database"
	"personal-planner/internal/sessionpolicy"
)

type SessionPolicyCommands struct{ db database.SQLTxExecutor }

func NewSessionPolicyCommands(db database.SQLTxExecutor) SessionPolicyCommands {
	return SessionPolicyCommands{db: db}
}

type ErrSessionPolicyRevision struct{}

func (ErrSessionPolicyRevision) Error() string {
	return "session policy changed; read the current policy and retry"
}

func (s SessionPolicyCommands) Get(ctx context.Context, id string) (sessionpolicy.State, error) {
	if strings.TrimSpace(id) == "" {
		return sessionpolicy.State{}, ErrInvalidWorkItem{"work_item_id", "required"}
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return sessionpolicy.State{}, err
	}
	defer tx.Rollback()
	if _, err := lookupWorkStatus(ctx, tx, id); err != nil {
		return sessionpolicy.State{}, err
	}
	result, err := sessionpolicy.Read(ctx, tx, id)
	if err != nil {
		return sessionpolicy.State{}, err
	}
	return result, tx.Commit()
}

// Set replaces the complete policy. A nil policy records an explicit reset.
func (s SessionPolicyCommands) Set(ctx context.Context, id string, expected int64, policy *sessionpolicy.Policy) (sessionpolicy.State, error) {
	if strings.TrimSpace(id) == "" {
		return sessionpolicy.State{}, ErrInvalidWorkItem{"work_item_id", "required"}
	}
	if expected < 0 || expected == math.MaxInt64 {
		return sessionpolicy.State{}, ErrInvalidWorkItem{"expected_revision", "invalid session policy revision"}
	}
	var values sessionpolicy.Policy
	if policy != nil {
		values = *policy
		if err := values.Validate(); err != nil {
			return sessionpolicy.State{}, ErrInvalidWorkItem{"policy", err.Error()}
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return sessionpolicy.State{}, err
	}
	defer tx.Rollback()
	// Serialize the status and revision checks with any simultaneous mutation.
	if _, err := tx.ExecContext(ctx, `UPDATE work_session_policies SET revision=revision WHERE 0`); err != nil {
		return sessionpolicy.State{}, err
	}
	status, err := lookupWorkStatus(ctx, tx, id)
	if err != nil {
		return sessionpolicy.State{}, err
	}
	switch WorkItemStatus(status) {
	case StatusOpen, StatusInProgress, StatusBlocked:
	default:
		return sessionpolicy.State{}, ErrInvalidWorkItem{"work_item_id", "session policy can only be changed for active native work"}
	}
	current, err := sessionpolicy.Read(ctx, tx, id)
	if err != nil {
		return sessionpolicy.State{}, err
	}
	if current.Revision != expected {
		return sessionpolicy.State{}, ErrSessionPolicyRevision{}
	}
	result := sessionpolicy.State{Revision: current.Revision + 1}
	if policy != nil {
		result.Policy = &values
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO work_session_policies
		(work_item_id,revision,enabled,allow_split,minimum_minutes,preferred_minutes,maximum_minutes,setup_minutes,allow_short_final)
		VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(work_item_id) DO UPDATE SET revision=excluded.revision,enabled=excluded.enabled,
		allow_split=excluded.allow_split,minimum_minutes=excluded.minimum_minutes,preferred_minutes=excluded.preferred_minutes,
		maximum_minutes=excluded.maximum_minutes,setup_minutes=excluded.setup_minutes,allow_short_final=excluded.allow_short_final`,
		id, result.Revision, policy != nil, values.AllowSplit, values.MinimumMinutes, values.PreferredMinutes,
		values.MaximumMinutes, values.SetupMinutes, values.AllowShortFinal)
	if err != nil {
		return sessionpolicy.State{}, err
	}
	return result, tx.Commit()
}
