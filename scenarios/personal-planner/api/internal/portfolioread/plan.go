package portfolioread

import (
	"encoding/json"
	"math"
	"sort"
)

// Portfolio's own source ids for the plannable sections (schedule v2.1).
const (
	PlansSource     = "portfolio.plans"
	ForecastsSource = "portfolio.forecasts"
)

// Event time meanings Portfolio states per event. A v2.0 producer wrote
// TimeUnspecified on every event; readers treat it as due-by-day.
const (
	TimeAppointment = "appointment"
	TimeDueByDay    = "due-by-day"
	TimeUnspecified = "unspecified"
)

// Milestone date sources: the plan's wanted date, or Portfolio's forecast
// for a line's next step when no wanted date exists.
const (
	DateWanted   = "wanted"
	DateForecast = "forecast"
)

// Plan is everything Portfolio publishes that may need the owner's time.
// Actions are owner actions from the operator schedule; Milestones and
// Reviews are day markers; Recurring is weekly owner time with no fixed slot.
type Plan struct {
	Actions    []ActionableEvent
	Milestones []Milestone
	Reviews    []Review
	Recurring  []RecurringTime
}

// LineRef names the Portfolio line a plan row belongs to. LineStatus is the
// line's own state (active, held, parked); readers decide what an inactive
// line still shows.
type LineRef struct {
	Line, LineTitle, LineStatus string
}

// Milestone is one open, dated Portfolio milestone.
type Milestone struct {
	LineRef
	// ID is the milestone id within its line ("M3"); Ref is "O15:M3".
	ID, Ref, Title, Status string
	// Date is the day marker: the wanted date, else the forecast's low end.
	Date       string
	DateSource string // DateWanted or DateForecast
	// Low and High bound Portfolio's forecast when it published one ("" otherwise).
	Low, High string
}

// Review is a line's next dated review.
type Review struct {
	LineRef
	Date string
}

// RecurringTime is owner time a line needs every week. Portfolio records no
// day or time for it; PerWeek may be fractional (0.5 is every other week).
type RecurringTime struct {
	LineRef
	ID, Title, Kind string
	Minutes         int
	PerWeek         float64
}

// PlanFrom reads the plannable rows of a schedule. A nil feed has none; a
// feed from a producer before minor version 1 has only Actions.
func PlanFrom(feed *ScheduleEnvelope) Plan {
	if feed == nil {
		return Plan{}
	}
	plan := Plan{Actions: ActionableEvents(feed)}
	if sourceIsAvailable(feed, PlansSource) {
		plan.Milestones = Milestones(feed.Milestones)
		plan.Reviews = Reviews(feed.Reviews)
		plan.Recurring = Recurring(feed.Recurring)
	}
	return plan
}

type lineRow struct {
	ID         string `json:"id"`
	Line       string `json:"line"`
	LineTitle  string `json:"lineTitle"`
	LineStatus string `json:"lineStatus"`
}

func (r lineRow) ref() LineRef {
	title := r.LineTitle
	if title == "" {
		title = r.Line
	}
	return LineRef{Line: r.Line, LineTitle: title, LineStatus: r.LineStatus}
}

// Milestones decodes the milestones section, skipping malformed or
// duplicated rows, ordered by date then line and id.
func Milestones(rows []json.RawMessage) []Milestone {
	var out []Milestone
	seen := map[string]bool{}
	for _, raw := range rows {
		var row struct {
			lineRow
			Milestone, Title, Status, Date, DateSource, Low, High string
		}
		if json.Unmarshal(raw, &row) != nil || row.Line == "" || row.Milestone == "" || seen[row.ID] ||
			!civilDate(row.Date) || (row.DateSource != DateWanted && row.DateSource != DateForecast) ||
			(row.Low != "" && !civilDate(row.Low)) || (row.High != "" && !civilDate(row.High)) || row.High < row.Low {
			continue
		}
		seen[row.ID] = true
		title := row.Title
		if title == "" {
			title = row.Milestone
		}
		out = append(out, Milestone{LineRef: row.ref(), ID: row.Milestone, Ref: row.Line + ":" + row.Milestone, Title: title,
			Status: row.Status, Date: row.Date, DateSource: row.DateSource, Low: row.Low, High: row.High})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].Ref < out[j].Ref
	})
	return out
}

// Reviews decodes the reviews section: one dated review per line.
func Reviews(rows []json.RawMessage) []Review {
	var out []Review
	seen := map[string]bool{}
	for _, raw := range rows {
		var row struct {
			lineRow
			Date string
		}
		if json.Unmarshal(raw, &row) != nil || row.Line == "" || seen[row.Line] || !civilDate(row.Date) {
			continue
		}
		seen[row.Line] = true
		out = append(out, Review{LineRef: row.ref(), Date: row.Date})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].Line < out[j].Line
	})
	return out
}

// Recurring decodes the recurring section, keeping only rows that need
// positive time.
func Recurring(rows []json.RawMessage) []RecurringTime {
	var out []RecurringTime
	seen := map[string]bool{}
	for _, raw := range rows {
		var row struct {
			lineRow
			Title, Kind string
			Minutes     float64
			PerWeek     float64 `json:"perWeek"`
		}
		if json.Unmarshal(raw, &row) != nil || row.ID == "" || row.Line == "" || row.Title == "" || seen[row.ID] ||
			row.Minutes <= 0 || row.PerWeek <= 0 || math.IsInf(row.PerWeek, 0) {
			continue
		}
		seen[row.ID] = true
		out = append(out, RecurringTime{LineRef: row.ref(), ID: row.ID, Title: row.Title, Kind: row.Kind,
			Minutes: int(math.Ceil(row.Minutes)), PerWeek: row.PerWeek})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func sourceIsAvailable(feed *ScheduleEnvelope, id string) bool {
	for _, src := range feed.Sources {
		if src.ID == id && src.Availability == "available" {
			return true
		}
	}
	return false
}

// Plan is the plannable rows of the schedule the Inbox and Today show.
func (v ScheduleView) Plan() Plan { return PlanFrom(v.Shown()) }
