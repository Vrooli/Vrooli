package workspace

import (
	"context"

	"connectrpc.com/connect"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/workspace"
	"google.golang.org/protobuf/types/known/timestamppb"

	d "personal-planner/internal/workspace"
)

// vocabulary pairs a stored word with its wire enum, in one table per enum.
type vocabulary[E ~int32] map[string]E

func (v vocabulary[E]) wire(word string) E { return v[word] }

// word maps an enum back; UNSPECIFIED or unknown values become "", which
// validation rejects with the field name.
func (v vocabulary[E]) word(value E) string {
	for word, candidate := range v {
		if candidate == value {
			return word
		}
	}
	return ""
}

var (
	skyModes = vocabulary[v.SkyMode]{"auto": v.SkyMode_SKY_MODE_AUTO, "day": v.SkyMode_SKY_MODE_DAY, "night": v.SkyMode_SKY_MODE_NIGHT}
	scenery  = vocabulary[v.Scenery]{"full": v.Scenery_SCENERY_FULL, "reduced": v.Scenery_SCENERY_REDUCED, "off": v.Scenery_SCENERY_OFF}
	inboxTab = vocabulary[v.InboxTab]{"all": v.InboxTab_INBOX_TAB_ALL, "mine": v.InboxTab_INBOX_TAB_MINE, "apps": v.InboxTab_INBOX_TAB_APPS}
	reviews  = vocabulary[v.ReviewMode]{"close_day": v.ReviewMode_REVIEW_MODE_CLOSE_DAY, "week": v.ReviewMode_REVIEW_MODE_WEEK, "estimates": v.ReviewMode_REVIEW_MODE_ESTIMATES}
	panes    = vocabulary[v.SettingsPane]{
		"appearance": v.SettingsPane_SETTINGS_PANE_APPEARANCE, "hours": v.SettingsPane_SETTINGS_PANE_HOURS,
		"planning": v.SettingsPane_SETTINGS_PANE_PLANNING, "reminders": v.SettingsPane_SETTINGS_PANE_REMINDERS,
		"calendars": v.SettingsPane_SETTINGS_PANE_CALENDARS, "sharing": v.SettingsPane_SETTINGS_PANE_SHARING,
		"data": v.SettingsPane_SETTINGS_PANE_DATA, "about": v.SettingsPane_SETTINGS_PANE_ABOUT,
	}
	views   = vocabulary[v.CalendarViewMode]{"day": v.CalendarViewMode_CALENDAR_VIEW_MODE_DAY, "week": v.CalendarViewMode_CALENDAR_VIEW_MODE_WEEK, "month": v.CalendarViewMode_CALENDAR_VIEW_MODE_MONTH}
	lenses  = vocabulary[v.CalendarLens]{"everything": v.CalendarLens_CALENDAR_LENS_EVERYTHING, "needs_me": v.CalendarLens_CALENDAR_LENS_NEEDS_ME, "just_so_i_know": v.CalendarLens_CALENDAR_LENS_JUST_SO_I_KNOW}
	density = vocabulary[v.CalendarDensity]{"compact": v.CalendarDensity_CALENDAR_DENSITY_COMPACT, "comfortable": v.CalendarDensity_CALENDAR_DENSITY_COMFORTABLE}
	hours   = vocabulary[v.CalendarHours]{"yours": v.CalendarHours_CALENDAR_HOURS_YOURS, "full_day": v.CalendarHours_CALENDAR_HOURS_FULL_DAY}
	fyi     = vocabulary[v.FyiDisplay]{"lane": v.FyiDisplay_FYI_DISPLAY_LANE, "blocks": v.FyiDisplay_FYI_DISPLAY_BLOCKS, "hidden": v.FyiDisplay_FYI_DISPLAY_HIDDEN}
)

func (h *connectHandler) GetPreferences(ctx context.Context, _ *connect.Request[v.GetPreferencesRequest]) (*connect.Response[v.GetPreferencesResponse], error) {
	p, err := h.deps.Service.GetPreferences(ctx)
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.GetPreferencesResponse{Preferences: preferencesToProto(p)}), nil
}

func (h *connectHandler) UpdatePreferences(ctx context.Context, req *connect.Request[v.UpdatePreferencesRequest]) (*connect.Response[v.UpdatePreferencesResponse], error) {
	p, err := h.deps.Service.UpdatePreferences(ctx, d.UpdatePreferencesInput{
		Preferences: preferencesFromProto(req.Msg.GetPreferences()), ExpectedRevision: req.Msg.ExpectedRevision, Sections: req.Msg.Sections,
	})
	if err != nil {
		return nil, d.ToConnectError(err)
	}
	return connect.NewResponse(&v.UpdatePreferencesResponse{Preferences: preferencesToProto(p)}), nil
}

