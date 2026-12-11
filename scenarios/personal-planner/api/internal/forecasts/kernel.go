package forecasts

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"personal-planner/internal/workdeps"
	"strings"
	"time"
)

const cautiousDailyAllowance = 120

func Build(snapshot Snapshot, generatedAt time.Time) (Forecast, error) {
	if len(snapshot.Days) == 0 || len(snapshot.Days) > 90 {
		return Forecast{}, fmt.Errorf("forecast requires between 1 and 90 days")
	}
	fingerprint, err := fingerprint(snapshot)
	if err != nil {
		return Forecast{}, err
	}
	base := Forecast{
		GeneratedAt: generatedAt.UTC().Format(time.RFC3339),
		Freshness:   FreshnessCurrent, HorizonStart: snapshot.StartDate,
		HorizonEnd:       snapshot.Days[len(snapshot.Days)-1].Date,
		AlgorithmVersion: AlgorithmVersion, InputFingerprint: fingerprint,
	}
	initiatives := projectInitiatives(snapshot, base.HorizonEnd)
	remaining := make(map[string]int64, len(snapshot.Work))
	sourceAllocations := make(map[string]string)
	for _, item := range snapshot.Work {
		if item.SourceManaged {
			sourceAllocations[item.ID] = item.CurrentSourceAllocation
		}
		if !item.Known {
			base.UnresolvedWorkCount++
			continue
		}
		remaining[item.ID] = item.Remaining
		base.KnownWorkMinutes += item.Remaining
	}
	lastCovered := make(map[string]string, len(snapshot.Work))
	for _, day := range snapshot.Days {
		base.AvailableMinutes += int64(day.FreeMinutes)
		base.ReserveMinutes += int64(day.ReserveMinutes)
		if day.ProviderFreshness == "stale" {
			base.Freshness = FreshnessStale
		}
		// Fixed obligations consume the day's capacity first. Existing dated
		// and timed reservations then credit known demand at most once.
		budget := int64(day.FixedFreeMinutes)
		for _, reservation := range day.Reservations {
			if !reservation.Feasible {
				continue
			}
			active := min(int64(reservation.DurationMinutes), max(0, budget-int64(reservation.SetupMinutes)))
			budget = max(0, budget-active-int64(reservation.SetupMinutes))
			if !reservationReady(snapshot.Dependencies[reservation.WorkItemID], day.Date, day.Timezone, reservation.StartMinutes) {
				continue
			}
			if current, managed := sourceAllocations[reservation.WorkItemID]; managed && current != reservation.ID {
				continue
			}
			credit := min(active, remaining[reservation.WorkItemID])
			if credit == 0 {
				continue
			}
			remaining[reservation.WorkItemID] -= credit
			base.CoveredWorkMinutes += credit
			initiatives.credit(reservation.WorkItemID, day.Date, credit)
			lastCovered[reservation.WorkItemID] = day.Date
		}
	}
	var bookedLater int64
	later := make(map[string]int64, len(snapshot.LaterReservations))
	for workID, duration := range snapshot.LaterReservations {
		if current, managed := sourceAllocations[workID]; managed && current == "" {
			continue
		}
		later[workID] = min(remaining[workID], duration)
		bookedLater += later[workID]
	}
	base.UnassignedWorkMinutes = base.KnownWorkMinutes - base.CoveredWorkMinutes - bookedLater
	blocked := blockedDependencies(snapshot)
	blockedSource := 0
	for id := range sourceAllocations {
		if remaining[id] > later[id] {
			blocked[id] = true
			blockedSource++
		}
	}
	base.BlockedWorkCount = int64(len(blocked))
	base.CentralFinish, base.workOutlooks = simulateWorkload(snapshot, remaining, later, lastCovered, blocked, 0, &initiatives)
	base.CautiousFinish, _ = simulateWorkload(snapshot, remaining, later, lastCovered, blocked, cautiousDailyAllowance, nil)
	base.InitiativeOutlooks = initiatives.results()
	for _, work := range base.workOutlooks {
		base.UnplacedWorkMinutes += work.UnplacedMinutes
	}

	switch {
	case base.BlockedWorkCount > 0:
		base.ResultState, base.RiskState = StateBlockedRelease, RiskUnknown
		base.Explanation = fmt.Sprintf("%d work item(s) still depend on an unknown or unavailable release. A finish date needs that evidence.", base.BlockedWorkCount)
	case base.KnownWorkMinutes == 0:
		base.ResultState, base.RiskState = StateNoKnownWork, RiskUnknown
		base.Explanation = "No known remaining work is available for a finish estimate."
	case bookedLater > 0:
		base.ResultState, base.RiskState = StateBeyondHorizon, RiskUnknown
		base.Explanation = fmt.Sprintf("%d minutes of remaining work have accepted reservations after this horizon ends on %s.", bookedLater, base.HorizonEnd)
	case base.CentralFinish == "":
		base.ResultState, base.RiskState = StateBeyondHorizon, RiskUnknown
		base.Explanation = fmt.Sprintf("%d known minutes could not fit the eligible dates and the %d usable minutes through %s. Finish timing is unknown beyond the horizon.", base.UnplacedWorkMinutes, base.AvailableMinutes, base.HorizonEnd)
	default:
		base.ResultState, base.RiskState = StateFeasible, RiskOnTrack
		if base.CautiousFinish == "" {
			base.RiskState = RiskElevated
		}
		base.Explanation = fmt.Sprintf("Existing reservations cover %d minutes. The forecast fits another %d minutes into the shared daily capacity. The cautious scenario leaves up to %d additional free minutes per day.", base.CoveredWorkMinutes, base.UnassignedWorkMinutes, cautiousDailyAllowance)
	}
	if base.UnresolvedWorkCount > 0 {
		base.RiskState = RiskUnknown
		base.Explanation += fmt.Sprintf(" %d work item(s) still need an estimate. Their effort is outside these finish dates.", base.UnresolvedWorkCount)
	}
	if blockedSource > 0 {
		base.Explanation += fmt.Sprintf(" %d source-managed item(s) need a current, usable source reservation. Existing holds still consume capacity.", blockedSource)
	}
	if base.Freshness == FreshnessStale {
		base.RiskState = RiskUnknown
		base.Explanation += " Calendar coverage is stale. The outlook is conditional on last-known busy time."
	}
	if len(snapshot.Dependencies) > 0 {
		base.Explanation += " The daily forecast uses the latest boundary of a release range and the first full eligible day after a simulated prerequisite finishes."
	}
	base.CommitmentOutlooks = commitmentOutlooks(snapshot.Commitments, base.CentralFinish, base.CautiousFinish, base.RiskState != RiskUnknown)
	return base, nil
}

