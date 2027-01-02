package calendar

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/workspace"
)

// Feed item kinds.
const (
	FeedNativeEvent   = "native_event"
	FeedImportedEvent = "imported_event"
	FeedRoutine       = "routine"
	FeedAllocation    = "allocation"
	FeedDateTag       = "date_tag"
	FeedActivity      = "activity"
	// FeedTimeRequest is an app's placed time request that does not need
	// the owner (internal/requests); it never counts.
	FeedTimeRequest = "time_request"
)

// FeedItem places one calendar item in the workspace's civil time. Timed
// items end at the exclusive (EndDate, EndMinute), which is on a later date
// for an overnight item. Date-only items have zero minutes and an exclusive
// end date.
type FeedItem struct {
	ID, Kind, SourceID, Title, Location string
	StartDate, EndDate                  string
	StartMinute, EndMinute              int
	DateOnly, AnyTime                   bool
	Counts, ReadOnly, Completed         bool
	RefID, WorkItemID, Link, Status     string
	// OpenURL is the one absolute address the UI opens: an app item's Link
	// in its owning app for the browser asking, or an imported event's page
	// at its provider. "" when there is nowhere to open.
	OpenURL  string
	Revision int64
	// Flexible work the planner placed and may move; DueDate is its due day
	// and MissesDue says it was placed after it because nothing fit before.
	Flexible  bool
	DueDate   string
	MissesDue bool
}

type Feed struct {
	Timezone, ExternalFreshness string
	Items                       []FeedItem
}

// FeedContributor adds items owned by another boundary (app date tags,
// machine activity). Contributed items never count against the day.
type FeedContributor func(ctx context.Context, start, end string, location *time.Location) ([]FeedItem, error)

func (r *sqliteRepository) feedLocation(ctx context.Context, db database.SQLExecutor) (*time.Location, error) {
	owner := eventOwnerSubject(ctx)
	if owner == "" {
		return time.UTC, nil
	}
	return workspace.ReadTimezone(ctx, db, owner)
}

func (r *sqliteRepository) ListFeed(ctx context.Context, start, end string) (Feed, error) {
	if _, err := civilRange(start, end); err != nil {
		return Feed{}, err
	}
	location, err := r.feedLocation(ctx, r.db)
	if err != nil {
		return Feed{}, err
	}
	kinds, err := loadSourceKinds(ctx, r.db)
	if err != nil {
		return Feed{}, err
	}
	feed := Feed{Timezone: location.String()}
	for _, read := range []func(context.Context, string, string, *time.Location, sourceKinds) ([]FeedItem, error){
		r.nativeFeed, r.importedFeed, r.routineFeed, r.allocationFeed,
	} {
		items, err := read(ctx, start, end, location, kinds)
		if err != nil {
			return Feed{}, err
		}
		feed.Items = append(feed.Items, items...)
	}
	for _, date := range []string{start, end} {
		freshness, _, err := r.externalFreshness(ctx, r.db, date)
		if err != nil {
			return Feed{}, err
		}
		feed.ExternalFreshness = mergeFreshness(feed.ExternalFreshness, freshness)
	}
	return feed, nil
}

// civilSpan converts an instant range into the workspace's civil coordinates.
func civilSpan(start, end time.Time, location *time.Location) (string, int, string, int) {
	from, to := start.In(location), end.In(location)
	return from.Format(time.DateOnly), from.Hour()*60 + from.Minute(), to.Format(time.DateOnly), to.Hour()*60 + to.Minute()
}