func preferencesToProto(p d.Preferences) *v.WorkspacePreferences {
	a, n, c := p.Appearance, p.Navigation, p.Calendar
	out := &v.WorkspacePreferences{
		Appearance: &v.AppearancePreferences{SkyMode: skyModes.wire(a.SkyMode), Scenery: scenery.wire(a.Scenery), AmbientLife: a.AmbientLife, Calm: a.Calm},
		Navigation: &v.NavigationPreferences{
			RailCollapsed: n.RailCollapsed, InboxTab: inboxTab.wire(n.InboxTab), InboxOneAtATime: n.InboxOneAtATime,
			ReviewMode: reviews.wire(n.ReviewMode), SettingsPane: panes.wire(n.SettingsPane),
		},
		Calendar: &v.CalendarPreferences{
			View: views.wire(c.View), Lens: lenses.wire(c.Lens), Density: density.wire(c.Density), Hours: hours.wire(c.Hours),
			ShowWeekends: c.ShowWeekends, ShowFullness: c.ShowFullness, FyiDisplay: fyi.wire(c.FyiDisplay),
			HiddenSourceIds: c.HiddenSourceIDs, ActiveViewId: c.ActiveViewID,
		},
		Planning: &v.PlanningPreferences{FocusCountsDown: p.Planning.FocusCountsDown, AskActualOnFinish: p.Planning.AskActualOnFinish},
		Revision: p.Revision,
	}
	if place := a.SkyPlace; place != nil {
		out.Appearance.SkyPlace = &v.SkyPlace{Name: place.Name, Latitude: place.Latitude, Longitude: place.Longitude, FromDevice: place.FromDevice}
	}
	for _, view := range c.SavedViews {
		out.Calendar.SavedViews = append(out.Calendar.SavedViews, &v.SavedCalendarView{
			Id: view.ID, Name: view.Name, Lens: lenses.wire(view.Lens), HiddenSourceIds: view.HiddenSourceIDs, FyiDisplay: fyi.wire(view.FyiDisplay), BuiltIn: view.BuiltIn,
		})
	}
	if !p.UpdatedAt.IsZero() {
		out.UpdatedAt = timestamppb.New(p.UpdatedAt)
	}
	return out
}

func preferencesFromProto(p *v.WorkspacePreferences) d.Preferences {
	a, n, c := p.GetAppearance(), p.GetNavigation(), p.GetCalendar()
	out := d.Preferences{
		Appearance: d.AppearancePreferences{SkyMode: skyModes.word(a.GetSkyMode()), Scenery: scenery.word(a.GetScenery()), AmbientLife: a.GetAmbientLife(), Calm: a.GetCalm()},
		Navigation: d.NavigationPreferences{
			RailCollapsed: n.RailCollapsed, InboxTab: inboxTab.word(n.GetInboxTab()), InboxOneAtATime: n.GetInboxOneAtATime(),
			ReviewMode: reviews.word(n.GetReviewMode()), SettingsPane: panes.word(n.GetSettingsPane()),
		},
		Calendar: d.CalendarPreferences{
			View: views.word(c.GetView()), Lens: lenses.word(c.GetLens()), Density: density.word(c.GetDensity()), Hours: hours.word(c.GetHours()),
			ShowWeekends: c.GetShowWeekends(), ShowFullness: c.GetShowFullness(), FyiDisplay: fyi.word(c.GetFyiDisplay()),
			HiddenSourceIDs: nonNil(c.GetHiddenSourceIds()), SavedViews: []d.SavedCalendarView{}, ActiveViewID: c.GetActiveViewId(),
		},
		Planning: d.PlanningPreferences{
			FocusCountsDown: p.GetPlanning().GetFocusCountsDown(), AskActualOnFinish: p.GetPlanning().GetAskActualOnFinish(),
		},
	}
	if place := a.GetSkyPlace(); place != nil {
		out.Appearance.SkyPlace = &d.SkyPlace{Name: place.Name, Latitude: place.Latitude, Longitude: place.Longitude, FromDevice: place.FromDevice}
	}
	for _, view := range c.GetSavedViews() {
		out.Calendar.SavedViews = append(out.Calendar.SavedViews, d.SavedCalendarView{
			ID: view.Id, Name: view.Name, Lens: lenses.word(view.Lens), HiddenSourceIDs: nonNil(view.HiddenSourceIds), FyiDisplay: fyi.word(view.FyiDisplay), BuiltIn: view.BuiltIn,
		})
	}
	return out
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
