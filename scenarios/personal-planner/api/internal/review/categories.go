package review

// The reminder category table. Each row is one thing the Planner can remind
// the owner about: what decides its moment (Timing), whether it waits for
// working hours, its defaults, and the catalog copy declared to Notification
// Hub. Settings, the dispatcher, the in-app list, the Settings pane and the
// scenario's .vrooli/notifications.json all read this one table;
// TestNotificationManifestMirrorsTheCategoryTable keeps the manifest in step.

// Group is the Settings heading a category is listed under.
type Group string

const (
	GroupCalendar Group = "calendar"
	GroupWork     Group = "work"
	GroupApps     Group = "apps"
	GroupGoals    Group = "goals"
	GroupReviews  Group = "reviews"
	GroupFocus    Group = "focus"
	GroupMachine  Group = "machine"
)

// Timing is how a category's moment is chosen.
type Timing string

const (
	// TimingEvent fires when the fact happens (a timer boundary, a finished job).
	TimingEvent Timing = "event"
	// TimingLead fires LeadMinutes before something starts.
	TimingLead Timing = "lead"
	// TimingDay fires once on the day something is due.
	TimingDay Timing = "day"
	// TimingDaily fires every day at Minute.
	TimingDaily Timing = "daily"
	// TimingWeekly fires once a week on Weekday at Minute.
	TimingWeekly Timing = "weekly"
)

// Category keys. They are also the Notification Hub category keys.
const (
	CategoryCalendarEvents     = "calendar-events"
	CategoryCalendarConnection = "calendar-connection"
	CategoryWorkBlocks         = "work-blocks"
	CategoryPortfolioActions   = "portfolio-actions"
	CategoryWorkOverdue        = "work-overdue"
	CategoryAppTime            = "app-time"
	CategoryGoalDates          = "goal-dates"
	CategoryPlanRisk           = "plan-risk"
	CategoryDailyReview        = "daily-review"
	CategoryWeeklyReview       = "weekly-review"
	CategoryLineReviews        = "line-reviews"
	CategoryFocusBoundary      = "focus-boundary"
	CategoryWrapUp             = "wrap-up"
	CategoryActivityFinished   = "activity-finished"
)

// leadChoices are the lead times offered for TimingLead, in minutes.
var leadChoices = []int{0, 5, 10, 15, 30, 60}

// Category is one row of the table.
type Category struct {
	Key    string
	Group  Group
	Timing Timing
	// WorkingHours holds day-level notices until the day's working hours
	// start and drops them after the hours end. Timed starts follow the
	// block itself, which the placer keeps inside working hours.
	WorkingHours bool
	// Defaults before the owner chooses. Phone is opt-in everywhere: the
	// first save by the linked owner is what names the recipient.
	DefaultOn            bool
	DefaultLead          int
	DefaultMinute        int
	DefaultWeekday       int
	DisplayName, Summary string
	// Page is where tapping the notice opens the Planner.
	Page string
}

// Categories is the table, in Settings order.
var Categories = []Category{
	{Key: CategoryCalendarEvents, Group: GroupCalendar, Timing: TimingLead, DefaultOn: true, DefaultLead: 10, Page: "/calendar",
		DisplayName: "Calendar events", Summary: "Before an event that needs you starts."},
	{Key: CategoryCalendarConnection, Group: GroupCalendar, Timing: TimingEvent, DefaultOn: true, Page: "/settings/calendars",
		DisplayName: "Calendar connection", Summary: "When a connected calendar needs you to sign in again."},
	{Key: CategoryWorkBlocks, Group: GroupWork, Timing: TimingLead, DefaultOn: true, DefaultLead: 5, Page: "/",
		DisplayName: "Planned work", Summary: "Before a task or flexible block on your plan starts."},
	{Key: CategoryPortfolioActions, Group: GroupWork, Timing: TimingLead, WorkingHours: true, DefaultOn: true, DefaultLead: 10, Page: "/",
		DisplayName: "Portfolio actions", Summary: "Each Portfolio action by name, before its planned time or on its day."},
	{Key: CategoryWorkOverdue, Group: GroupWork, Timing: TimingDay, WorkingHours: true, Page: "/",
		DisplayName: "Unfinished blocks", Summary: "Once a day, when planned blocks ended without being finished."},
	{Key: CategoryAppTime, Group: GroupApps, Timing: TimingLead, DefaultOn: true, DefaultLead: 10, Page: "/",
		DisplayName: "Time apps asked for", Summary: "Before time another app asked for starts, such as meal prep."},
	{Key: CategoryGoalDates, Group: GroupGoals, Timing: TimingDay, WorkingHours: true, DefaultOn: true, Page: "/goals",
		DisplayName: "Goals and milestones due", Summary: "On the day a goal target or a milestone is due."},
	{Key: CategoryPlanRisk, Group: GroupGoals, Timing: TimingEvent, WorkingHours: true, DefaultOn: true, Page: "/goals",
		DisplayName: "Plan at risk", Summary: "When the forecast for your plan moves from on track to at risk."},
	{Key: CategoryDailyReview, Group: GroupReviews, Timing: TimingDaily, DefaultOn: true, DefaultMinute: 17 * 60, Page: "/review",
		DisplayName: "Close the day", Summary: "At your chosen time, until the day is closed."},
	{Key: CategoryWeeklyReview, Group: GroupReviews, Timing: TimingWeekly, DefaultOn: true, DefaultWeekday: 1, DefaultMinute: 9 * 60, Page: "/review",
		DisplayName: "Weekly review", Summary: "At your chosen time, until the week’s top three are chosen."},
	{Key: CategoryLineReviews, Group: GroupReviews, Timing: TimingDay, WorkingHours: true, DefaultOn: true, Page: "/",
		DisplayName: "Portfolio line reviews", Summary: "On the day a Portfolio line is due for review."},
	{Key: CategoryFocusBoundary, Group: GroupFocus, Timing: TimingEvent, DefaultOn: true, Page: "/?focus=1",
		DisplayName: "Focus timer", Summary: "When a focus or break period ends."},
	{Key: CategoryWrapUp, Group: GroupFocus, Timing: TimingLead, DefaultOn: true, DefaultLead: 15, Page: "/?focus=1",
		DisplayName: "Wrap up before an event", Summary: "While you focus, before an event that needs you."},
	{Key: CategoryActivityFinished, Group: GroupMachine, Timing: TimingEvent, Page: "/calendar",
		DisplayName: "Machine jobs finished", Summary: "When a training run, backup or other job you follow finishes."},
}

var categoryByKey = func() map[string]Category {
	out := make(map[string]Category, len(Categories))
	for _, c := range Categories {
		out[c.Key] = c
	}
	return out
}()

// LookupCategory returns the row for key.
func LookupCategory(key string) (Category, bool) {
	c, ok := categoryByKey[key]
	return c, ok
}

// LeadChoices are the offered lead times; a stored choice outside them stays valid.
func LeadChoices() []int { return append([]int(nil), leadChoices...) }

func (c Category) defaultChoice() Choice {
	choice := Choice{On: c.DefaultOn}
	switch c.Timing {
	case TimingLead:
		choice.LeadMinutes = c.DefaultLead
	case TimingDaily:
		choice.Minute = c.DefaultMinute
	case TimingWeekly:
		choice.Minute, choice.Weekday = c.DefaultMinute, c.DefaultWeekday
	}
	return choice
}