func (r *sqliteRepository) nativeFeed(ctx context.Context, start, end string, location *time.Location, kinds sourceKinds) ([]FeedItem, error) {
	events, err := r.ListEvents(ctx, start, end)
	if err != nil {
		return nil, err
	}
	items := make([]FeedItem, 0, len(events))
	for _, e := range events {
		source := nativeEventSourceID(e)
		item := FeedItem{
			ID: "event:" + e.ID, Kind: FeedNativeEvent, SourceID: source, Title: e.Title, Location: e.Location,
			Counts: e.Availability == "busy" && kinds.counts(source), RefID: e.ID, Revision: e.Revision,
		}
		if e.AllDay {
			item.DateOnly, item.StartDate, item.EndDate = true, e.StartDate, e.EndDateExclusive
		} else {
			startAt, startErr := time.Parse(time.RFC3339Nano, e.StartAt)
			endAt, endErr := time.Parse(time.RFC3339Nano, e.EndAt)
			if startErr != nil || endErr != nil {
				return nil, ErrInvalidCalendarData{Field: "event time"}
			}
			item.StartDate, item.StartMinute, item.EndDate, item.EndMinute = civilSpan(startAt, endAt, location)
		}
		if item.StartDate <= end && (item.EndDate > start || item.EndDate == start && !item.DateOnly && item.EndMinute > 0) {
			items = append(items, item)
		}
	}
	return items, nil
}

func nextCivilDate(date string) string {
	day, _ := time.Parse(time.DateOnly, date)
	return day.AddDate(0, 0, 1).Format(time.DateOnly)
}