// Accepted coverage is credited first. The remaining shared pool is offered
// to open work in stable oldest-first order, using any spare capacity once.
func simulateWorkload(snapshot Snapshot, remaining, later map[string]int64, lastCovered map[string]string, blocked map[string]bool, dailyAllowance int, initiatives *initiativeProjection) (string, []WorkOutlook) {
	outlooks := make([]WorkOutlook, 0, len(snapshot.Work))
	days := make(map[string]time.Time, len(snapshot.Days))
	for _, day := range snapshot.Days {
		days[day.Date] = workDate(day.Date, day.Timezone)
	}
	completed := make(map[string]time.Time, len(snapshot.Work))
	for _, item := range snapshot.Work {
		outlooks = append(outlooks, WorkOutlook{
			WorkItemID: item.ID, Title: item.Title, Finish: lastCovered[item.ID], Known: item.Known,
			RemainingMinutes: item.Remaining, UnplacedMinutes: remaining[item.ID] - later[item.ID],
		})
		if !blocked[item.ID] && remaining[item.ID] == 0 && lastCovered[item.ID] != "" {
			completed[item.ID] = days[lastCovered[item.ID]].AddDate(0, 0, 1)
		}
	}
	for _, day := range snapshot.Days {
		spare := int64(max(0, day.FreeMinutes-dailyAllowance))
		dayStart := days[day.Date]
		for i := 0; i < len(outlooks) && spare > 0; i++ {
			item := &outlooks[i]
			id := item.WorkItemID
			if item.UnplacedMinutes == 0 || blocked[id] || !forecastReady(snapshot.Dependencies[id], completed, dayStart) {
				continue
			}
			assigned := min(spare, item.UnplacedMinutes)
			item.UnplacedMinutes -= assigned
			initiatives.credit(id, day.Date, assigned)
			item.Finish = max(item.Finish, day.Date)
			spare -= assigned
			if item.UnplacedMinutes == 0 && later[id] == 0 {
				completed[id] = days[item.Finish].AddDate(0, 0, 1)
			}
		}
	}
	workspaceFinish := ""
	allKnownWorkFits := true
	for i := range outlooks {
		item := &outlooks[i]
		item.UnplacedMinutes += later[item.WorkItemID]
		if item.UnplacedMinutes > 0 || blocked[item.WorkItemID] {
			item.Finish = ""
			allKnownWorkFits = false
		}
		workspaceFinish = max(workspaceFinish, item.Finish)
	}
	if !allKnownWorkFits {
		workspaceFinish = ""
	}
	return workspaceFinish, outlooks
}

