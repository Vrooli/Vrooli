package legacyadoption

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/calendar"
)

// These queries describe the only owner columns and legacy settings that the
// adoption command can inspect or populate. The selected subject is a bound value.
var ownerChecks = []struct{ table, query string }{
	{"calendar_event_owners", `SELECT 1 FROM calendar_event_owners WHERE owner_subject IS NULL OR owner_subject COLLATE BINARY <> ? LIMIT 1`},
	{"goal_owners", `SELECT 1 FROM goal_owners WHERE owner_subject IS NULL OR owner_subject COLLATE BINARY <> ? LIMIT 1`},
	{"actor_planning_profiles", `SELECT 1 FROM actor_planning_profiles WHERE owner_subject IS NULL OR owner_subject COLLATE BINARY <> ? LIMIT 1`},
	{"actor_planning_reserve_adjustments", `SELECT 1 FROM actor_planning_reserve_adjustments WHERE owner_subject IS NULL OR owner_subject COLLATE BINARY <> ? LIMIT 1`},
	{"actor_availability_rules", `SELECT 1 FROM actor_availability_rules WHERE owner_subject IS NULL OR owner_subject COLLATE BINARY <> ? LIMIT 1`},
	{"actor_availability_exceptions", `SELECT 1 FROM actor_availability_exceptions WHERE owner_subject IS NULL OR owner_subject COLLATE BINARY <> ? LIMIT 1`},
}

var ownerAssignments = []struct{ table, query string }{
	{"calendar_event_owners", `INSERT INTO calendar_event_owners (event_id,owner_subject)
		SELECT event.id, ? FROM calendar_events event
		WHERE NOT EXISTS (SELECT 1 FROM calendar_event_owners owner WHERE owner.event_id=event.id)`},
	{"goal_owners", `INSERT INTO goal_owners (goal_id,owner_subject)
		SELECT goal.id, ? FROM goals goal
		WHERE NOT EXISTS (SELECT 1 FROM goal_owners owner WHERE owner.goal_id=goal.id)`},
}

var settingAssignments = []struct{ source, destination, overlap, query string }{
	{"planning_profiles", "actor_planning_profiles",
		`SELECT EXISTS(SELECT 1 FROM planning_profiles) AND EXISTS(SELECT 1 FROM actor_planning_profiles)`,
		`INSERT INTO actor_planning_profiles (owner_subject,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at)
		 SELECT ?,id,timezone,week_start,daily_capacity_minutes,reserve_minutes,focus_session_minutes,revision,updated_at FROM planning_profiles`},
	{"availability_rules", "actor_availability_rules",
		`SELECT EXISTS(SELECT 1 FROM availability_rules) AND EXISTS(SELECT 1 FROM actor_availability_rules)`,
		`INSERT INTO actor_availability_rules (owner_subject,id,weekday,start_minute,end_minute,timezone,effective_start_date,effective_end_date,priority,revision)
		 SELECT ?,id,weekday,start_minute,end_minute,timezone,effective_start_date,effective_end_date,priority,revision FROM availability_rules`},
	{"availability_exceptions", "actor_availability_exceptions",
		`SELECT EXISTS(SELECT 1 FROM availability_exceptions) AND EXISTS(SELECT 1 FROM actor_availability_exceptions)`,
		`INSERT INTO actor_availability_exceptions (owner_subject,id,date,start_minute,end_minute,kind,reason,revision)
		 SELECT ?,id,date,start_minute,end_minute,kind,reason,revision FROM availability_exceptions`},
}

func assignOwners(ctx context.Context, db database.SQLTxExecutor, subject string) (map[string]int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	for _, check := range ownerChecks {
		var row int
		err := tx.QueryRowContext(ctx, check.query, subject).Scan(&row)
		if err == nil {
			return nil, fmt.Errorf("%s contains records for a different owner", check.table)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("verify owners in %s: %w", check.table, err)
		}
	}
	if err := scopeLegacyEventCommands(ctx, tx, subject); err != nil {
		return nil, err
	}

	assigned := make(map[string]int64, len(ownerAssignments)+len(settingAssignments))
	for _, mapping := range ownerAssignments {
		result, err := tx.ExecContext(ctx, mapping.query, subject)
		if err := countAssigned(assigned, mapping.table, result, err); err != nil {
			return nil, err
		}
	}
	for _, mapping := range settingAssignments {
		var overlap bool
		if err := tx.QueryRowContext(ctx, mapping.overlap).Scan(&overlap); err != nil {
			return nil, fmt.Errorf("verify legacy settings in %s: %w", mapping.source, err)
		}
		if overlap {
			return nil, fmt.Errorf("%s has both legacy and owner settings", mapping.source)
		}
		result, err := tx.ExecContext(ctx, mapping.query, subject)
		if err := countAssigned(assigned, mapping.destination, result, err); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit owner assignment: %w", err)
	}
	return assigned, nil
}

func countAssigned(assigned map[string]int64, table string, result sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("assign %s: %w", table, err)
	}
	assigned[table], err = result.RowsAffected()
	return err
}

func scopeLegacyEventCommands(ctx context.Context, tx *sql.Tx, subject string) error {
	rows, err := tx.QueryContext(ctx, `SELECT idempotency_key FROM calendar_event_commands WHERE idempotency_key GLOB 'nooch.*'`)
	if err != nil {
		return fmt.Errorf("read legacy linked calendar commands: %w", err)
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, key := range keys {
		_, err := tx.ExecContext(ctx, `UPDATE calendar_event_commands SET idempotency_key = ? WHERE idempotency_key = ?`, calendar.StoredEventCommandKey(subject, key), key)
		if err != nil {
			return fmt.Errorf("scope legacy linked calendar command: %w", err)
		}
	}
	return nil
}
