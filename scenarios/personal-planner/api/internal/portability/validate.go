package portability

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"personal-planner/internal/calendar"
	"personal-planner/internal/inbox"
	"personal-planner/internal/review"
	"personal-planner/internal/sessionpolicy"
	"personal-planner/internal/work"
	"personal-planner/internal/workdeps"
	"personal-planner/internal/workspace"
)

func validRecord(table string, r record) bool {
	if id, ok := r["id"].(string); ok && strings.TrimSpace(id) == "" {
		return false
	}
	if revision, ok := r["revision"].(int64); ok && revision < 1 {
		return false
	}
	for _, key := range []string{"local_date", "from_date", "to_date", "target_local_date", "until_date"} {
		if _, ok := r[key]; ok && !validDate(r.text(key)) {
			return false
		}
	}
	switch table {
	case "work_items":
		return strings.TrimSpace(r.text("title")) != "" && between(r.integer("remaining_minutes"), 0, math.MaxInt32) &&
			between(r.integer("original_estimate_minutes"), 0, math.MaxInt32) &&
			oneOf(r.text("status"), "open", "in_progress", "blocked", "complete", "done", "cancelled", "archived") &&
			work.Kind(r.text("kind")).Valid() && optionalDate(r.text("due_date")) &&
			oneOf(r.text("triage_decision"), string(work.DecisionNone), string(work.DecisionGoal), string(work.DecisionSomeday))
	case "work_item_steps":
		return strings.TrimSpace(r.text("title")) != "" && r.integer("position") >= 0 && between(r.integer("done"), 0, 1)
	case "work_item_events":
		return r.text("kind") != "" && validInstant(r.text("occurred_at")) && json.Valid([]byte(r.text("detail_json")))
	case "work_session_policies":
		return validWorkSessionPolicy(r)
	case "work_item_archives":
		return validInstant(r.text("archived_at")) && r.text("revision") != "" &&
			oneOf(r.text("previous_status"), "open", "in_progress", "blocked", "complete", "done", "cancelled")
	case "calendar_schedule_state":
		return r.text("id") == "default"
	case "calendar_events":
		if !between(r.integer("all_day"), 0, 1) {
			return false
		}
		_, _, err := calendar.NativeEventRange(eventFromRecord(r))
		return err == nil && validInstant(r.text("created_at")) && validInstant(r.text("updated_at"))
	case "calendar_allocations":
		start, duration := r.integer("start_minutes"), r.integer("duration_minutes")
		return between(start, -1, 1439) && between(duration, 1, 1440) && start+duration <= 1440 &&
			oneOf(r.text("state"), "accepted", "carried_forward", "canceled", "converted", "archived") && validInstant(r.text("created_at"))
	case "calendar_allocation_details":
		return between(r.integer("setup_minutes"), 0, 1440)
	case "actor_planning_profiles":
		return r.text("id") == "default" && validZone(r.text("timezone")) &&
			oneOf(r.text("week_start"), "monday", "sunday") &&
			// Capacity is derived from the hours (D2) and is 0 for a week with
			// every day off, so the reserve is bounded by the day, not by it.
			between(r.integer("daily_capacity_minutes"), 0, 1440) &&
			between(r.integer("reserve_minutes"), 0, 1440) &&
			between(r.integer("focus_session_minutes"), 5, 240)
	case "actor_weekly_hours_state":
		return r.text("id") == "default" && r.integer("set_at") >= 0
	case "actor_planning_reserve_adjustments":
		return r.integer("profile_revision") >= 2 && validDate(r.text("effective_from")) && r.integer("previous_reserve_minutes") >= 0

	case "actor_availability_rules":
		return between(r.integer("weekday"), 1, 7) && validZone(r.text("timezone")) && validMinutes(r) &&
			between(r.integer("priority"), math.MinInt32, math.MaxInt32)
	case "actor_availability_exceptions":
		return validDate(r.text("date")) && validMinutes(r) && oneOf(r.text("kind"), "protected", "extra")
	case "routines":
		return validRoutine(r)
	case "routine_occurrence_overrides":
		return r.text("status") == "skipped"
	case "routine_occurrence_reschedules":
		return between(r.integer("start_minute"), 0, 1439)
	case "goals":
		return strings.TrimSpace(r.text("title")) != "" &&
			oneOf(r.text("progress_method"), "manual", "milestones", "hours") &&
			between(r.integer("progress_basis_points"), 0, 10000) &&
			between(r.integer("target_basis_points"), 1, 10000) &&
			optionalDate(r.text("target_date")) && optionalDate(r.text("completed_date"))
	case "goal_plans":
		return between(r.integer("pace_minutes_per_week"), 0, 10080)
	case "goal_pace_history":
		return between(r.integer("previous_minutes"), 0, 10080) && between(r.integer("minutes"), 0, 10080)
	case "weekly_priorities":
		return validDate(r.text("week_start")) && validWeeklyPriorities(r.text("items_json"))
	case "calendar_source_settings":
		return strings.TrimSpace(r.text("source_id")) != "" && oneOf(r.text("kind"), "", calendar.SourceKindMe, calendar.SourceKindFYI) &&
			between(r.integer("muted"), 0, 1) && validInstant(r.text("updated_at"))
	case "workspace_preferences":
		return r.text("id") == "default" && r.integer("revision") >= 2 && workspace.ValidPreferencesDocument(r.text("document"))
	case "inbox_decisions":
		return strings.TrimSpace(r.text("item_id")) != "" && inbox.ValidDecision(r.text("item_kind"), r.text("decision")) &&
			validInstant(r.text("decided_at"))
	case "estimate_padding_settings":
		dismissed := r.text("dismissed_offers_json")
		return r.text("id") == "workspace" && json.Valid([]byte(r.text("kinds_json"))) && (dismissed == "" || json.Valid([]byte(dismissed)))
	case "commitments":
		return strings.TrimSpace(r.text("result")) != "" && strings.TrimSpace(r.text("promised_boundary")) != "" && validZone(r.text("timezone")) &&
			oneOf(r.text("state"), "proposed", "active", "fulfilled", "cancelled")
	case "focus_sessions":
		return validFocus(r)
	case "focus_session_timers":
		work, breakTime, cycles, index := r.integer("work_seconds"), r.integer("break_seconds"), r.integer("cycle_count"), r.integer("cycle_index")
		return r["phase_started_at"] == nil && between(work, 0, 28800) && between(breakTime, 0, 3600) &&
			between(cycles, 0, 24) && between(index, 0, cycles) && r.integer("phase_elapsed_seconds") >= 0 &&
			oneOf(r.text("phase"), "work", "break", "unclassified") &&
			(work == 0 || r.text("phase") != "work" || r.integer("phase_elapsed_seconds") <= work)
	case "focus_session_segments":
		return oneOf(r.text("kind"), "work", "break", "unclassified") && r.integer("started_at") > 0 && r.integer("ended_at") >= r.integer("started_at")
	case "focus_session_actual_reviews":
		return between(r.integer("review_after_seconds"), 1, 86400) && r.integer("unconfirmed_seconds") >= 0
	case "focus_actual_evidence":
		none := r["interval_start"] == nil && r["interval_end"] == nil
		timed := r["interval_start"] != nil && r["interval_end"] != nil && r.integer("interval_end") > r.integer("interval_start")
		return (none || timed) && oneOf(r.text("attribution"), "exclusive", "duplicate", "nonexclusive", "replace_session")

	case "review_learning_evidence":
		changed := r.integer("changed_scope")
		return r.integer("revision") > 0 && len([]rune(r.text("cohort"))) <= 80 &&
			(changed == 1 && r.text("actual_id") == "" && r.integer("actual_revision") == 0 ||
				changed == 0 && r.text("cohort") != "" && r.text("actual_id") != "" && r.integer("actual_revision") > 0)
	case "review_learning_decisions":
		return len(r.text("offer_id")) == 64 && len(r.text("evidence_key")) == 64 && r.text("cohort") != "" &&
			oneOf(r.text("choice"), "accept", "dismiss") && review.ValidLearnedReserveIncrease(r.integer("previous_reserve"), r.integer("offered_reserve")) &&
			r.integer("profile_revision") > 0 &&
			r.integer("sample_count") >= 8 && r.integer("covered_days") >= 3 && r.integer("decided_at") > 0

	case "reminder_preferences":
		return r.text("id") == "workspace" && between(r.integer("enabled"), 0, 1) &&
			between(r.integer("quiet_start_minutes"), 0, 1439) && between(r.integer("quiet_end_minutes"), 0, 1439) &&
			between(r.integer("lead_minutes"), 0, 240) && review.ValidChoicesDocument(r.text("choices_json")) && r.integer("revision") >= 0
	case "manual_actuals":
		return strings.TrimSpace(r.text("title")) != "" && r.integer("reported_minutes") >= 0 && validCertainty(r.text("certainty"))
	case "actual_corrections":
		return r.integer("previous_minutes") >= 0 && r.integer("new_minutes") >= 0 &&
			(validCertainty(r.text("previous_certainty")) || r.text("previous_certainty") == "inferred_needs_confirmation") && validCertainty(r.text("new_certainty"))
	default:
		return true
	}
}

