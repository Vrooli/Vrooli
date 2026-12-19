// Package sourceintake owns the boundary between observed source facts and
// explicitly accepted Planner reservations.
package sourceintake

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/machineactivity"
)

const (
	AgentWorkSource        = "agent-work"
	AgentManagerSource     = "agent-manager"
	NutritionPlannerSource = "nutrition-planner"
	ContentDeskSource      = "content-desk"
	StorageManagerSource   = "storage-manager"
	ImageToolsSource       = "image-tools"
	contractVersion        = 1
	dateLayout             = "2006-01-02"
)

// Intent kinds. Human work can be reserved; a marker and machine activity
// never take the owner's time.
const (
	KindHumanWork = "human_work"
	KindMarker    = "marker"
	KindActivity  = "activity"
)

type Capability struct {
	ID                   string   `json:"id"`
	DisplayName          string   `json:"displayName"`
	SupportedKinds       []string `json:"supportedKinds"`
	SupportedObjectTypes []string `json:"supportedObjectTypes"`
	Version              int      `json:"version"`
	Validation           string   `json:"validation"`
	Live                 bool     `json:"live"`
	AllowedActions       []string `json:"allowedActions"`
	// ObjectTypeLabels names each supported object type for people
	// ("meal_prep" is "Meal prep"); every supported type has one.
	ObjectTypeLabels map[string]string `json:"objectTypeLabels"`
	// Scenario is the Vrooli app whose interface owns this source's owner
	// routes; empty for a source with no app (a fixture).
	Scenario string `json:"scenario,omitempty"`
	// Activity is set for a source that reports machine activity. Its object
	// types are FYI-only: Planner shows them and never schedules or counts them.
	Activity *ActivityFeed `json:"activity,omitempty"`
}

// ActivityFeed describes a source's machine activity.
type ActivityFeed struct {
	ObjectTypes []string `json:"objectTypes"`
	// EventType is the vrooli-events type the source publishes; Planner
	// receives it live through its activity subscription.
	EventType string `json:"eventType"`
}

func activityFeed(source string, objectTypes ...string) *ActivityFeed {
	return &ActivityFeed{ObjectTypes: objectTypes, EventType: machineactivity.EventType(source)}
}

// registry is the single list of sources Planner accepts. A source that
// reports machine activity carries the activity kind and its FYI object types.
var registry = []Capability{{
	ID: AgentWorkSource, DisplayName: "Agent work (fixture)", SupportedKinds: []string{KindHumanWork, KindMarker},
	SupportedObjectTypes: []string{"run_review", "run_marker"}, Version: contractVersion, ObjectTypeLabels: map[string]string{"run_review": "Run review", "run_marker": "Run marker"},
	Validation: "owner-presented observed revision", AllowedActions: []string{"preview", "accept", "release"},
}, {
	ID: AgentManagerSource, Scenario: AgentManagerSource, DisplayName: "Agent Manager", SupportedKinds: []string{KindHumanWork, KindActivity},
	SupportedObjectTypes: []string{"run_review", "agent_run"}, Version: contractVersion, ObjectTypeLabels: map[string]string{"run_review": "Run review", "agent_run": "Agent batch"},
	Validation: "owner-presented Agent Manager task revision; live scheduled agent batch activity", AllowedActions: []string{"preview", "accept", "release"},
	Live: true, Activity: activityFeed(AgentManagerSource, "agent_run"),
}, {
	ID: NutritionPlannerSource, Scenario: NutritionPlannerSource, DisplayName: "Nooch meal prep", SupportedKinds: []string{KindHumanWork},
	SupportedObjectTypes: []string{"meal_prep"}, Version: contractVersion, ObjectTypeLabels: map[string]string{"meal_prep": "Meal prep"},
	Validation: "owner-presented saved meal plan revision", AllowedActions: []string{"preview", "accept", "release"},
}, {
	ID: ContentDeskSource, Scenario: ContentDeskSource, DisplayName: "Content Desk", SupportedKinds: []string{KindHumanWork},
	SupportedObjectTypes: []string{ContentDeskObjectType}, Version: contractVersion, ObjectTypeLabels: map[string]string{ContentDeskObjectType: "Content work"},
	Validation: "approved owner metadata; Planner-owned estimate required when source effort is unknown", AllowedActions: []string{"preview", "accept", "release"},
}, {
	ID: StorageManagerSource, Scenario: StorageManagerSource, DisplayName: "Storage Manager", SupportedKinds: []string{KindActivity},
	SupportedObjectTypes: []string{"storage_job"}, Version: contractVersion, ObjectTypeLabels: map[string]string{"storage_job": "Storage job"},
	Validation: "live storage job activity", AllowedActions: []string{}, Live: true,
	Activity: activityFeed(StorageManagerSource, "storage_job"),
}, {
	ID: ImageToolsSource, Scenario: ImageToolsSource, DisplayName: "Image Tools", SupportedKinds: []string{KindActivity},
	SupportedObjectTypes: []string{"image_job"}, Version: contractVersion, ObjectTypeLabels: map[string]string{"image_job": "Image job"},
	Validation: "live image job activity", AllowedActions: []string{}, Live: true,
	Activity: activityFeed(ImageToolsSource, "image_job"),
}}

