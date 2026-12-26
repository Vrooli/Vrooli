package review

import (
	"context"
	"errors"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"

	r "personal-planner/internal/review"
	"personal-planner/internal/workspaceaccess"
)

// Reminders serves the owner's reminder settings, the honest phone delivery
// state and the reminders due now. Only the verified, linked owner of a bound
// workspace may choose phone delivery or learn the sender's setup state.
type Reminders struct {
	db      *database.RoutedDB
	clock   schedule.Clock
	sources r.Sources
}

func NewReminders(db *database.RoutedDB, clock schedule.Clock, sources r.Sources) Reminders {
	return Reminders{db: db, clock: clock, sources: sources}
}

// linkedOwner is the caller's canonical subject when they own this bound
// workspace, else "".
func (rm Reminders) linkedOwner(ctx context.Context) string {
	p, _ := identity.PrincipalFromContext(ctx)
	key, err := workspaceaccess.OwnerKey(ctx)
	if err != nil || database.IsTestMode(ctx) || p.CanonicalSubject == "" || key != workspaceaccess.PartitionKey("bound", "", p.CanonicalSubject) {
		return ""
	}
	return p.CanonicalSubject
}

func (rm Reminders) view(ctx context.Context, settings r.Settings) (*v.ReminderSettingsView, error) {
	linked := rm.linkedOwner(ctx) != ""
	setup := rm.sources.Setup
	if !linked {
		setup = nil // an unlinked caller never probes sender setup
	}
	delivery, err := r.ReadDelivery(ctx, rm.db, setup, linked)
	if err != nil {
		return nil, err
	}
	var apps []r.App
	if rm.sources.Apps != nil {
		apps = rm.sources.Apps()
	}
	return reminderViewToProto(settings, apps, delivery), nil
}

func reminderError(err error) error {
	var invalid r.InvalidSettings
	switch {
	case errors.As(err, &invalid), errors.Is(err, r.ErrPhoneNeedsLinkedOwner):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.Is(err, r.ErrSettingsConflict):
		return connect.NewError(connect.CodeAborted, err)
	}
	return connect.NewError(connect.CodeInternal, errors.New("reminder settings are temporarily unavailable"))
}

func (h *connectHandler) GetReminderSettings(ctx context.Context, _ *connect.Request[v.GetReminderSettingsRequest]) (*connect.Response[v.GetReminderSettingsResponse], error) {
	rm := h.deps.Reminders
	settings, err := r.ReadSettings(ctx, rm.db)
	if err != nil {
		return nil, reminderError(err)
	}
	view, err := rm.view(ctx, settings)
	if err != nil {
		return nil, reminderError(err)
	}
	return connect.NewResponse(&v.GetReminderSettingsResponse{View: view}), nil
}

func (h *connectHandler) SetReminderSettings(ctx context.Context, req *connect.Request[v.SetReminderSettingsRequest]) (*connect.Response[v.SetReminderSettingsResponse], error) {
	rm := h.deps.Reminders
	in := req.Msg.GetSettings()
	if in == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("settings are required"))
	}
	update := r.SettingsUpdate{Enabled: in.GetEnabled(), QuietStartMinutes: int(in.GetQuietStartMinute()), QuietEndMinutes: int(in.GetQuietEndMinute()),
		Choices: map[string]r.Choice{}, MutedApps: in.GetMutedAppIds()}
	for _, c := range in.GetChoices() {
		update.Choices[c.GetCategory()] = r.Choice{On: c.GetOn(), Phone: c.GetPhone(), LeadMinutes: int(c.GetLeadMinutes()), Minute: int(c.GetMinute()), Weekday: int(c.GetWeekday())}
	}
	settings, err := r.SaveSettings(ctx, rm.db, update, req.Msg.GetExpectedRevision(), rm.linkedOwner(ctx))
	if err != nil {
		return nil, reminderError(err)
	}
	view, err := rm.view(ctx, settings)
	if err != nil {
		return nil, reminderError(err)
	}
	return connect.NewResponse(&v.SetReminderSettingsResponse{View: view}), nil
}

func (h *connectHandler) ListDueReminders(ctx context.Context, _ *connect.Request[v.ListDueRemindersRequest]) (*connect.Response[v.ListDueRemindersResponse], error) {
	rm := h.deps.Reminders
	p, _ := identity.PrincipalFromContext(ctx)
	owner := p.OwnerSubject()
	if owner == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("reminders need a signed-in workspace owner"))
	}
	key, _ := workspaceaccess.OwnerKey(ctx)
	notices, err := r.DueReminders(ctx, rm.db, rm.sources, rm.clock, key, owner)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("reminders are temporarily unavailable"))
	}
	out := make([]*v.DueReminder, 0, len(notices))
	for _, n := range notices {
		out = append(out, &v.DueReminder{Id: n.ID, Category: n.Category, Title: n.Title, Body: n.Body, OpenPath: n.Page, ExpiresAt: n.ExpiresAt.UTC().Format(time.RFC3339)})
	}
	return connect.NewResponse(&v.ListDueRemindersResponse{Reminders: out}), nil
}

