package sessionpolicy

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"

	"github.com/vrooli/api-core/database"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL }

type Policy struct {
	AllowSplit, AllowShortFinal                                    bool
	MinimumMinutes, PreferredMinutes, MaximumMinutes, SetupMinutes int
}

func (p Policy) Validate() error {
	if p.MinimumMinutes < 1 || p.PreferredMinutes < p.MinimumMinutes || p.PreferredMinutes > 480 {
		return errors.New("minimum and preferred minutes must be between 1 and 480, with minimum at most preferred")
	}
	if p.MaximumMinutes != 0 && (p.MaximumMinutes < p.PreferredMinutes || p.MaximumMinutes > 480) {
		return errors.New("maximum minutes must be zero or between preferred minutes and 480")
	}
	if p.SetupMinutes < 0 || p.SetupMinutes > 120 {
		return errors.New("setup minutes must be between 0 and 120")
	}
	return nil
}

type State struct {
	Policy   *Policy
	Revision int64
}

// Read uses the caller's workspace executor or snapshot transaction. A cleared
// policy retains its revision, so resetting and reapplying cannot reuse an old
// edit revision.
func Read(ctx context.Context, db database.SQLExecutor, workID string) (State, error) {
	var state State
	var p Policy
	var enabled bool
	err := db.QueryRowContext(ctx, `SELECT revision, enabled, allow_split, minimum_minutes, preferred_minutes,
		maximum_minutes, setup_minutes, allow_short_final FROM work_session_policies WHERE work_item_id=?`, workID).
		Scan(&state.Revision, &enabled, &p.AllowSplit, &p.MinimumMinutes, &p.PreferredMinutes, &p.MaximumMinutes, &p.SetupMinutes, &p.AllowShortFinal)
	if errors.Is(err, sql.ErrNoRows) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	if enabled {
		state.Policy = &p
	}
	return state, nil
}
