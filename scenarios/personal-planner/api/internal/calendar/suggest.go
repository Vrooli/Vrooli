package calendar

import (
	"context"
	"fmt"
	"personal-planner/internal/placement"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
)

// Slot reasons, primary first on each suggestion.
const (
	SlotEarliestFit  = "earliest_fit"
	SlotAfterBlock   = "after_block"
	SlotStartOfHours = "start_of_hours"
	SlotSnugFit      = "snug_fit"
	SlotRoomyDay     = "roomy_day"
	SlotBeforeDue    = "before_due"
)

const (
	defaultSuggestHorizonDays = 14
	maxSuggestHorizonDays     = 28
	defaultSuggestLimit       = 3
	maxSuggestLimit           = 5
	maxSuggestItems           = 50
	maxSuggestedSession       = 480
)

type SlotRequest struct {
	WorkItemID, NotAfterDate string
	DurationMinutes          int
}

type SuggestSlotsInput struct {
	Items                            []SlotRequest
	FromDate                         string
	StartMinutes, HorizonDays, Limit int
}

type SuggestedSlot struct {
	LocalDate, AnchorTitle, Reason                  string
	StartMinutes, DurationMinutes, FreeAfterMinutes int
	Reasons                                         []string
	Best                                            bool
}

type SlotSuggestions struct {
	WorkItemID, BlockedReason string
	DurationMinutes           int
	Slots                     []SuggestedSlot
}

type SlotSuggestionSet struct {
	BaseRevision int64
	Suggestions  []SlotSuggestions
}

func validateSuggestSlots(in SuggestSlotsInput) (SuggestSlotsInput, error) {
	if len(in.Items) == 0 || len(in.Items) > maxSuggestItems {
		return in, ErrInvalidAllocation{"items", fmt.Sprintf("must contain between 1 and %d items", maxSuggestItems)}
	}
	for i, item := range in.Items {
		field := fmt.Sprintf("items[%d]", i)
		if strings.TrimSpace(item.WorkItemID) == "" && item.DurationMinutes <= 0 {
			return in, ErrInvalidAllocation{field, "needs a work item or a duration"}
		}
		if item.DurationMinutes < 0 || item.DurationMinutes > maxSuggestedSession {
			return in, ErrInvalidAllocation{field + ".duration_minutes", fmt.Sprintf("must be between 1 and %d", maxSuggestedSession)}
		}
		if item.NotAfterDate != "" && !validCivilDate(item.NotAfterDate) {
			return in, ErrInvalidAllocation{field + ".not_after_date", "must be YYYY-MM-DD"}
		}
	}
	if in.FromDate != "" && !validCivilDate(in.FromDate) {
		return in, ErrInvalidAllocation{"from_local_date", "must be YYYY-MM-DD"}
	}
	if in.StartMinutes < 0 || in.StartMinutes >= 1440 {
		return in, ErrInvalidAllocation{"start_minutes", "must be within the day"}
	}
	if in.HorizonDays == 0 {
		in.HorizonDays = defaultSuggestHorizonDays
	}
	if in.HorizonDays < 1 || in.HorizonDays > maxSuggestHorizonDays {
		return in, ErrInvalidAllocation{"horizon_days", fmt.Sprintf("must be between 1 and %d", maxSuggestHorizonDays)}
	}
	if in.Limit == 0 {
		in.Limit = defaultSuggestLimit
	}
	if in.Limit < 1 || in.Limit > maxSuggestLimit {
		return in, ErrInvalidAllocation{"limit", fmt.Sprintf("must be between 1 and %d", maxSuggestLimit)}
	}
	return in, nil
}

// slotDemand is what one request needs from the calendar.
type slotDemand struct {
	duration, setup int
	release         time.Time
	blocked         string
}

func (r *sqliteRepository) slotDemand(ctx context.Context, item SlotRequest) (slotDemand, error) {
	demand := slotDemand{duration: item.DurationMinutes}
	if item.WorkItemID == "" {
		return demand, nil
	}
	if _, err := workItem(ctx, r.db, item.WorkItemID); err != nil {
		return demand, err
	}
	remaining, known, err := r.remainingSchedulableMinutesOn(ctx, r.db, item.WorkItemID)
	if err != nil {
		return demand, err
	}
	policy, err := nativeSessionPolicy(ctx, r.db, item.WorkItemID)
	if err != nil {
		return demand, err
	}
	if policy.Policy != nil {
		demand.setup = policy.Policy.SetupMinutes
	}
	if demand.duration == 0 {
		demand.duration = min(remaining, maxSuggestedSession)
		if p := policy.Policy; p != nil && p.AllowSplit && p.MaximumMinutes > 0 {
			demand.duration = min(demand.duration, p.MaximumMinutes)
		}
	}
	switch {
	case demand.duration <= 0:
		demand.blocked = "Nothing is left to place: the estimate is already on the calendar."
	case known && demand.duration > remaining:
		demand.blocked = fmt.Sprintf("The %d-minute session exceeds the %d minutes still to place.", demand.duration, remaining)
	}
	if demand.blocked != "" {
		return demand, nil
	}
	if err := checkNativeSession(policy.Policy, Allocation{DurationMinutes: demand.duration, SetupMinutes: demand.setup}, remaining, known); err != nil {
		demand.blocked = err.Error()
		return demand, nil
	}
	release, reason, err := placementReadiness(ctx, r.db, item.WorkItemID)
	if err != nil {
		return demand, err
	}
	demand.release, demand.blocked = release, reason
	return demand, nil
}

