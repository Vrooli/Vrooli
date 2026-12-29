package workspace

import (
	"context"
	"database/sql"
	"errors"
)

// ReadOwnerSubject is whose workspace a routed private database is, for a
// background job that has no request identity: the subject the workspace's own
// records name. It is empty when none of them does (a workspace nothing has
// written yet).
func ReadOwnerSubject(ctx context.Context, db timezoneReader) (string, error) {
	var owner string
	err := db.QueryRowContext(ctx, `SELECT owner_subject FROM (
		SELECT owner_subject FROM actor_planning_profiles UNION ALL
		SELECT owner_subject FROM actor_weekly_hours_state UNION ALL
		SELECT owner_subject FROM calendar_event_owners) WHERE owner_subject<>'' LIMIT 1`).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return owner, err
}