// Capabilities returns the registered sources in display order.
func Capabilities() []Capability {
	return slices.Clone(registry)
}

func capabilityFor(source string) (Capability, bool) {
	for _, capability := range registry {
		if capability.ID == source {
			return capability, true
		}
	}
	return Capability{}, false
}

// ObjectTypeLabel is the registered display label of a source object type,
// or the type itself when the source does not register it.
func ObjectTypeLabel(source, objectType string) string {
	if capability, ok := capabilityFor(source); ok {
		if label := capability.ObjectTypeLabels[objectType]; label != "" {
			return label
		}
	}
	return objectType
}

// ActivitySources returns the sources that report machine activity.
func ActivitySources() []Capability {
	out := []Capability{}
	for _, capability := range registry {
		if capability.Activity != nil {
			out = append(out, capability)
		}
	}
	return out
}

// isActivity reports whether a source object is FYI machine activity.
func isActivity(ref Reference) bool {
	capability, ok := capabilityFor(ref.AppID)
	return ok && capability.Activity != nil && slices.Contains(capability.Activity.ObjectTypes, ref.ObjectType)
}

type Delivery struct {
	CommandKey string `json:"idempotencyKey"`
	Intent     Intent `json:"intent"`
}

type Intent struct {
	SchemaVersion     int          `json:"schemaVersion"`
	Source            Reference    `json:"source"`
	Removed           bool         `json:"removed,omitempty"`
	Outcome           string       `json:"outcome,omitempty"`
	Title             string       `json:"title,omitempty"`
	Kind              string       `json:"kind,omitempty"`
	Attention         string       `json:"attention,omitempty"`
	Effort            *Effort      `json:"effort,omitempty"`
	Timing            *Timing      `json:"timing,omitempty"`
	Constraints       *Constraints `json:"constraints,omitempty"`
	OwnerRoute        string       `json:"ownerRoute,omitempty"`
	ObservedAt        *time.Time   `json:"observedAt,omitempty"`
	CompletionMeaning string       `json:"completionMeaning,omitempty"`
	OwnerStatus       string       `json:"ownerStatus,omitempty"`
	// Activity carries machine activity facts for an FYI activity object.
	Activity *machineactivity.Facts `json:"activity,omitempty"`
	// PlannerEstimateMinutes is set only by Planner's private estimate operation.
	PlannerEstimateMinutes *int `json:"plannerEstimateMinutes,omitempty"`
}

type Reference struct {
	AppID              string `json:"appId"`
	ObjectType         string `json:"objectType"`
	ObjectID           string `json:"objectId"`
	OccurrenceKey      string `json:"occurrenceKey,omitempty"`
	SourceRevision     string `json:"sourceRevision"`
	Sequence           int64  `json:"sequence"`
	SourceItemRevision int64  `json:"sourceItemRevision,omitempty"`
}

type Effort struct {
	Basis     string    `json:"basis"`
	Original  *int      `json:"originalEstimateMinutes,omitempty"`
	Remaining Remaining `json:"remaining"`
}