func between(value, min, max int64) bool         { return value >= min && value <= max }
func oneOf(value string, options ...string) bool { return slices.Contains(options, value) }

func validWorkSessionPolicy(r record) bool {
	enabled, split, shortFinal := r.integer("enabled"), r.integer("allow_split"), r.integer("allow_short_final")
	if !between(enabled, 0, 1) || !between(split, 0, 1) || !between(shortFinal, 0, 1) {
		return false
	}
	for _, key := range []string{"minimum_minutes", "preferred_minutes", "maximum_minutes", "setup_minutes"} {
		if !between(r.integer(key), 0, 480) {
			return false
		}
	}
	policy := sessionpolicy.Policy{
		AllowSplit: split == 1, AllowShortFinal: shortFinal == 1,
		MinimumMinutes: int(r.integer("minimum_minutes")), PreferredMinutes: int(r.integer("preferred_minutes")),
		MaximumMinutes: int(r.integer("maximum_minutes")), SetupMinutes: int(r.integer("setup_minutes")),
	}
	if enabled == 0 {
		return policy == (sessionpolicy.Policy{})
	}
	return policy.Validate() == nil
}

func validDate(date string) bool {
	parsed, err := time.Parse(dateLayout, date)
	return err == nil && parsed.Format(dateLayout) == date
}