var (
	groupsToProto = map[r.Group]v.ReminderGroup{
		r.GroupCalendar: v.ReminderGroup_REMINDER_GROUP_CALENDAR, r.GroupWork: v.ReminderGroup_REMINDER_GROUP_WORK,
		r.GroupApps: v.ReminderGroup_REMINDER_GROUP_APPS, r.GroupGoals: v.ReminderGroup_REMINDER_GROUP_GOALS,
		r.GroupReviews: v.ReminderGroup_REMINDER_GROUP_REVIEWS, r.GroupFocus: v.ReminderGroup_REMINDER_GROUP_FOCUS,
		r.GroupMachine: v.ReminderGroup_REMINDER_GROUP_MACHINE,
	}
	timingsToProto = map[r.Timing]v.ReminderTiming{
		r.TimingEvent: v.ReminderTiming_REMINDER_TIMING_EVENT, r.TimingLead: v.ReminderTiming_REMINDER_TIMING_LEAD,
		r.TimingDay: v.ReminderTiming_REMINDER_TIMING_DAY, r.TimingDaily: v.ReminderTiming_REMINDER_TIMING_DAILY,
		r.TimingWeekly: v.ReminderTiming_REMINDER_TIMING_WEEKLY,
	}
	deliveryStatesToProto = map[r.DeliveryState]v.ReminderDeliveryState{
		r.DeliveryStateReady:                v.ReminderDeliveryState_REMINDER_DELIVERY_STATE_READY,
		r.DeliveryStateFailing:              v.ReminderDeliveryState_REMINDER_DELIVERY_STATE_FAILING,
		r.DeliveryStateSenderNotAuthorized:  v.ReminderDeliveryState_REMINDER_DELIVERY_STATE_SENDER_NOT_AUTHORIZED,
		r.DeliveryStateNotConfigured:        v.ReminderDeliveryState_REMINDER_DELIVERY_STATE_NOT_CONFIGURED,
		r.DeliveryStateNotLinked:            v.ReminderDeliveryState_REMINDER_DELIVERY_STATE_NOT_LINKED,
		r.DeliveryStateAuthorityUnavailable: v.ReminderDeliveryState_REMINDER_DELIVERY_STATE_AUTHORITY_UNAVAILABLE,
	}
)

func int32s(values []int) []int32 {
	out := make([]int32, len(values))
	for i, value := range values {
		out[i] = int32(value)
	}
	return out
}

func reminderViewToProto(s r.Settings, apps []r.App, d r.Delivery) *v.ReminderSettingsView {
	view := &v.ReminderSettingsView{
		Revision: s.Revision,
		Settings: &v.ReminderSettings{Enabled: s.Enabled, QuietStartMinute: int32(s.QuietStartMinutes), QuietEndMinute: int32(s.QuietEndMinutes),
			MutedAppIds: append([]string{}, s.MutedApps...)},
		Delivery: &v.ReminderDelivery{State: deliveryStatesToProto[d.State], PhoneAllowed: d.PhoneAllowed},
	}
	if !d.LastAcceptedAt.IsZero() {
		view.Delivery.LastAcceptedAt = d.LastAcceptedAt.Format(time.RFC3339)
	}
	for _, c := range r.Categories {
		category := &v.ReminderCategory{Key: c.Key, Group: groupsToProto[c.Group], Timing: timingsToProto[c.Timing],
			DisplayName: c.DisplayName, Description: c.Summary, WorkingHours: c.WorkingHours}
		if c.Timing == r.TimingLead {
			category.LeadChoices = int32s(r.LeadChoices())
		}
		view.Categories = append(view.Categories, category)
		choice := s.Choices[c.Key]
		view.Settings.Choices = append(view.Settings.Choices, &v.ReminderChoice{Category: c.Key, On: choice.On, Phone: choice.Phone,
			LeadMinutes: int32(choice.LeadMinutes), Minute: int32(choice.Minute), Weekday: int32(choice.Weekday)})
	}
	for _, app := range apps {
		view.Apps = append(view.Apps, &v.ReminderApp{AppId: app.ID, DisplayName: app.Name, On: !slices.Contains(s.MutedApps, app.ID)})
	}
	return view
}
