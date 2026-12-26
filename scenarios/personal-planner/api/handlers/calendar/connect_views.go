package calendar

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	"google.golang.org/protobuf/types/known/timestamppb"

	"personal-planner/handlers/portfoliostatus"
	d "personal-planner/internal/calendar"
	"personal-planner/internal/portfolioread"
)

// Wire vocabularies: one table per enum so each mapping lives in one place.
var (
	sourceGroups = map[string]v.CalendarSourceGroup{
		d.SourceGroupPlanner: v.CalendarSourceGroup_CALENDAR_SOURCE_GROUP_PLANNER, d.SourceGroupCalendar: v.CalendarSourceGroup_CALENDAR_SOURCE_GROUP_CONNECTED_CALENDAR,
		d.SourceGroupApp: v.CalendarSourceGroup_CALENDAR_SOURCE_GROUP_APP, d.SourceGroupMachine: v.CalendarSourceGroup_CALENDAR_SOURCE_GROUP_MACHINE,
	}
	sourceKinds = map[string]v.CalendarSourceKind{
		d.SourceKindMe: v.CalendarSourceKind_CALENDAR_SOURCE_KIND_ME, d.SourceKindFYI: v.CalendarSourceKind_CALENDAR_SOURCE_KIND_FYI,
	}
	feedKinds = map[string]v.CalendarFeedItemKind{
		d.FeedNativeEvent: v.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_NATIVE_EVENT, d.FeedImportedEvent: v.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_IMPORTED_EVENT,
		d.FeedRoutine: v.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ROUTINE, d.FeedAllocation: v.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ALLOCATION,
		d.FeedDateTag: v.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_DATE_TAG, d.FeedActivity: v.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_ACTIVITY,
		d.FeedTimeRequest: v.CalendarFeedItemKind_CALENDAR_FEED_ITEM_KIND_TIME_REQUEST,
	}
	slotReasons = map[string]v.SlotReason{
		d.SlotEarliestFit: v.SlotReason_SLOT_REASON_EARLIEST_FIT, d.SlotAfterBlock: v.SlotReason_SLOT_REASON_AFTER_BLOCK,
		d.SlotStartOfHours: v.SlotReason_SLOT_REASON_START_OF_HOURS, d.SlotSnugFit: v.SlotReason_SLOT_REASON_SNUG_FIT,
		d.SlotRoomyDay: v.SlotReason_SLOT_REASON_ROOMY_DAY, d.SlotBeforeDue: v.SlotReason_SLOT_REASON_BEFORE_DUE,
	}
)

func kindFromProto(kind v.CalendarSourceKind) (string, bool) {
	for key, value := range sourceKinds {
		if value == kind {
			return key, true
		}
	}
	return "", false
}

func (h *connectHandler) ListCalendarSources(ctx context.Context, _ *connect.Request[v.ListCalendarSourcesRequest]) (*connect.Response[v.ListCalendarSourcesResponse], error) {
	sources, err := h.deps.Service.ListSources(ctx)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	out := &v.ListCalendarSourcesResponse{ColorTokens: d.SourceColorTokens()}
	for _, source := range sources {
		out.Sources = append(out.Sources, sourceToProto(source))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) UpdateCalendarSource(ctx context.Context, req *connect.Request[v.UpdateCalendarSourceRequest]) (*connect.Response[v.UpdateCalendarSourceResponse], error) {
	in := d.UpdateSourceInput{ID: req.Msg.Id, ExpectedRevision: req.Msg.ExpectedRevision, ColorToken: req.Msg.ColorToken, Muted: req.Msg.Muted}
	if req.Msg.Kind != nil {
		kind, ok := kindFromProto(req.Msg.GetKind())
		if !ok {
			return nil, d.ToConnectError(d.ErrInvalidAllocation{Field: "kind", Reason: "must be me or fyi"})
		}
		in.Kind = &kind
	}
	source, err := h.deps.Service.UpdateSource(ctx, in)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.UpdateCalendarSourceResponse{Source: sourceToProto(source)}), nil
}

func sourceToProto(s d.CalendarSource) *v.CalendarSource {
	out := &v.CalendarSource{
		Id: s.ID, Group: sourceGroups[s.Group], GroupLabel: s.GroupLabel, Name: s.Name, Kind: sourceKinds[s.Kind],
		ColorToken: s.ColorToken, Locked: s.Locked, Muted: s.Muted, ReadOnly: s.ReadOnly, Shared: s.Shared, Primary: s.Primary,
		ConnectionId: s.ConnectionID, SyncStatus: s.SyncStatus, Revision: s.Revision,
	}
	if !s.LastSyncAt.IsZero() {
		out.LastSyncAt = timestamppb.New(s.LastSyncAt)
	}
	return out
}