func optionalDate(date string) bool { return date == "" || validDate(date) }

func validInstant(s string) bool {
	_, err := time.Parse(time.RFC3339Nano, s)
	return err == nil
}

func validZone(zone string) bool {
	_, err := time.LoadLocation(zone)
	return zone != "Local" && zone != "" && err == nil
}

func validMinutes(r record) bool {
	return between(r.integer("start_minute"), 0, 1439) &&
		between(r.integer("end_minute"), r.integer("start_minute")+1, 1440)
}

func validRoutine(r record) bool {
	if !validDate(r.text("start_date")) || !optionalDate(r.text("end_date")) ||
		(r.text("end_date") != "" && r.text("end_date") < r.text("start_date")) ||
		!oneOf(r.text("kind"), "fixed", "flexible") || strings.TrimSpace(r.text("title")) == "" ||
		!validZone(r.text("timezone")) || !between(r.integer("active"), 0, 1) {
		return false
	}
	start := r.integer("start_minute")
	if !between(start, 0, 1439) || !between(r.integer("duration_minutes"), 1, 1440-start) {
		return false
	}
	weekdays := strings.Split(r.text("weekdays"), ",")
	seen := map[int]bool{}
	for _, value := range weekdays {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 7 || seen[n] {
			return false
		}
		seen[n] = true
	}
	return between(r.integer("frequency_per_week"), 1, int64(len(seen)))
}

func validFocus(r record) bool {
	start, end, interval := r.integer("started_at"), r.integer("ended_at"), r.integer("active_started_at")
	if !oneOf(r.text("state"), "ended", "needs_review") || !oneOf(r.text("mode"), "open", "pomodoro", "timed", "untimed") ||
		!between(r.integer("active_seconds"), 0, r.integer("wall_seconds")) || start <= 0 {
		return false
	}
	if r.text("state") == "ended" {
		return end >= start && r["active_started_at"] == nil
	}
	return end == 0 && (r["active_started_at"] == nil || interval >= start)
}