type Remaining struct {
	Central *int `json:"centralMinutes"`
	Low     *int `json:"lowMinutes,omitempty"`
	High    *int `json:"highMinutes,omitempty"`
}

type Timing struct {
	Zone            string   `json:"zone,omitempty"`
	PreferredDate   string   `json:"preferredLocalDate,omitempty"`
	WantedByDate    string   `json:"wantedByDate,omitempty"`
	EligibleWindows []Window `json:"eligibleWindows,omitempty"`
}

func (in Intent) usesPlannerTimezone() bool {
	return in.Source.AppID == NutritionPlannerSource && in.Source.ObjectType == "meal_prep" &&
		in.Timing != nil && len(in.Timing.EligibleWindows) == 0
}

type Window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type Constraints struct {
	Version        string    `json:"version"`
	ValidatedAt    time.Time `json:"validatedAt"`
	ValidUntil     time.Time `json:"validUntil"`
	AllowedActions []string  `json:"allowedActions"`
}

type Invalid struct{ Message string }

func (e Invalid) Error() string { return e.Message }

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

func ValidateDelivery(delivery Delivery, now time.Time) error {
	in := delivery.Intent
	src := in.Source
	capability, exists := capabilityFor(src.AppID)
	if !exists || in.SchemaVersion != capability.Version {
		return Invalid{"choose a registered source and supported schema version"}
	}
	if in.PlannerEstimateMinutes != nil {
		return Invalid{"Planner estimates must be entered through the Planner-owned estimate operation"}
	}
	if !slices.Contains(capability.SupportedObjectTypes, src.ObjectType) {
		return Invalid{"this source does not support that object type"}
	}
	if !identifier.MatchString(src.ObjectID) || !identifier.MatchString(src.SourceRevision) ||
		(src.OccurrenceKey != "" && !identifier.MatchString(src.OccurrenceKey)) || !identifier.MatchString(delivery.CommandKey) ||
		src.Sequence < 1 || src.Sequence > 1<<53-1 {
		return Invalid{"source references and delivery key must be valid"}
	}
	if in.Removed {
		if in.Outcome != "" && (src.AppID != AgentManagerSource || src.ObjectType != "run_review" || in.Outcome != "completed") {
			return Invalid{"source outcome is unsupported for this tombstone"}
		}
		if in.Title != "" || in.Kind != "" || in.Attention != "" || in.Effort != nil || in.Timing != nil || in.Constraints != nil || in.OwnerRoute != "" || in.ObservedAt != nil || in.CompletionMeaning != "" || in.OwnerStatus != "" || in.Activity != nil {
			return Invalid{"a source tombstone cannot include scheduling content"}
		}
		if src.AppID == ContentDeskSource && (src.SourceItemRevision != src.Sequence || src.SourceItemRevision < 1) {
			return Invalid{"Content Desk tombstone must preserve its item revision"}
		}
		return nil
	}
	if in.Outcome != "" {
		return Invalid{"source outcome requires a tombstone"}
	}
	if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Title) != in.Title || utf8.RuneCountInString(in.Title) > 140 || strings.ContainsAny(in.Title, "\x00\r\n") {
		return Invalid{"source title must contain 1 to 140 printable characters"}
	}
	if isActivity(src) {
		return validateActivity(in, now)
	}
	if in.Kind == KindActivity || in.Activity != nil {
		return Invalid{"machine activity requires a registered activity object type"}
	}
	if in.Timing == nil || in.Constraints == nil || !identifier.MatchString(in.Constraints.Version) {
		return Invalid{"source timing and versioned constraints are required"}
	}
	location := time.UTC
	if in.Timing.Zone == "" {
		if !in.usesPlannerTimezone() {
			return Invalid{"source timing must use an IANA timezone"}
		}
	} else {
		var err error
		location, err = time.LoadLocation(in.Timing.Zone)
		if err != nil || in.Timing.Zone == "Local" {
			return Invalid{"source timing must use an IANA timezone"}
		}
	}
	if in.Timing.PreferredDate != "" {
		parsed, err := time.ParseInLocation(dateLayout, in.Timing.PreferredDate, location)
		if err != nil || parsed.Format(dateLayout) != in.Timing.PreferredDate {
			return Invalid{"preferred date must be a civil date in the source timezone"}
		}
	}
	if in.Timing.WantedByDate != "" {
		parsed, err := time.ParseInLocation(dateLayout, in.Timing.WantedByDate, location)
		if err != nil || parsed.Format(dateLayout) != in.Timing.WantedByDate {
			return Invalid{"wanted-by must be a civil date in the source timezone"}
		}
	}
	if in.Constraints.ValidatedAt.IsZero() || in.Constraints.ValidatedAt.After(now.Add(2*time.Minute)) ||
		!in.Constraints.ValidUntil.After(in.Constraints.ValidatedAt) ||
		in.Constraints.ValidUntil.Sub(in.Constraints.ValidatedAt) > 30*24*time.Hour {
		return Invalid{"constraints need an ordered observation and expiry within 30 days"}
	}
	if len(in.Timing.EligibleWindows) > 16 {
		return Invalid{"at most 16 eligible windows are supported"}
	}
	for _, w := range in.Timing.EligibleWindows {
		if w.Start.IsZero() || !w.End.After(w.Start) || w.End.Sub(w.Start) > 24*time.Hour {
			return Invalid{"eligible windows must be ordered intervals of up to one day"}
		}
	}
	switch {
	case in.Kind == "marker" && src.ObjectType == "run_marker" && in.Attention == "none":
		if in.Effort != nil || len(in.Constraints.AllowedActions) != 0 || len(in.Timing.EligibleWindows) != 0 {
			return Invalid{"a passive milestone has no reservation or effort actions"}
		}
	case in.Kind == "human_work" && in.Attention == "exclusive" &&
		(src.ObjectType == "run_review" || src.ObjectType == "meal_prep" || src.AppID == ContentDeskSource && src.ObjectType == ContentDeskObjectType):
		action := "reserve_review"
		if src.ObjectType == "meal_prep" {
			action = "reserve_prep"
			if in.Timing.PreferredDate == "" {
				return Invalid{"meal prep requires the saved meal date"}
			}
		}
		if src.AppID == ContentDeskSource {
			action = "reserve_work"
			if in.Effort == nil || in.Effort.Basis != "source" || in.Effort.Original != nil || in.Effort.Remaining.Central != nil || in.Effort.Remaining.Low != nil || in.Effort.Remaining.High != nil {
				return Invalid{"Content Desk source effort must remain explicitly unknown"}
			}
			if src.SourceItemRevision != src.Sequence || src.SourceItemRevision < 1 || in.ObservedAt == nil || in.ObservedAt.IsZero() || in.OwnerRoute != "/content?workIntentId="+src.ObjectID || strings.TrimSpace(in.CompletionMeaning) == "" || in.OwnerStatus != "open" {
				return Invalid{"Content Desk item revision, observation, detail route, and completion meaning must be preserved"}
			}
		} else if src.SourceItemRevision != 0 || in.OwnerRoute != "" || in.ObservedAt != nil || in.CompletionMeaning != "" || in.OwnerStatus != "" {
			return Invalid{"owner metadata fields are only supported for Content Desk work"}
		}
		if len(in.Constraints.AllowedActions) != 1 || in.Constraints.AllowedActions[0] != action {
			return Invalid{"the source action must match the reservation kind"}
		}
		if src.AppID != ContentDeskSource && (in.Effort == nil || in.Effort.Basis != "source" || !validEffort(*in.Effort)) {
			return Invalid{"human effort must carry valid source estimates or an unknown remaining value"}
		}
	default:
		return Invalid{"source kind, object type, and required attention disagree"}
	}
	return nil
}

