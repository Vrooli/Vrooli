package sourceintake

import (
	"fmt"
	"strings"
	"time"
)

// ContentDeskWorkIntent is the exact approved metadata projection. It has no
// source effort or Planner allocation fields.
type ContentDeskWorkIntent struct {
	ID                string    `json:"id"`
	Revision          int64     `json:"revision"`
	SourceRevisionID  string    `json:"source_revision_id"`
	SemanticType      string    `json:"semantic_type"`
	Status            string    `json:"status"`
	Tombstone         bool      `json:"tombstone,omitempty"`
	WantedByDate      string    `json:"wanted_by_date,omitempty"`
	TimeZone          string    `json:"time_zone,omitempty"`
	ObservedAt        time.Time `json:"observed_at"`
	OwnerRoute        string    `json:"owner_route"`
	CompletionMeaning string    `json:"completion_meaning"`
}

// MapContentDeskIntent turns only Marketing-approved owner metadata into the
// existing PP3 intake shape. Constraint version/actions are Planner-owned;
// wanted-by stays a due boundary, and effort remains unknown.
func MapContentDeskIntent(item ContentDeskWorkIntent, commandKey string, now time.Time) (Delivery, error) {
	if strings.TrimSpace(item.ID) == "" || item.Revision < 1 || strings.TrimSpace(item.SourceRevisionID) == "" {
		return Delivery{}, Invalid{"Content Desk work ID, item revision, and source revision ID are required"}
	}
	if item.Status == "withdrawn" || item.Tombstone {
		return Delivery{CommandKey: commandKey, Intent: Intent{SchemaVersion: contractVersion, Removed: true,
			Source: Reference{AppID: ContentDeskSource, ObjectType: "marketing.work-intent", ObjectID: item.ID,
				SourceRevision: item.SourceRevisionID, Sequence: item.Revision, SourceItemRevision: item.Revision}}}, nil
	}
	if item.Status != "open" {
		return Delivery{}, Invalid{"only open Content Desk work may enter Planner; source completion remains Marketing-owned"}
	}
	if !validContentDeskSemanticType(item.SemanticType) {
		return Delivery{}, Invalid{"Content Desk semantic type is not supported for Planner work"}
	}
	if item.OwnerRoute != "/content?workIntentId="+item.ID {
		return Delivery{}, Invalid{"Content Desk owner route does not match the stable work ID"}
	}
	if strings.TrimSpace(item.CompletionMeaning) == "" || item.ObservedAt.IsZero() {
		return Delivery{}, Invalid{"Content Desk completion meaning and item observation time are required"}
	}
	if _, err := time.LoadLocation(item.TimeZone); err != nil || item.TimeZone == "Local" {
		return Delivery{}, Invalid{"Content Desk scheduling context requires an explicit IANA timezone"}
	}
	if item.WantedByDate != "" {
		loc, _ := time.LoadLocation(item.TimeZone)
		day, err := time.ParseInLocation(dateLayout, item.WantedByDate, loc)
		if err != nil || day.Format(dateLayout) != item.WantedByDate {
			return Delivery{}, Invalid{"Content Desk wanted-by date must be a civil date in its IANA timezone"}
		}
	}
	observed := item.ObservedAt
	validatedAt := item.ObservedAt.UTC()
	title := map[string]string{
		"prepare":        "Prepare Content Desk work",
		"review":         "Review Content Desk work",
		"approve":        "Approve Content Desk work",
		"prepare-assets": "Prepare Content Desk assets",
	}[item.SemanticType]
	intent := Intent{
		SchemaVersion: contractVersion,
		Source: Reference{AppID: ContentDeskSource, ObjectType: "marketing.work-intent", ObjectID: item.ID,
			SourceRevision: item.SourceRevisionID, Sequence: item.Revision, SourceItemRevision: item.Revision},
		Title: title, Kind: "human_work", Attention: "exclusive",
		Effort: &Effort{Basis: "source", Remaining: Remaining{}},
		Timing: &Timing{Zone: item.TimeZone, WantedByDate: item.WantedByDate},
		Constraints: &Constraints{Version: "planner-content-desk-v1", ValidatedAt: validatedAt,
			ValidUntil: validatedAt.Add(30 * 24 * time.Hour), AllowedActions: []string{"reserve_work"}},
		OwnerRoute: item.OwnerRoute, ObservedAt: &observed, CompletionMeaning: item.CompletionMeaning, OwnerStatus: item.Status,
	}
	delivery := Delivery{CommandKey: commandKey, Intent: intent}
	if err := ValidateDelivery(delivery, now); err != nil {
		return Delivery{}, fmt.Errorf("mapped Content Desk work intent: %w", err)
	}
	return delivery, nil
}

func validContentDeskSemanticType(value string) bool {
	switch value {
	case "prepare", "review", "approve", "prepare-assets":
		return true
	default:
		return false
	}
}