func validCertainty(value string) bool {
	return oneOf(value, "timed_observed", "user_reported_approximate")
}

type relationship struct {
	child, field, parent string
	optional             bool
}

var relationships = []relationship{
	{"work_session_policies", "work_item_id", "work_items", false},
	{"work_item_archives", "work_item_id", "work_items", false},
	{"work_item_estimation_changes", "work_item_id", "work_items", false},
	{"work_item_completion_history", "work_item_id", "work_items", false},
	{"work_item_snoozes", "work_item_id", "work_items", false},
	{"work_item_steps", "work_item_id", "work_items", false},
	{"work_item_events", "work_item_id", "work_items", false},
	{"work_items", "goal_id", "goals", true},
	{"inbox_decisions", "work_item_id", "work_items", true},
	{"calendar_event_cancellations", "event_id", "calendar_events", false},
	{"calendar_allocations", "work_item_id", "work_items", false},
	{"calendar_allocation_details", "allocation_id", "calendar_allocations", false},
	{"calendar_allocation_locks", "allocation_id", "calendar_allocations", false},
	{"calendar_allocation_details", "parent_allocation_id", "calendar_allocations", true},
	{"allocation_carry_forwards", "source_allocation_id", "calendar_allocations", false},
	{"allocation_carry_forwards", "carried_allocation_id", "calendar_allocations", false},
	{"reschedule_history", "allocation_id", "calendar_allocations", false},
	{"routine_occurrence_overrides", "routine_id", "routines", false},
	{"routine_occurrence_reschedules", "routine_id", "routines", false},
	{"placement_proposals", "work_item_id", "work_items", false},
	{"placement_proposals", "applied_allocation_id", "calendar_allocations", false},
	{"schedule_proposal_placements", "proposal_id", "schedule_proposals", false},
	{"schedule_proposal_placements", "work_item_id", "work_items", false},
	{"schedule_proposal_placements", "applied_allocation_id", "calendar_allocations", true},
	{"goal_measures", "goal_id", "goals", false},
	{"goal_target_date_history", "goal_id", "goals", false},
	{"milestones", "goal_id", "goals", false},
	{"milestone_work_links", "milestone_id", "milestones", false},
	{"milestone_work_links", "work_item_id", "work_items", false},
	{"milestone_prerequisites", "milestone_id", "milestones", false},
	{"milestone_prerequisites", "prerequisite_milestone_id", "milestones", false},
	{"commitment_revisions", "commitment_id", "commitments", false},
	{"focus_session_timers", "session_id", "focus_sessions", false},
	{"focus_session_segments", "session_id", "focus_sessions", false},
	{"focus_session_actual_reviews", "session_id", "focus_sessions", false},
	{"focus_actual_evidence", "session_id", "focus_sessions", true},
	{"focus_actual_evidence", "actual_id", "manual_actuals", false},
	{"focus_session_notes", "session_id", "focus_sessions", false},
	{"focus_pause_events", "session_id", "focus_sessions", false},
	{"manual_actuals", "allocation_id", "calendar_allocations", true},
	{"review_learning_evidence", "work_item_id", "work_items", false},
	{"review_learning_evidence", "actual_id", "manual_actuals", true},
	{"actual_corrections", "actual_id", "manual_actuals", false},
}

