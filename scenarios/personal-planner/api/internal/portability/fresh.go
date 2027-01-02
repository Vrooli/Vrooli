package portability

import (
	"context"
	"database/sql"

	"personal-planner/internal/workspace"
)

// Opening Settings writes the current pane, and first launch can set the
// computer's time zone. Neither is user work. Accept an initialized zone only
// when it agrees with the backup. Never replace another owner's preferences.
// Both preview and apply hold the write lock throughout this check and restore.
func destinationFresh(ctx context.Context, tx *sql.Tx, owner, incomingTimezone string) (bool, error) {
	if !validZone(incomingTimezone) || owner == "" {
		return false, nil
	}
	// Sharing, provider, legacy, and ownership-link rows must not survive an
	// empty-workspace restore even when their parent records are absent.
	tables := []string{
		"provider_connections", "provider_calendars", "imported_events", "provider_calendar_events",
		"workspace_restore_receipts", "time_requests", "planning_profiles",
		"availability_rules", "availability_exceptions", "share_grants",
		"calendar_event_owners", "goal_owners", "commitment_work_items",
		"commitment_work_links", "calendar_event_meal_origins",
		"calendar_event_nutrition_origins", "reminder_delivery_settings",
	}
	for _, table := range catalog {
		switch table.name {
		case "calendar_schedule_state", "actor_planning_profiles", "workspace_preferences", "reminder_preferences":
			continue
		}
		tables = append(tables, table.name)
	}
	for _, table := range tables {
		var occupied bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+quotedIdentifier(table)+")").Scan(&occupied); err != nil {
			return false, err
		}
		if occupied {
			return false, nil
		}
	}
	// Singleton tables have unique IDs (or unique owner and ID pairs). Check
	// every row, including foreign owners and state not present in the backup.
	initial := workspace.DefaultPlanningProfile()
	var changed bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM calendar_schedule_state WHERE id!='default' OR revision!=1)
		OR EXISTS(SELECT 1 FROM actor_planning_profiles WHERE owner_subject!=? OR id!=?
			OR timezone NOT IN (?,?) OR week_start!=? OR daily_capacity_minutes!=?
			OR reserve_minutes!=? OR focus_session_minutes!=?)
		OR EXISTS(SELECT 1 FROM reminder_preferences WHERE id!='workspace' OR enabled!=1
			OR quiet_start_minutes!=1320 OR quiet_end_minutes!=420 OR lead_minutes!=60
			OR choices_json!='' OR revision!=1)
		OR EXISTS(SELECT 1 FROM workspace_preferences WHERE owner_subject!=? OR id!='default')
		OR EXISTS(SELECT 1 FROM calendar_placement_state WHERE owner_subject NOT IN ('',?))`,
		owner, initial.ID, initial.Timezone, incomingTimezone, initial.WeekStart, initial.DailyCapacityMinutes,
		initial.ReserveMinutes, initial.FocusSessionMinutes, owner, owner).Scan(&changed)
	if err != nil || changed {
		return false, err
	}
	var document string
	err = tx.QueryRowContext(ctx, "SELECT document FROM workspace_preferences WHERE owner_subject=? AND id='default'", owner).Scan(&document)
	if err == sql.ErrNoRows {
		return true, nil
	}
	return err == nil && workspace.FreshPreferencesDocument(document), err
}