// SuggestSlots ranks open placements with the same day model as placement
// and preview. Items are placed in order, so a batch never overlaps itself.
func (r *sqliteRepository) SuggestSlots(ctx context.Context, in SuggestSlotsInput) (SlotSuggestionSet, error) {
	location, err := r.feedLocation(ctx, r.db)
	if err != nil {
		return SlotSuggestionSet{}, err
	}
	now := r.clock.Now().In(location)
	today := now.Format(civilDayLayout)
	if in.FromDate == "" {
		in.FromDate = today
	}
	if in.FromDate < today {
		return SlotSuggestionSet{}, ErrInvalidAllocation{"from_local_date", "must not be in the past"}
	}
	in.StartMinutes = max(in.StartMinutes, r.earliestStartOn(in.FromDate, location))
	revision, err := scheduleRevision(ctx, r.db)
	if err != nil {
		return SlotSuggestionSet{}, err
	}
	first, _ := time.Parse(civilDayLayout, in.FromDate)
	days := map[string]*daySchedule{}
	day := func(date string) (*daySchedule, error) {
		if loaded, ok := days[date]; ok {
			return loaded, nil
		}
		loaded, err := r.daySchedule(ctx, r.db, date, "")
		if err != nil {
			return nil, err
		}
		days[date] = &loaded
		return &loaded, nil
	}
	out := SlotSuggestionSet{BaseRevision: revision}
	for _, item := range in.Items {
		demand, err := r.slotDemand(ctx, item)
		if err != nil {
			return SlotSuggestionSet{}, err
		}
		result := SlotSuggestions{WorkItemID: item.WorkItemID, DurationMinutes: demand.duration, BlockedReason: demand.blocked}
		if demand.blocked == "" {
			var candidates []SuggestedSlot
			for offset := range in.HorizonDays {
				date := first.AddDate(0, 0, offset).Format(civilDayLayout)
				schedule, err := day(date)
				if err != nil {
					return SlotSuggestionSet{}, err
				}
				earliest := 0
				if date == in.FromDate {
					earliest = in.StartMinutes
				}
				if slot, ok := schedule.earliestSlot(date, earliest, demand, item.NotAfterDate); ok {
					candidates = append(candidates, slot)
				}
			}
			result.Slots = rankSlots(candidates, item.NotAfterDate, in.Limit)
			if len(result.Slots) == 0 {
				result.BlockedReason = fmt.Sprintf("No open %d-minute slot in the next %d days.", demand.duration+demand.setup, in.HorizonDays)
			} else {
				best := result.Slots[0]
				// Later items in the batch see this one as taken.
				placed := Allocation{Title: suggestedTitle(ctx, r, item), LocalDate: best.LocalDate, StartMinutes: best.StartMinutes, DurationMinutes: demand.duration, SetupMinutes: demand.setup}
				days[best.LocalDate].allocations = append(days[best.LocalDate].allocations, placed)
				days[best.LocalDate].reserve(placed)
			}
		}
		out.Suggestions = append(out.Suggestions, result)
	}
	return out, nil
}

func suggestedTitle(ctx context.Context, r *sqliteRepository, item SlotRequest) string {
	if item.WorkItemID == "" {
		return ""
	}
	work, err := workItem(ctx, r.db, item.WorkItemID)
	if err != nil {
		return ""
	}
	return work.Title
}

// earliestSlot is the first open start on the day that holds the session
// within working hours and the day's remaining room.
func (d daySchedule) earliestSlot(date string, earliest int, demand slotDemand, due string) (SuggestedSlot, bool) {
	occupancy := demand.duration + demand.setup
	if occupancy > d.breathingRoom() {
		return SuggestedSlot{}, false
	}
	if !demand.release.IsZero() {
		releaseDay := demand.release.In(d.location).Format(civilDayLayout)
		switch {
		case releaseDay > date:
			return SuggestedSlot{}, false
		case releaseDay == date:
			release := demand.release.In(d.location)
			earliest = max(earliest, (release.Hour()*60+release.Minute()+14)/15*15)
		}
	}
	free := d.freeIntervals(occupancy)
	start, ok := placement.FirstFit(free, earliest, occupancy)
	if !ok {
		return SuggestedSlot{}, false
	}
	for _, gap := range free {
		if placement.Contains([]capacityInterval{gap}, start, start+occupancy) {
			return d.describeSlot(date, start, gap, demand, due), true
		}
	}
	return SuggestedSlot{}, false
}