func validateRelationships(collections map[string][]record) error {
	index := make(map[string]map[string]record)
	for _, ref := range relationships {
		if index[ref.parent] == nil {
			index[ref.parent] = make(map[string]record, len(collections[ref.parent]))
			for _, row := range collections[ref.parent] {
				index[ref.parent][row.text("id")] = row
			}
		}
		for i, row := range collections[ref.child] {
			key := row.text(ref.field)
			if ref.optional && key == "" {
				continue
			}
			if index[ref.parent][key] == nil {
				return invalidRecord(ref.child, i, "has an unresolved "+ref.field)
			}
		}
	}
	if err := validateFocusRelationships(collections, index["focus_sessions"]); err != nil {
		return err
	}

	if err := validateActualEvidence(collections, index["focus_sessions"], index["manual_actuals"]); err != nil {
		return err
	}

	if err := validateWorkGraph(collections); err != nil {
		return err
	}

	for i, evidence := range collections["review_learning_evidence"] {
		if id := evidence.text("actual_id"); id != "" && index["manual_actuals"][id].text("work_item_id") != evidence.text("work_item_id") {
			return invalidRecord("review_learning_evidence", i, "links an actual for a different work item")
		}
	}

	archived := make(map[string]bool)
	for _, row := range collections["work_item_archives"] {
		archived[row.text("work_item_id")] = true
	}
	for i, row := range collections["work_items"] {
		if (row.text("status") == "archived") != archived[row.text("id")] {
			return invalidRecord("work_items", i, "has inconsistent archive history")
		}
	}
	for _, check := range []struct{ table, child, parent string }{
		{"calendar_allocation_details", "allocation_id", "parent_allocation_id"},
		{"allocation_carry_forwards", "source_allocation_id", "carried_allocation_id"},
		{"milestone_prerequisites", "milestone_id", "prerequisite_milestone_id"},
	} {
		if hasCycle(collections[check.table], check.child, check.parent) {
			return InvalidSnapshot{check.table + " contains a cycle"}
		}
	}
	if len(collections["calendar_schedule_state"]) != 1 || len(collections["actor_planning_profiles"]) > 1 || len(collections["reminder_preferences"]) != 1 {
		return InvalidSnapshot{"backup contains invalid workspace singleton records"}
	}
	scheduleRevision := collections["calendar_schedule_state"][0].integer("revision")
	for _, name := range []string{"placement_proposals", "schedule_proposals"} {
		for i, row := range collections[name] {
			if !between(row.integer("base_revision"), 1, scheduleRevision-1) {
				return invalidRecord(name, i, "has an invalid applied schedule revision")
			}
		}
	}
	for i, row := range collections["milestone_prerequisites"] {
		first := index["milestones"][row.text("milestone_id")]
		second := index["milestones"][row.text("prerequisite_milestone_id")]
		if first.text("goal_id") != second.text("goal_id") {
			return invalidRecord("milestone_prerequisites", i, "has a prerequisite outside its goal")
		}
	}
	return nil
}

func validateWorkGraph(collections map[string][]record) error {
	items := make(map[string]bool)
	for _, row := range collections["work_items"] {
		items[row.text("id")] = true
	}
	sets := make(map[string][]workdeps.Edge)
	for i, row := range collections["work_dependency_sets"] {
		id := row.text("work_item_id")
		_, duplicate := sets[id]
		if !items[id] || duplicate || row.integer("revision") < 2 {
			return invalidRecord("work_dependency_sets", i, "has a missing task or invalid revision")
		}
		sets[id] = nil
	}
	for i, row := range collections["work_dependencies"] {
		id := row.text("work_item_id")
		previous, ok := sets[id]
		lag := row.integer("lag_minutes")
		if !ok || row.integer("position") != int64(len(previous)) {
			return invalidRecord("work_dependencies", i, "has invalid work, position, or lag")
		}
		if lag < 0 || lag > math.MaxInt32 {
			return invalidRecord("work_dependencies", i, "has invalid work, position, or lag")
		}
		sets[id] = append(previous, workdeps.Edge{
			PredecessorID: row.text("predecessor_id"), WaitLabel: row.text("wait_label"), Earliest: row.text("release_earliest"), Latest: row.text("release_latest"),
			LagMinutes: int32(lag),
		})
	}
	for id, edges := range sets {
		if _, err := workdeps.ValidateEdges(id, edges); err != nil {
			return InvalidSnapshot{"backup contains malformed work prerequisites"}
		}
	}
	if hasCycle(collections["work_dependencies"], "work_item_id", "predecessor_id") {
		return InvalidSnapshot{"work prerequisites contain a dependency cycle"}
	}
	return nil
}