func (h *connectHandler) ListCalendarFeed(ctx context.Context, req *connect.Request[v.ListCalendarFeedRequest]) (*connect.Response[v.ListCalendarFeedResponse], error) {
	var portfolio portfolioread.SyncStatus
	if sync := h.deps.Portfolio; sync != nil {
		if err := sync.RefreshIfDue(ctx); err != nil {
			h.deps.Logger.Printf("calendar feed: Portfolio refresh: %v", err)
			return nil, connect.NewError(connect.CodeInternal, errors.New("Planner could not save the Portfolio schedule"))
		}
	}
	feed, err := h.deps.Service.ListFeed(ctx, req.Msg.StartLocalDate, req.Msg.EndLocalDate)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	if sync := h.deps.Portfolio; sync != nil {
		if portfolio, err = sync.Current(ctx); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("Planner could not read the Portfolio schedule"))
		}
	}
	var projection wireProjection
	out := &v.ListCalendarFeedResponse{Timezone: feed.Timezone, ExternalFreshness: feed.ExternalFreshness, Items: make([]*v.CalendarFeedItem, 0, len(feed.Items)),
		Portfolio: portfoliostatus.ToProto(portfolio)}
	for _, item := range feed.Items {
		out.Items = append(out.Items, &v.CalendarFeedItem{
			Id: item.ID, Kind: feedKinds[item.Kind], SourceId: item.SourceID, Title: item.Title, Location: item.Location,
			StartLocalDate: item.StartDate, StartMinute: projection.number(item.StartMinute, "feed.start_minute"),
			EndLocalDate: item.EndDate, EndMinute: projection.number(item.EndMinute, "feed.end_minute"),
			DateOnly: item.DateOnly, AnyTime: item.AnyTime, Counts: item.Counts, ReadOnly: item.ReadOnly, Completed: item.Completed,
			RefId: item.RefID, WorkItemId: item.WorkItemID, Link: item.Link, OpenUrl: item.OpenURL, Status: item.Status, Revision: item.Revision,
			Flexible: item.Flexible, DueLocalDate: item.DueDate, MissesDue: item.MissesDue,
		})
	}
	return wireResponse(&projection, out)
}

func (h *connectHandler) ListDayCapacity(ctx context.Context, req *connect.Request[v.ListDayCapacityRequest]) (*connect.Response[v.ListDayCapacityResponse], error) {
	result, err := h.deps.Service.ListDayCapacity(ctx, req.Msg.StartLocalDate, req.Msg.EndLocalDate)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.ListDayCapacityResponse{Timezone: result.Timezone, ExternalFreshness: result.ExternalFreshness}
	for _, day := range result.Days {
		wire := &v.DayCapacity{
			LocalDate: day.LocalDate, WholeDay: projection.capacity(day.WholeDay), DayOff: day.DayOff,
			WorkingWindows: projection.intervals(day.WorkingWindows), FreeIntervals: projection.intervals(day.FreeIntervals),
			CountedBusyMinutes:   projection.number(day.CountedBusyMinutes, "day.counted_busy_minutes"),
			UncountedBusyMinutes: projection.number(day.UncountedBusyMinutes, "day.uncounted_busy_minutes"),
			OverByMinutes:        projection.number(day.OverByMinutes, "day.over_by_minutes"),
		}
		if day.RemainingToday != nil {
			wire.RemainingToday = projection.capacity(*day.RemainingToday)
		}
		out.Days = append(out.Days, wire)
	}
	return wireResponse(&projection, out)
}

func (p *wireProjection) intervals(items []d.MinuteInterval) []*v.MinuteInterval {
	out := make([]*v.MinuteInterval, 0, len(items))
	for _, item := range items {
		out = append(out, &v.MinuteInterval{StartMinute: p.number(item.Start, "interval.start_minute"), EndMinute: p.number(item.End, "interval.end_minute")})
	}
	return out
}

func (h *connectHandler) SuggestSlots(ctx context.Context, req *connect.Request[v.SuggestSlotsRequest]) (*connect.Response[v.SuggestSlotsResponse], error) {
	in := d.SuggestSlotsInput{FromDate: req.Msg.FromLocalDate, StartMinutes: int(req.Msg.StartMinutes), HorizonDays: int(req.Msg.HorizonDays), Limit: int(req.Msg.Limit)}
	for _, item := range req.Msg.Items {
		in.Items = append(in.Items, d.SlotRequest{WorkItemID: item.GetWorkItemId(), DurationMinutes: int(item.GetDurationMinutes()), NotAfterDate: item.GetNotAfterDate()})
	}
	result, err := h.deps.Service.SuggestSlots(ctx, in)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	var projection wireProjection
	out := &v.SuggestSlotsResponse{BaseRevision: result.BaseRevision}
	for _, suggestion := range result.Suggestions {
		wire := &v.SlotSuggestions{WorkItemId: suggestion.WorkItemID, BlockedReason: suggestion.BlockedReason,
			DurationMinutes: projection.number(suggestion.DurationMinutes, "suggestion.duration_minutes")}
		for _, slot := range suggestion.Slots {
			reasons := make([]v.SlotReason, 0, len(slot.Reasons))
			for _, reason := range slot.Reasons {
				reasons = append(reasons, slotReasons[reason])
			}
			wire.Slots = append(wire.Slots, &v.SuggestedSlot{
				LocalDate: slot.LocalDate, Reasons: reasons, AnchorTitle: slot.AnchorTitle, Reason: slot.Reason, Best: slot.Best,
				StartMinutes:     projection.number(slot.StartMinutes, "slot.start_minutes"),
				DurationMinutes:  projection.number(slot.DurationMinutes, "slot.duration_minutes"),
				FreeAfterMinutes: projection.number(slot.FreeAfterMinutes, "slot.free_after_minutes"),
			})
		}
		out.Suggestions = append(out.Suggestions, wire)
	}
	return wireResponse(&projection, out)
}