func (d daySchedule) describeSlot(date string, start int, gap capacityInterval, demand slotDemand, due string) SuggestedSlot {
	occupancy := demand.duration + demand.setup
	slot := SuggestedSlot{LocalDate: date, StartMinutes: start, DurationMinutes: demand.duration, FreeAfterMinutes: d.breathingRoom() - occupancy}
	if anchor, ok := d.blockEndingAt(start); ok {
		slot.Reasons, slot.AnchorTitle = append(slot.Reasons, SlotAfterBlock), anchor
	}
	for _, window := range d.unprotected {
		if window.Start == start {
			slot.Reasons = append(slot.Reasons, SlotStartOfHours)
		}
	}
	if start == gap.Start && gap.End-start-occupancy < minFreeIntervalMinutes {
		slot.Reasons = append(slot.Reasons, SlotSnugFit)
	}
	if slot.FreeAfterMinutes*2 >= placement.UnionMinutes(d.availability) {
		slot.Reasons = append(slot.Reasons, SlotRoomyDay)
	}
	if due != "" && date <= due {
		slot.Reasons = append(slot.Reasons, SlotBeforeDue)
	}
	return slot
}

// blockEndingAt names a counted block (event, routine, imported entry or
// planned work) that ends exactly where a slot starts.
func (d daySchedule) blockEndingAt(minute int) (string, bool) {
	for _, hold := range append(append(append([]DayHold(nil), d.native...), d.routines...), d.external.holds...) {
		if hold.End == minute && hold.Title != "" {
			return hold.Title, true
		}
	}
	for _, a := range d.allocations {
		if !a.Dated && a.StartMinutes+a.SetupMinutes+a.DurationMinutes == minute && a.Title != "" {
			return a.Title, true
		}
	}
	return "", false
}

// rankSlots keeps one slot per day: the earliest slot that meets the date
// limit is best; alternatives follow on later days.
func rankSlots(candidates []SuggestedSlot, due string, limit int) []SuggestedSlot {
	var ranked []SuggestedSlot
	if due != "" {
		for _, slot := range candidates {
			if slot.LocalDate <= due {
				ranked = append(ranked, slot)
			}
		}
		for _, slot := range candidates {
			if slot.LocalDate > due {
				ranked = append(ranked, slot)
			}
		}
	} else {
		ranked = candidates
	}
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	for i := range ranked {
		if i == 0 {
			ranked[i].Best = true
			ranked[i].Reasons = append([]string{SlotEarliestFit}, ranked[i].Reasons...)
		}
		ranked[i].Reason = slotProse(ranked[i])
	}
	return ranked
}

// slotProse is an English fallback; clients phrase reasons from the codes.
func slotProse(slot SuggestedSlot) string {
	var parts []string
	for _, reason := range slot.Reasons {
		switch reason {
		case SlotAfterBlock:
			parts = append(parts, fmt.Sprintf("right after %s", slot.AnchorTitle))
		case SlotStartOfHours:
			parts = append(parts, "first thing in your hours")
		case SlotSnugFit:
			parts = append(parts, "fills the gap")
		case SlotEarliestFit:
			parts = append(parts, "the earliest time that fits")
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "an open stretch")
	}
	text := strings.Join(parts, ", ")
	return strings.ToUpper(text[:1]) + text[1:] + fmt.Sprintf("; leaves %s free.", minutesProse(slot.FreeAfterMinutes))
}

func minutesProse(minutes int) string {
	switch {
	case minutes < 60:
		return fmt.Sprintf("%d min", minutes)
	case minutes%60 == 0:
		return fmt.Sprintf("%d h", minutes/60)
	default:
		return fmt.Sprintf("%d h %02d", minutes/60, minutes%60)
	}
}

// firstOpenStart is where SuggestSlots would put a reservation's session on
// date: the earliest open start within the day's hours and room, never
// before now. The reservation itself is excluded from the day it leaves.
func (r *sqliteRepository) firstOpenStart(ctx context.Context, db database.SQLExecutor, a Allocation, date string) (int, error) {
	day, err := r.daySchedule(ctx, db, date, a.ID)
	if err != nil {
		return 0, err
	}
	release, blocked, err := placementReadiness(ctx, db, a.WorkItemID)
	if err != nil {
		return 0, err
	}
	if blocked != "" {
		return 0, ErrAllocationConflict{Reason: blocked}
	}
	demand := slotDemand{duration: a.DurationMinutes, setup: a.SetupMinutes, release: release}
	slot, ok := day.earliestSlot(date, r.earliestStartOn(date, day.location), demand, "")
	if !ok {
		return 0, ErrAllocationConflict{Reason: fmt.Sprintf("%s has no open %d-minute slot", date, demand.duration+demand.setup)}
	}
	return slot.StartMinutes, nil
}

// earliestStartOn is the first start SuggestSlots offers on date: the next
// quarter hour today, so a suggestion is never already late, else midnight.
func (r *sqliteRepository) earliestStartOn(date string, location *time.Location) int {
	now := r.clock.Now().In(location)
	if date != now.Format(civilDayLayout) {
		return 0
	}
	return (elapsedMinutes(date, now) + 14) / 15 * 15
}