func validateActualEvidence(collections map[string][]record, sessions, actuals map[string]record) error {
	for i, row := range collections["focus_session_actual_reviews"] {
		if row.integer("unconfirmed_seconds") > sessions[row.text("session_id")].integer("active_seconds") {
			return invalidRecord("focus_session_actual_reviews", i, "exceeds the raw session activity")
		}
	}
	replacements := map[string]bool{}
	for i, row := range collections["focus_actual_evidence"] {
		attribution, sessionID, actualID := row.text("attribution"), row.text("session_id"), row.text("actual_id")
		if attribution == "exclusive" && sessionID != "" {
			return invalidRecord("focus_actual_evidence", i, "has conflicting session attribution")
		}
		if attribution == "replace_session" {
			session := sessions[sessionID]
			if session == nil || replacements[sessionID] {
				return invalidRecord("focus_actual_evidence", i, "does not identify a unique source session")
			}
			replacements[sessionID] = true
		}
		if row["interval_start"] != nil {
			duration := row.integer("interval_end") - row.integer("interval_start")
			if actuals[actualID].integer("reported_minutes") > duration/60 {
				return invalidRecord("focus_actual_evidence", i, "has active effort longer than its interval")
			}
		}
	}
	return nil
}

func validateFocusRelationships(collections map[string][]record, sessions map[string]record) error {
	for i, timer := range collections["focus_session_timers"] {
		session := sessions[timer.text("session_id")]
		phase, mode := timer.text("phase"), session.text("mode")
		cycles, index := timer.integer("cycle_count"), timer.integer("cycle_index")
		work, breakTime := timer.integer("work_seconds"), timer.integer("break_seconds")
		legacy := work == 0 && breakTime == 0 && cycles == 0 && index == 0
		switch {
		case mode == "open" && legacy && phase == "work":
		case mode == "untimed" && legacy && phase == "unclassified":
		case mode == "timed" && breakTime == 0 && cycles == 0 && index == 0 && phase == "work":
		case mode == "pomodoro" && legacy && phase == "work":
		case mode == "pomodoro" && work > 0 && breakTime > 0 && cycles >= 1 && index >= 1 && phase == "work":
		case mode == "pomodoro" && work > 0 && breakTime > 0 && cycles >= 1 && index >= 1 && index < cycles && phase == "break":
		default:
			return invalidRecord("focus_session_timers", i, "has timer settings inconsistent with the session")
		}
	}
	type interval struct{ start, end int64 }
	bySession := make(map[string][]interval)
	for i, segment := range collections["focus_session_segments"] {
		id := segment.text("session_id")
		session := sessions[id]
		start, end := segment.integer("started_at"), segment.integer("ended_at")
		if start < session.integer("started_at") || session.text("state") == "ended" && end > session.integer("ended_at") {
			return invalidRecord("focus_session_segments", i, "extends outside its session")
		}
		bySession[id] = append(bySession[id], interval{start, end})
	}
	for _, intervals := range bySession {
		slices.SortFunc(intervals, func(a, b interval) int { return cmp.Compare(a.start, b.start) })
		var previousEnd int64
		for _, next := range intervals {
			if next.start < previousEnd && next.start < next.end {
				return InvalidSnapshot{"focus session segments overlap"}
			}
			previousEnd = max(previousEnd, next.end)
		}
	}
	return nil
}

func hasCycle(rows []record, child, parent string) bool {
	edges := map[string][]string{}
	incoming := map[string]int{}
	for _, row := range rows {
		from, to := row.text(child), row.text(parent)
		if to == "" {
			continue
		}
		edges[from] = append(edges[from], to)
		incoming[to]++
		incoming[from] += 0
	}
	queue := []string{}
	for id, count := range incoming {
		if count == 0 {
			queue = append(queue, id)
		}
	}
	for i := 0; i < len(queue); i++ {
		for _, next := range edges[queue[i]] {
			incoming[next]--
			if incoming[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	return len(queue) != len(incoming)
}

// validWeeklyPriorities accepts at most three distinct work or goal refs.
func validWeeklyPriorities(raw string) bool {
	var items []struct{ Kind, ID string }
	if json.Unmarshal([]byte(raw), &items) != nil || len(items) > review.MaxWeeklyPriorities {
		return false
	}
	seen := map[string]bool{}
	for _, item := range items {
		key := item.Kind + ":" + item.ID
		if !oneOf(item.Kind, review.PriorityWork, review.PriorityGoal) || strings.TrimSpace(item.ID) == "" || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}
