package portability

import "strings"

const (
	calendarEventOwner = "calendar_event_owners:event_id"
	goalOwner          = "goal_owners:goal_id"
)

// The v1 catalog is an allowlist and is independent of new database columns.
// Never give an uploaded record control of database identifiers or SQL.
type collection struct {
	name, order, owner, filter string
	fields                     []field
	optionalInV1               bool
}

// A field spec is "name" (text), "name:i" (integer), "name:n" (nullable
// integer) or "name:s" (nullable text). A trailing "?" marks a field added
// after its collection: older backups omit it and restore its zero value.
type field struct {
	name, kind string
	optional   bool
}

func records(name, order, fields string) collection {
	columns := []field{}
	for _, value := range strings.Fields(fields) {
		value, optional := strings.CutSuffix(value, "?")
		key, kind, _ := strings.Cut(value, ":")
		columns = append(columns, field{key, kind, optional})
	}
	return collection{name: name, order: order, fields: columns}
}

func owned(table collection, owner string) collection {
	table.owner = owner
	return table
}

func selected(table collection, predicate string) collection {
	table.filter = predicate
	return table
}

func added(table collection) collection {
	table.optionalInV1 = true
	return table
}

// Collections appear in restore order. The first order field is the public
// identity except for compound keys, which SQLite checks before preview succeeds.
var catalog = []collection{
	records("work_items", "id", "id title description remaining_minutes:i original_estimate_minutes:i status completed_at snoozed_until source_label created_at updated_at kind? due_date? goal_id? triage_decision? origin_ref?"),
	added(records("work_item_steps", "work_item_id,position", "id work_item_id position:i title done:i")),
	added(records("work_item_events", "id", "id work_item_id kind detail_json occurred_at")),
	added(records("work_session_policies", "work_item_id", "work_item_id revision:i enabled:i allow_split:i minimum_minutes:i preferred_minutes:i maximum_minutes:i setup_minutes:i allow_short_final:i")),
	added(records("work_dependency_sets", "work_item_id", "work_item_id revision:i")),
	added(records("work_dependencies", "work_item_id,position", "work_item_id position:i predecessor_id wait_label release_earliest release_latest lag_minutes:i")),
	records("work_item_archives", "work_item_id", "work_item_id previous_status archived_at revision"),
	records("work_item_estimation_changes", "id", "id work_item_id previous_minutes:i new_minutes:i reason_code changed_at"),
	records("work_item_completion_history", "id", "id work_item_id original_estimate_minutes:i final_actual_minutes:i variance_minutes:i created_date completed_date"),
	records("work_item_snoozes", "id", "id work_item_id until_date reason created_at"),
	owned(records("actor_planning_profiles", "id", "id timezone week_start daily_capacity_minutes:i reserve_minutes:i focus_session_minutes:i revision:i updated_at:i"), "partition"),
	added(owned(records("actor_weekly_hours_state", "id", "id set_at:i"), "partition")),
	added(owned(records("actor_flexible_defaults", "id", "id minutes:i"), "partition")),
	// The owner's per-app choices travel; apps' requests stay with the
	// installation they were filed in.
	added(records("request_app_policies", "app_id", "app_id policy")),
	added(owned(records("actor_planning_reserve_adjustments", "profile_revision", "profile_revision:i effective_from previous_reserve_minutes:i"), "partition")),
	owned(records("actor_availability_rules", "id", "id weekday:i start_minute:i end_minute:i timezone effective_start_date effective_end_date priority:i revision:i"), "partition"),
	owned(records("actor_availability_exceptions", "id", "id date start_minute:i end_minute:i kind reason revision:i"), "partition"),
	records("calendar_schedule_state", "id", "id revision:i"),
	owned(selected(records("calendar_events", "id", "id title subject notes availability timezone all_day:i start_date end_date_exclusive start_at end_at revision:i created_at updated_at location?"),
		"r.provider='' AND r.provider_event_id='' AND r.provider_calendar_id='' AND r.occurrence_id=''"), calendarEventOwner),
	selected(records("calendar_event_cancellations", "event_id", "event_id"), "r.event_id IN (SELECT e.id FROM calendar_events e JOIN calendar_event_owners o ON o.event_id=e.id WHERE o.owner_subject=? AND e.provider='' AND e.provider_event_id='' AND e.provider_calendar_id='' AND e.occurrence_id='')"),
	records("calendar_allocations", "id", "id work_item_id local_date start_minutes:i duration_minutes:i state created_at"),
	records("calendar_allocation_details", "allocation_id", "allocation_id setup_minutes:i revision:i parent_allocation_id"),
	records("calendar_allocation_locks", "allocation_id", "allocation_id"),
	added(records("calendar_flexible_blocks", "allocation_id", "allocation_id work_item_id local_date start_minutes:i duration_minutes:i")),
	records("allocation_carry_forwards", "source_allocation_id", "source_allocation_id carried_allocation_id target_local_date created_at"),
	records("routines", "id", "id title kind timezone start_date end_date weekdays start_minute:i duration_minutes:i frequency_per_week:i revision:i active:i created_at"),
	records("routine_occurrence_overrides", "routine_id,local_date", "routine_id local_date status revision:i updated_at"),
	records("routine_occurrence_reschedules", "routine_id,local_date", "routine_id local_date start_minute:i revision:i updated_at"),
	records("reschedule_history", "id", "id allocation_id from_date to_date reason_code rescheduled_at"),
	selected(records("placement_proposals", "id", "id work_item_id local_date start_minutes:i duration_minutes:i state reason base_revision:i created_at applied_allocation_id"), "r.applied_allocation_id<>''"),
	selected(records("schedule_proposals", "id", "id local_date start_minutes:i state reason base_revision:i created_at"), "EXISTS (SELECT 1 FROM schedule_proposal_placements p WHERE p.proposal_id=r.id AND p.applied_allocation_id<>'')"),
	selected(records("schedule_proposal_placements", "id", "id proposal_id work_item_id title local_date start_minutes:i duration_minutes:i state reason applied_allocation_id"), "r.proposal_id IN (SELECT proposal_id FROM schedule_proposal_placements WHERE applied_allocation_id<>'')"),
	owned(records("goals", "id", "id title purpose status progress_method progress_basis_points:i target_basis_points:i target_date:s completed_date:s created_at:i updated_at:i revision:i"), goalOwner),
	selected(records("goal_measures", "goal_id", "goal_id unit target_amount_minor:i currency_code basis recurrence period"), "r.goal_id IN (SELECT goal_id FROM goal_owners WHERE owner_subject=?)"),
	selected(records("goal_target_date_history", "history_id", "history_id:i goal_id previous_target_date target_date reason resulting_revision:i changed_at"), "r.goal_id IN (SELECT goal_id FROM goal_owners WHERE owner_subject=?)"),
	selected(records("milestones", "id", "id goal_id title criteria due_date original_due_date completed_date status created_at:i updated_at:i revision:i"), "r.goal_id IN (SELECT goal_id FROM goal_owners WHERE owner_subject=?)"),
	selected(records("milestone_work_links", "milestone_id", "milestone_id work_item_id created_at:i"), "r.milestone_id IN (SELECT m.id FROM milestones m JOIN goal_owners o ON o.goal_id=m.goal_id WHERE o.owner_subject=?)"),
	selected(records("milestone_prerequisites", "milestone_id,prerequisite_milestone_id", "milestone_id prerequisite_milestone_id created_at:i"), "r.milestone_id IN (SELECT m.id FROM milestones m JOIN goal_owners o ON o.goal_id=m.goal_id WHERE o.owner_subject=?)"),
	added(selected(records("goal_plans", "goal_id", "goal_id pace_minutes_per_week:i color_token lesson"), "r.goal_id IN (SELECT goal_id FROM goal_owners WHERE owner_subject=?)")),
	added(selected(records("goal_pace_history", "history_id", "history_id:i goal_id previous_minutes:i minutes:i changed_at"), "r.goal_id IN (SELECT goal_id FROM goal_owners WHERE owner_subject=?)")),
	records("commitments", "id", "id result definition_of_done promised_boundary timezone beneficiary assumptions scope_exclusions state risk acknowledgment_status created_at:i updated_at:i revision:i"),
	records("commitment_revisions", "id", "id commitment_id promised_boundary assumptions scope_exclusions reason acknowledgment_status created_at:i revision:i"),
	added(records("commitment_links", "commitment_id", "commitment_id goal_id portfolio_ref upstream_decision")),
	records("focus_sessions", "id", "id work_item_id title mode state started_at:i active_started_at:n ended_at:i active_seconds:i wall_seconds:i revision:i"),
	added(records("focus_session_timers", "session_id", "session_id work_seconds:i break_seconds:i cycle_count:i cycle_index:i phase phase_started_at:n phase_elapsed_seconds:i")),
	added(selected(records("focus_session_segments", "id", "id session_id kind started_at:i ended_at:i"), "r.ended_at IS NOT NULL")),
	added(records("focus_session_actual_reviews", "session_id", "session_id review_after_seconds:i unconfirmed_seconds:i")),
	records("focus_session_notes", "session_id", "session_id local_date note updated_at:i"),
	records("focus_pause_events", "id", "id session_id local_date reason recorded_at:i"),
	records("manual_actuals", "id", "id work_item_id title local_date reported_minutes:i certainty note allocation_id created_at:i revision:i"),
	added(records("focus_actual_evidence", "actual_id", "actual_id session_id interval_start:n interval_end:n attribution")),
	records("actual_corrections", "id", "id actual_id previous_minutes:i new_minutes:i previous_certainty new_certainty reason created_at:i"),
	records("reminder_preferences", "id", "id enabled:i quiet_start_minutes:i quiet_end_minutes:i lead_minutes:i updated_at choices_json? revision:i?"),
	added(records("review_learning_evidence", "work_item_id", "work_item_id actual_id actual_revision:i cohort changed_scope:i revision:i")),
	added(records("review_learning_decisions", "offer_id", "offer_id evidence_key cohort choice previous_reserve:i offered_reserve:i profile_revision:i sample_count:i covered_days:i decided_at:i")),
	records("review_reflections", "local_date", "local_date text updated_at"),
	records("review_wins", "local_date", "local_date text updated_at"),
	added(records("review_day_closures", "local_date", "local_date closed_at")),
	added(records("weekly_priorities", "week_start", "week_start items_json revision:i updated_at")),
	added(records("estimate_padding_settings", "id", "id kinds_json revision:i updated_at dismissed_offers_json?")),
	added(records("calendar_source_settings", "source_id", "source_id kind color_token muted:i revision:i updated_at")),
	added(owned(records("workspace_preferences", "id", "id document revision:i updated_at:i"), "partition")),
	added(records("inbox_decisions", "item_kind,item_id", "item_kind item_id decision work_item_id decided_at basis")),
}