func workDate(date, timezone string) time.Time {
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		zone = time.UTC
	}
	day, _ := time.ParseInLocation("2006-01-02", date, zone)
	return day
}

func reservationReady(deps []workdeps.Dependency, date, timezone string, minute int) bool {
	after, reason := workdeps.AuthoritativeReadiness(deps)
	if reason != "" {
		return false
	}
	if after.IsZero() {
		return true
	}
	day := workDate(date, timezone)
	start := time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, day.Location())
	return !start.Before(after)
}

func forecastReady(deps []workdeps.Dependency, completed map[string]time.Time, day time.Time) bool {
	for _, edge := range deps {
		release := edge.ReleasedAt
		if edge.State == workdeps.Pending {
			release = completed[edge.PredecessorID]
		}
		if release.IsZero() || day.Before(workdeps.Release(release, edge.LagMinutes)) {
			return false
		}
	}
	return true
}

func blockedDependencies(snapshot Snapshot) map[string]bool {
	work := make(map[string]WorkDemand, len(snapshot.Work))
	for _, item := range snapshot.Work {
		work[item.ID] = item
	}
	const visiting, blocked, ready = 1, 2, 3
	status := make(map[string]int, len(snapshot.Work))
	var unresolved func(string) bool
	unresolved = func(id string) bool {
		switch status[id] {
		case visiting, blocked:
			return true
		case ready:
			return false
		}
		status[id] = visiting
		for _, edge := range snapshot.Dependencies[id] {
			bad := edge.State == workdeps.Unknown || edge.State == workdeps.Known && edge.ReleasedAt.IsZero()
			if edge.State == workdeps.Pending {
				predecessor, found := work[edge.PredecessorID]
				bad = !found || !predecessor.Known || predecessor.Remaining <= 0 || unresolved(edge.PredecessorID)
			}
			if bad {
				status[id] = blocked
				return true
			}
		}
		status[id] = ready
		return false
	}
	out := make(map[string]bool)
	for _, item := range snapshot.Work {
		if unresolved(item.ID) {
			out[item.ID] = true
		}
	}
	return out
}