// importedFeed joins each occurrence's civil-day slices back into one item.
// Titles and places are the owner's own data and appear only here (D1).
func (r *sqliteRepository) importedFeed(ctx context.Context, start, end string, _ *time.Location, kinds sourceKinds) ([]FeedItem, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT e.connection_id,e.calendar_id,e.id,e.occurrence_key,e.title,e.local_date,e.start_minutes,e.duration_minutes,e.busy,e.all_day,e.location,e.link
		FROM imported_events e JOIN provider_connections c ON c.id=e.connection_id
		WHERE e.local_date>=? AND e.local_date<=? AND e.status='active' AND c.status<>'disconnected'
		ORDER BY e.connection_id,e.occurrence_key,e.local_date,e.start_minutes,e.id`, start, end)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, err
	}
	defer rows.Close()
	var items []FeedItem
	index := map[string]int{}
	for rows.Next() {
		var connectionID, calendarID, id, occurrence, title, date, place, link string
		var startMinute, duration int
		var busy, allDay bool
		if err := rows.Scan(&connectionID, &calendarID, &id, &occurrence, &title, &date, &startMinute, &duration, &busy, &allDay, &place, &link); err != nil {
			return nil, err
		}
		if occurrence == "" {
			occurrence = id
		}
		key := connectionID + "\x00" + occurrence
		endDate, endMinute := date, startMinute+duration
		if endMinute >= 1440 {
			endDate, endMinute = nextCivilDate(date), endMinute-1440
		}
		if allDay {
			endDate, endMinute, startMinute = nextCivilDate(date), 0, 0
		}
		if i, seen := index[key]; seen {
			items[i].EndDate, items[i].EndMinute = endDate, endMinute
			continue
		}
		source := ConnectedCalendarSourceID(connectionID, calendarID)
		index[key] = len(items)
		items = append(items, FeedItem{
			ID: "imported:" + connectionID + ":" + occurrence, Kind: FeedImportedEvent, SourceID: source,
			Title: title, Location: place, Link: link, OpenURL: link, StartDate: date, StartMinute: startMinute,
			EndDate: endDate, EndMinute: endMinute, DateOnly: allDay, ReadOnly: true, RefID: occurrence,
			Counts: busy && kinds.counts(source),
		})
	}
	return items, rows.Err()
}

func (r *sqliteRepository) routineFeed(ctx context.Context, start, end string, location *time.Location, kinds sourceKinds) ([]FeedItem, error) {
	occurrences, err := r.listRoutineOccurrencesOn(ctx, r.db, start, end)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, err
	}
	routines, err := r.listRoutinesOn(ctx, r.db)
	if err != nil {
		return nil, err
	}
	revisions := make(map[string]int64, len(routines))
	for _, routine := range routines {
		revisions[routine.ID] = routine.Revision
	}
	counts := kinds.counts(SourcePlannerRoutines)
	items := make([]FeedItem, 0, len(occurrences))
	for _, o := range occurrences {
		item := FeedItem{
			ID: "routine:" + o.RoutineID + ":" + o.LocalDate, Kind: FeedRoutine, SourceID: SourcePlannerRoutines,
			Title: o.Title, Counts: counts, RefID: o.RoutineID, Revision: revisions[o.RoutineID], Status: o.Kind,
		}
		item.StartDate, item.StartMinute, item.EndDate, item.EndMinute = civilSpan(o.StartAt, o.StartAt.Add(time.Duration(o.DurationMinutes)*time.Minute), location)
		items = append(items, item)
	}
	return items, nil
}

func (r *sqliteRepository) allocationFeed(ctx context.Context, start, end string, _ *time.Location, _ sourceKinds) ([]FeedItem, error) {
	allocations, err := listAllocations(ctx, r.db, start, end)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(allocations))
	for _, a := range allocations {
		ids = append(ids, a.WorkItemID)
	}
	sources, err := WorkSourceIDs(ctx, r.db, ids)
	if err != nil {
		return nil, err
	}
	standings, err := FlexibleStandings(ctx, r.db, ids)
	if err != nil {
		return nil, err
	}
	items := make([]FeedItem, 0, len(allocations))
	for _, a := range allocations {
		source := sources[a.WorkItemID]
		item := FeedItem{
			ID: "allocation:" + a.ID, Kind: FeedAllocation, SourceID: source, Title: a.Title,
			StartDate: a.LocalDate, EndDate: a.LocalDate, Counts: true, Completed: a.WorkCompleted,
			RefID: a.ID, WorkItemID: a.WorkItemID, Status: a.State, Revision: a.Revision, AnyTime: a.Dated,
			Flexible: a.Flexible,
		}
		if standing, ok := standings[a.WorkItemID]; ok && a.Flexible {
			item.DueDate, item.MissesDue = standing.DueDate, standing.Outcome == FlexibleLate
		}
		if !a.Dated {
			item.StartMinute = a.StartMinutes
			item.EndMinute = a.StartMinutes + a.SetupMinutes + a.DurationMinutes
			if item.EndMinute >= 1440 {
				item.EndDate, item.EndMinute = nextCivilDate(a.LocalDate), item.EndMinute-1440
			}
		}
		items = append(items, item)
	}
	// Missed blocks stay on their original day as non-counting history so the
	// owner can see what slipped and where it moved. Capacity never reads them.
	missed, err := listAllocationsInState(ctx, r.db, start, end, "missed")
	if err != nil {
		return nil, err
	}
	if len(missed) > 0 {
		missedIDs := make([]string, 0, len(missed))
		for _, a := range missed {
			missedIDs = append(missedIDs, a.WorkItemID)
		}
		missedSources, err := WorkSourceIDs(ctx, r.db, missedIDs)
		if err != nil {
			return nil, err
		}
		for _, a := range missed {
			item := FeedItem{
				ID: "missed:" + a.ID, Kind: FeedAllocation, SourceID: missedSources[a.WorkItemID], Title: a.Title,
				StartDate: a.LocalDate, EndDate: a.LocalDate, Counts: false, Completed: a.WorkCompleted,
				RefID: a.ID, WorkItemID: a.WorkItemID, Status: "missed", Revision: a.Revision, AnyTime: a.Dated,
			}
			if !a.Dated {
				item.StartMinute = a.StartMinutes
				item.EndMinute = a.StartMinutes + a.SetupMinutes + a.DurationMinutes
				if item.EndMinute >= 1440 {
					item.EndDate, item.EndMinute = nextCivilDate(a.LocalDate), item.EndMinute-1440
				}
			}
			items = append(items, item)
		}
	}
	return items, nil
}

// sortFeed orders items by start, date-only items first within a day.
func sortFeed(items []FeedItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.StartDate != b.StartDate {
			return a.StartDate < b.StartDate
		}
		if a.DateOnly != b.DateOnly {
			return a.DateOnly
		}
		if a.StartMinute != b.StartMinute {
			return a.StartMinute < b.StartMinute
		}
		return a.ID < b.ID
	})
}
