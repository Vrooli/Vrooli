package timing

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/timing"

	"nutrition-planner/internal/plannerlink"
	"nutrition-planner/internal/reminders"
	internal "nutrition-planner/internal/timing"
	"nutrition-planner/internal/workspace"
)

type connectHandler struct {
	service    *Service
	workspaces workspace.Service
}

// NewConnectHandler serves the timing contract over the given service.
func NewConnectHandler(service *Service, workspaces workspace.Service) *connectHandler {
	return &connectHandler{service: service, workspaces: workspaces}
}

func (h *connectHandler) scope(ctx context.Context, workspaceID string) error {
	if workspaceID == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("workspace_id is required"))
	}
	if _, err := h.workspaces.Get(ctx, workspaceID, workspace.LocalOwnerSubject); err != nil {
		var missing workspace.ErrNotFound
		if errors.As(err, &missing) {
			return connect.NewError(connect.CodeNotFound, err)
		}
		var forbidden workspace.ErrForbidden
		if errors.As(err, &forbidden) {
			return connect.NewError(connect.CodePermissionDenied, err)
		}
		return connect.NewError(connect.CodeInternal, err)
	}
	return nil
}

func (h *connectHandler) GetMealTiming(ctx context.Context, req *connect.Request[v1.GetMealTimingRequest]) (*connect.Response[v1.GetMealTimingResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	state, err := h.service.read(ctx, req.Msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &v1.GetMealTimingResponse{Timezone: state.zone}
	for _, window := range state.profile.Windows() {
		response.Windows = append(response.Windows, windowToProto(window))
	}
	return connect.NewResponse(response), nil
}

func (h *connectHandler) ListPlannerBlocks(ctx context.Context, req *connect.Request[v1.ListPlannerBlocksRequest]) (*connect.Response[v1.ListPlannerBlocksResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	return h.blocks(ctx, req.Msg)
}

func (h *connectHandler) SyncPlannerBlocks(ctx context.Context, req *connect.Request[v1.ListPlannerBlocksRequest]) (*connect.Response[v1.ListPlannerBlocksResponse], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	if err := h.service.Sync(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return h.blocks(ctx, req.Msg)
}

func (h *connectHandler) blocks(ctx context.Context, msg *v1.ListPlannerBlocksRequest) (*connect.Response[v1.ListPlannerBlocksResponse], error) {
	loc, _, err := h.service.Timing.Location(ctx, msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	from, to := msg.FromDate, msg.ToDate
	if from == "" {
		from = h.service.Clock.Now().In(loc).Format(time.DateOnly)
	}
	if to == "" {
		to = horizon(from, plannerlink.HorizonDays)
	}
	if _, err := time.Parse(time.DateOnly, from); err != nil || to < from {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("from_date and to_date must be ordered YYYY-MM-DD dates"))
	}
	prefs, err := h.service.Reminders.Preferences(ctx, msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	blocks, err := h.service.Links.Blocks(ctx, msg.WorkspaceId, from, to)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	connection, err := h.service.Links.Connection(ctx, msg.WorkspaceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &v1.ListPlannerBlocksResponse{Planner: connectionToProto(connection)}
	for _, block := range blocks {
		if !block.Wanted {
			continue
		}
		item := &v1.PlannerBlock{
			Date: block.Date, SlotName: block.SlotName, Kind: block.Kind, Minutes: int32(block.Minutes), State: string(block.State),
			RecipeName: block.RecipeName, Preferred: windowToProto(block.Window),
		}
		if block.Placement != nil {
			item.PlacedDate, item.PlacedStartMinute, item.PlacedMinutes = block.Placement.Date, int32(block.Placement.StartMinute), int32(block.Placement.Minutes)
		}
		owner, date, minute := reminders.BlockOwner(block, prefs)
		item.ReminderOwner = string(owner)
		if owner == reminders.OwnerNutrition {
			if day, err := time.ParseInLocation(time.DateOnly, date, loc); err == nil {
				lead := time.Duration(prefs[categoryKey(block.Kind)].LeadMinutes) * time.Minute
				at := time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, loc).Add(-lead)
				item.ReminderAt = at.Format(time.RFC3339)
			}
		}
		response.Blocks = append(response.Blocks, item)
	}
	return connect.NewResponse(response), nil
}

func categoryKey(kind string) string {
	for _, category := range reminders.Categories {
		if category.BlockKind == kind {
			return category.Key
		}
	}
	return ""
}

func (h *connectHandler) GetReminderSettings(ctx context.Context, req *connect.Request[v1.GetReminderSettingsRequest]) (*connect.Response[v1.ReminderSettings], error) {
	if err := h.scope(ctx, req.Msg.WorkspaceId); err != nil {
		return nil, err
	}
	return h.settings(ctx, req.Msg.WorkspaceId)
}

func (h *connectHandler) UpdateReminderSettings(ctx context.Context, req *connect.Request[v1.UpdateReminderSettingsRequest]) (*connect.Response[v1.ReminderSettings], error) {
	m := req.Msg
	if err := h.scope(ctx, m.WorkspaceId); err != nil {
		return nil, err
	}
	if m.Timezone != "" {
		if err := h.service.Timing.SetTimezone(ctx, m.WorkspaceId, m.Timezone, h.service.Clock.Now()); err != nil {
			if errors.Is(err, internal.ErrInvalidTimezone) {
				return nil, connect.NewError(connect.CodeInvalidArgument, err)
			}
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	prefs := make([]reminders.Preference, 0, len(m.Categories))
	for _, category := range m.Categories {
		prefs = append(prefs, reminders.Preference{Key: category.Key, Enabled: category.Enabled, LeadMinutes: int(category.LeadMinutes)})
	}
	if err := h.service.Reminders.SavePreferences(ctx, m.WorkspaceId, prefs); err != nil {
		if errors.Is(err, reminders.ErrInvalidPreference) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return h.settings(ctx, m.WorkspaceId)
}

func (h *connectHandler) settings(ctx context.Context, workspaceID string) (*connect.Response[v1.ReminderSettings], error) {
	prefs, err := h.service.Reminders.Preferences(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	_, zone, err := h.service.Timing.Location(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	delivery, err := h.service.Reminders.Delivery(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	connection, err := h.service.Links.Connection(ctx, workspaceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	response := &v1.ReminderSettings{
		Timezone: zone,
		Delivery: &v1.ReminderDelivery{
			State: string(delivery.State), LastSentAt: stamp(delivery.LastSentAt), LastAttemptAt: stamp(delivery.LastAttemptAt), LastError: delivery.LastError,
		},
		Planner: connectionToProto(connection),
	}
	for _, category := range reminders.Categories {
		pref := prefs[category.Key]
		response.Categories = append(response.Categories, &v1.ReminderCategory{Key: category.Key, Enabled: pref.Enabled, LeadMinutes: int32(pref.LeadMinutes)})
	}
	return connect.NewResponse(response), nil
}

func windowToProto(window internal.Window) *v1.TimingWindow {
	return &v1.TimingWindow{
		Activity: string(window.Activity), SlotName: window.Slot, DayGroup: string(window.Group), StartMinute: int32(window.Start),
		EndMinute: int32(window.End), Strength: window.Strength, Samples: int32(window.Samples), Basis: string(window.Basis),
	}
}

func connectionToProto(connection plannerlink.Connection) *v1.PlannerConnection {
	return &v1.PlannerConnection{State: connection.State(), LastSyncedAt: stamp(connection.LastSyncedAt), LastError: connection.LastError}
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