func commitmentOutlooks(inputs []CommitmentInput, central, cautious string, hasForecast bool) []CommitmentOutlook {
	out := make([]CommitmentOutlook, 0, len(inputs))
	for _, input := range inputs {
		x := CommitmentOutlook{ID: input.ID, Result: input.Result, PromisedBoundary: input.PromisedBoundary, ScenarioBoundary: input.ScenarioBoundary, ForecastFinish: central}
		boundary := input.PromisedBoundary
		if input.ScenarioBoundary != "" {
			boundary = input.ScenarioBoundary
		}
		boundary, timed := commitmentDate(boundary)
		switch {
		case !hasForecast || central == "":
			x.RiskState, x.Explanation = RiskUnknown, "Available evidence cannot establish whether the shared workload fits by this boundary."
		case boundary == "":
			x.RiskState, x.Explanation = RiskUnknown, "The boundary is not a comparable local date."
		case central > boundary:
			x.RiskState, x.Explanation = "at_risk", fmt.Sprintf("The shared central scenario finishes after %s.", boundary)
		case timed && central == boundary:
			x.RiskState, x.Explanation = RiskUnknown, fmt.Sprintf("The central scenario finishes on %s. The outlook is calculated by date and cannot confirm the exact promised time.", boundary)
		case timed && cautious == boundary:
			x.RiskState, x.Explanation = RiskElevated, fmt.Sprintf("The central scenario finishes before %s. The cautious scenario finishes that day, and the outlook is calculated by date. It cannot confirm the exact promised time.", boundary)
		case cautious == "" || cautious > boundary:
			x.RiskState, x.Explanation = RiskElevated, fmt.Sprintf("The central scenario fits by %s. The cautious scenario does not confirm that date.", boundary)
		default:
			x.RiskState, x.Explanation = RiskOnTrack, fmt.Sprintf("Both shared workload scenarios fit by %s.", boundary)
		}
		out = append(out, x)
	}
	return out
}

func commitmentDate(boundary string) (date string, timed bool) {
	if _, err := time.Parse(time.DateOnly, boundary); err == nil {
		return boundary, false
	}
	// The promise may use an offset or a local time in its recorded timezone.
	// Its original civil date stays visible in the outlook.
	boundary = strings.Replace(boundary, " ", "T", 1)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} {
		if parsed, err := time.Parse(layout, boundary); err == nil {
			return parsed.Format(time.DateOnly), true
		}
	}
	return "", false
}

func fingerprint(snapshot Snapshot) (string, error) {
	// Capacity and reservations are ordered by civil date. Work and promises
	// are ordered by their owner's stable reads. Human-editable titles do not
	// alter scheduling assumptions.
	var value strings.Builder
	enc := json.NewEncoder(&value)
	if err := enc.Encode([]string{AlgorithmVersion, snapshot.StartDate, snapshot.Timezone}); err != nil {
		return "", err
	}
	for _, item := range snapshot.Work {
		if err := enc.Encode([]any{item.ID, item.Known, item.Remaining}); err != nil {
			return "", err
		}
		if item.SourceManaged {
			if err := enc.Encode([]string{"source_reservation", item.CurrentSourceAllocation}); err != nil {
				return "", err
			}
		}
	}
	// Goal links and targets affect attribution. Titles are display copy.
	for _, link := range snapshot.InitiativeLinks {
		if err := enc.Encode([]string{link.GoalID, link.TargetDate, link.WorkItemID}); err != nil {
			return "", err
		}
	}
	if err := enc.Encode(snapshot.Dependencies); err != nil {
		return "", err
	}
	if err := enc.Encode(snapshot.LaterReservations); err != nil {
		return "", err
	}
	for _, day := range snapshot.Days {
		if err := enc.Encode([]any{day.Date, day.Timezone, day.ProviderFreshness, day.AvailableMinutes, day.FreeMinutes, day.FixedFreeMinutes, day.ReserveMinutes}); err != nil {
			return "", err
		}
		for _, r := range day.Reservations {
			if err := enc.Encode([]any{r.ID, r.Revision, r.WorkItemID, r.StartMinutes, r.Dated, r.DurationMinutes, r.SetupMinutes, r.Feasible}); err != nil {
				return "", err
			}
		}
	}
	for _, input := range snapshot.Commitments {
		if err := enc.Encode([]string{input.ID, input.PromisedBoundary, input.ScenarioBoundary}); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(value.String()))), nil
}
