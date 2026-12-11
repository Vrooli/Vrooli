package workspace

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type timezoneReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// ReadTimezone uses the verified subject as stored in the planning profile.
// A workspace without a saved planning profile uses UTC.
func ReadTimezone(ctx context.Context, db timezoneReader, ownerSubject string) (*time.Location, error) {
	var zone string
	err := db.QueryRowContext(ctx, `SELECT timezone FROM actor_planning_profiles WHERE owner_subject=? AND id=?`, ownerSubject, profileID).Scan(&zone)
	if errors.Is(err, sql.ErrNoRows) {
		return time.UTC, nil
	}
	if err != nil {
		return nil, err
	}
	return time.LoadLocation(zone)
}

func ReadCurrentTimezone(ctx context.Context, db timezoneReader) (*time.Location, error) {
	owner, err := workspaceOwner(ctx)
	if err != nil {
		return nil, err
	}
	return ReadTimezone(ctx, db, owner)
}

// ReadPartitionTimezone is for a background job already routed to its bound
// private database. The partition key is a storage address, not a profile
// owner's subject. Conflicting profiles leave the job without a usable zone.
func ReadPartitionTimezone(ctx context.Context, db timezoneReader) (*time.Location, error) {
	var zone string
	var zones int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MIN(timezone), 'UTC'),COUNT(DISTINCT timezone) FROM actor_planning_profiles WHERE id=?`, profileID).Scan(&zone, &zones); err != nil {
		return nil, err
	}
	if zones > 1 {
		return nil, errors.New("workspace profiles disagree on timezone")
	}
	return time.LoadLocation(zone)
}
