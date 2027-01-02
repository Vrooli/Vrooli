package exposure

import (
	"context"
	"fmt"
	"time"
)

// Activity is a recorded change to a grant. The caller identity and route
// targets stay private. A route can change independently of a lease.
type Activity struct {
	At       time.Time
	Scenario string
	Change   string
}

// RecentActivity reads newest first. The sequence breaks ties between
// transitions committed in the same millisecond.
func RecentActivity(ctx context.Context, db SQLExecutor, limit int) ([]Activity, error) {
	rows, err := db.QueryContext(ctx, "SELECT at, scenario, kind, expires_at FROM lease_activity ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, fmt.Errorf("list lease activity: %w", err)
	}
	defer rows.Close()
	var out []Activity
	for rows.Next() {
		var e Activity
		var at, kind, expires string
		if err := rows.Scan(&at, &e.Scenario, &kind, &expires); err != nil {
			return nil, err
		}
		e.At, err = time.Parse(leaseTimeFormat, at)
		if err != nil {
			return nil, fmt.Errorf("lease activity time: %w", err)
		}
		e.Change, err = activityChange(kind, expires)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func activityChange(kind, expires string) (string, error) {
	var change string
	switch kind {
	case "granted", "deadline":
		deadline, err := time.Parse(leaseTimeFormat, expires)
		if err != nil {
			return "", fmt.Errorf("lease activity deadline: %w", err)
		}
		change = "Remote access grant created"
		if kind == "deadline" {
			change = "Access deadline changed"
		}
		if deadline.Equal(noDeadline) {
			change += " · Until stopped"
		} else {
			change += " · Ends " + deadline.UTC().Format("02 Jan 2006 15:04:05 UTC")
		}
	case string(LeaseClosing):
		change = "Remote access cleanup pending"
	case string(LeaseExpired):
		change = "Remote access grant expired"
	case string(LeaseRevoked):
		change = "Remote access grant revoked"
	default:
		return "", fmt.Errorf("unknown lease activity %q", kind)
	}
	return change, nil
}