// validateActivity admits FYI machine activity: it has no effort, timing
// window, constraints or reservation actions, so nothing can schedule it or
// count it against the owner's day.
func validateActivity(in Intent, now time.Time) error {
	if in.Kind != KindActivity || in.Attention != "none" {
		return Invalid{"machine activity uses the activity kind with no attention"}
	}
	if in.Effort != nil || in.Timing != nil || in.Constraints != nil || in.CompletionMeaning != "" || in.OwnerStatus != "" ||
		in.Source.SourceItemRevision != 0 || in.Source.OccurrenceKey != "" {
		return Invalid{"machine activity has no effort, timing window, constraints, or owner work status"}
	}
	if in.ObservedAt == nil || in.ObservedAt.IsZero() || in.ObservedAt.After(now.Add(2*time.Minute)) {
		return Invalid{"machine activity needs a past observation time"}
	}
	if !machineactivity.ValidOwnerRoute(in.OwnerRoute) {
		return Invalid{"machine activity owner route must be an app-relative path"}
	}
	if in.Activity == nil {
		return Invalid{"machine activity facts are required"}
	}
	if err := in.Activity.Validate(); err != nil {
		return Invalid{strings.TrimPrefix(err.Error(), machineactivity.ErrInvalid.Error()+": ")}
	}
	return nil
}

