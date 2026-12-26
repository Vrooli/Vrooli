// Package sourceintake holds machine activity: what an app's machine jobs
// are doing (an image render, a storage cleanup, an agent batch), shown
// beside the owner's day and never counted against it. Apps that need the
// owner's time use Time Requests (internal/requests) instead; the intent
// and reservation half of this package was replaced by them.
//
// Observations keep the versioned intake envelope they have always been
// stored in (Delivery, Intent), so stored activity stays readable.
package sourceintake

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/machineactivity"

	"personal-planner/internal/apps"
)

const (
	contractVersion = 1
	// KindActivity is the kind of every machine activity observation.
	KindActivity = "activity"
)

// Delivery is one observation and the key that makes its delivery idempotent.
type Delivery struct {
	CommandKey string `json:"idempotencyKey"`
	Intent     Intent `json:"intent"`
}

// Intent is the stored observation envelope.
type Intent struct {
	SchemaVersion int        `json:"schemaVersion"`
	Source        Reference  `json:"source"`
	Removed       bool       `json:"removed,omitempty"`
	Title         string     `json:"title,omitempty"`
	Kind          string     `json:"kind,omitempty"`
	Attention     string     `json:"attention,omitempty"`
	OwnerRoute    string     `json:"ownerRoute,omitempty"`
	ObservedAt    *time.Time `json:"observedAt,omitempty"`
	// Activity carries the job's facts.
	Activity *machineactivity.Facts `json:"activity,omitempty"`
}

// Reference names the observed job.
type Reference struct {
	AppID          string `json:"appId"`
	ObjectType     string `json:"objectType"`
	ObjectID       string `json:"objectId"`
	SourceRevision string `json:"sourceRevision"`
	Sequence       int64  `json:"sequence"`
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

// Invalid refuses a malformed observation.
type Invalid struct{ Message string }

func (e Invalid) Error() string { return e.Message }

// ActivityEventType is the vrooli-events type app publishes its activity as,
// and false when the registry does not list app as reporting activity.
func ActivityEventType(app string) (string, bool) {
	registered, ok := apps.Get(app)
	if !ok || registered.Activity == nil {
		return "", false
	}
	return machineactivity.EventType(app), true
}

// ValidateDelivery admits FYI machine activity from a registered app: it has
// no effort, timing window or reservation, so nothing can schedule it or
// count it against the owner's day.
func ValidateDelivery(delivery Delivery, now time.Time) error {
	in := delivery.Intent
	src := in.Source
	app, ok := apps.Get(src.AppID)
	if !ok || in.SchemaVersion != contractVersion || !app.ReportsActivity(src.ObjectType) {
		return Invalid{"choose a registered activity source, object type and schema version"}
	}
	if !identifier.MatchString(src.ObjectID) || !identifier.MatchString(src.SourceRevision) || !identifier.MatchString(delivery.CommandKey) ||
		src.Sequence < 1 || src.Sequence > 1<<53-1 {
		return Invalid{"activity references and delivery key must be valid"}
	}
	if in.Removed {
		if in.Title != "" || in.Kind != "" || in.OwnerRoute != "" || in.Activity != nil {
			return Invalid{"a withdrawn job carries no activity"}
		}
		return nil
	}
	if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Title) != in.Title || utf8.RuneCountInString(in.Title) > 140 || strings.ContainsAny(in.Title, "\x00\r\n") {
		return Invalid{"activity title must contain 1 to 140 printable characters"}
	}
	if in.Kind != KindActivity || in.Attention != "none" {
		return Invalid{"machine activity uses the activity kind with no attention"}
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