func (table collection) selectRows(owner string) (string, []any) {
	names := make([]string, 0, len(table.fields))
	for _, col := range table.fields {
		names = append(names, "r."+quotedIdentifier(col.name))
	}
	query := "SELECT " + strings.Join(names, ",") + " FROM " + quotedIdentifier(table.name) + " r"
	var args []any
	switch {
	case table.owner == "partition":
		query += " WHERE r.owner_subject=?"
		args = append(args, owner)
	case table.owner != "":
		ownerTable, id, _ := strings.Cut(table.owner, ":")
		query += " JOIN " + quotedIdentifier(ownerTable) + " o ON o." + quotedIdentifier(id) + "=r.id WHERE o.owner_subject=?"
		args = append(args, owner)
	}
	if table.filter != "" {
		if table.owner == "" {
			query += " WHERE "
		} else {
			query += " AND "
		}
		query += table.filter
		for range strings.Count(table.filter, "?") {
			args = append(args, owner)
		}
	}
	// Qualify each order field independently to avoid ambiguity in joins.
	order := strings.Split(table.order, ",")
	for i, name := range order {
		order[i] = "r." + quotedIdentifier(name)
	}
	query += " ORDER BY " + strings.Join(order, ",")
	return query, args
}

// insertStatement compiles the versioned catalog entry into an insert. Every
// identifier comes from the catalog or a fixed derived column. The input
// record and verified owner can only supply placeholder values.
func (table collection) insertStatement() (string, int) {
	names := make([]string, 0, len(table.fields)+2)
	for _, col := range table.fields {
		names = append(names, quotedIdentifier(col.name))
	}
	if table.owner == "partition" {
		names = append(names, quotedIdentifier("owner_subject"))
	}
	if table.name == "calendar_events" {
		names = append(names, quotedIdentifier("range_start"), quotedIdentifier("range_end"))
	}
	var query strings.Builder
	query.WriteString("INSERT INTO ")
	query.WriteString(quotedIdentifier(table.name))
	query.WriteByte('(')
	query.WriteString(strings.Join(names, ","))
	query.WriteString(") VALUES(")
	query.WriteString(strings.TrimSuffix(strings.Repeat("?,", len(names)), ","))
	query.WriteByte(')')
	switch table.name {
	case "calendar_schedule_state":
		query.WriteString(" ON CONFLICT(id) DO UPDATE SET revision=excluded.revision")
	case "reminder_preferences":
		query.WriteString(" ON CONFLICT(id) DO UPDATE SET enabled=excluded.enabled,quiet_start_minutes=excluded.quiet_start_minutes,quiet_end_minutes=excluded.quiet_end_minutes,lead_minutes=excluded.lead_minutes,updated_at=excluded.updated_at,choices_json=excluded.choices_json,revision=excluded.revision")
	}
	return query.String(), len(names)
}

func (table collection) insertOwnerStatement() string {
	switch table.owner {
	case calendarEventOwner:
		return "INSERT INTO calendar_event_owners(event_id,owner_subject) VALUES(?,?)"
	case goalOwner:
		return "INSERT INTO goal_owners(goal_id,owner_subject) VALUES(?,?)"
	default:
		return ""
	}
}

func quotedIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