func validEffort(e Effort) bool {
	for _, p := range []*int{e.Original, e.Remaining.Central, e.Remaining.Low, e.Remaining.High} {
		if p != nil && (*p < 1 || *p > 480) {
			return false
		}
	}
	if e.Remaining.Central == nil {
		return e.Remaining.Low == nil && e.Remaining.High == nil
	}
	if e.Remaining.Low != nil && *e.Remaining.Low > *e.Remaining.Central {
		return false
	}
	return e.Remaining.High == nil || *e.Remaining.High >= *e.Remaining.Central
}

type Placement struct {
	Date  string `json:"localDate"`
	Start int    `json:"startMinutes"`
}

func (in Intent) validatePlacement(at Placement, now time.Time, loc *time.Location) (time.Time, int, error) {
	duration := in.remainingMinutes()
	if in.Kind != "human_work" || duration == nil {
		return time.Time{}, 0, Invalid{"human effort is unknown or the source item is a milestone"}
	}
	if !now.Before(in.Constraints.ValidUntil) {
		return time.Time{}, 0, ErrStale
	}
	dur := *duration
	day, err := time.ParseInLocation(dateLayout, at.Date, loc)
	if err != nil || at.Start < 0 || at.Start >= 1440 || at.Start+dur > 1440 {
		return time.Time{}, 0, Invalid{"choose a date and start time that fit the source work"}
	}
	if in.Source.ObjectType == "meal_prep" && at.Date > in.Timing.PreferredDate {
		return time.Time{}, 0, Invalid{"choose prep time on or before the saved meal date"}
	}
	start := time.Date(day.Year(), day.Month(), day.Day(), at.Start/60, at.Start%60, 0, 0, loc)
	end := start.Add(time.Duration(dur) * time.Minute)
	now = now.In(loc)
	if !start.After(now) || start.After(now.AddDate(0, 0, 28)) || start.Format(dateLayout) != at.Date ||
		start.Hour()*60+start.Minute() != at.Start || !uniqueWallTime(start) || !startDSTCompatible(start, end) {
		return time.Time{}, 0, Invalid{"choose an unambiguous future review time within 28 days"}
	}
	if len(in.Timing.EligibleWindows) > 0 {
		for _, w := range in.Timing.EligibleWindows {
			if !start.Before(w.Start) && !end.After(w.End) {
				return start, dur, nil
			}
		}
		return time.Time{}, 0, Invalid{"choose a time within an eligible source window"}
	}
	return start, dur, nil
}

func (in Intent) remainingMinutes() *int {
	if in.Source.AppID == ContentDeskSource && in.Source.ObjectType == ContentDeskObjectType {
		return in.PlannerEstimateMinutes
	}
	if in.Effort == nil {
		return nil
	}
	return in.Effort.Remaining.Central
}

func startDSTCompatible(start, end time.Time) bool {
	_, a := start.Zone()
	_, b := end.Zone()
	return a == b
}

func uniqueWallTime(t time.Time) bool {
	// A repeated time has another instant with the same wall clock under
	// one of the offsets in use on either side of the transition.
	wall := t.Format("2006-01-02 15:04")
	_, offset := t.Zone()
	for _, delta := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
		_, near := t.Add(delta).Zone()
		if near != offset && t.Add(time.Duration(offset-near)*time.Second).Format("2006-01-02 15:04") == wall {
			return false
		}
	}
	return true
}
