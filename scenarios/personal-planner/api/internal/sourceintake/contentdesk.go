package sourceintake

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/portfolioread"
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
			Source: Reference{AppID: ContentDeskSource, ObjectType: ContentDeskObjectType, ObjectID: item.ID,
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
	title := ContentDeskTitle(item.SemanticType)
	intent := Intent{
		SchemaVersion: contractVersion,
		Source: Reference{AppID: ContentDeskSource, ObjectType: ContentDeskObjectType, ObjectID: item.ID,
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

// ContentDeskObjectType is the object type of Content Desk work intents.
const ContentDeskObjectType = "marketing.work-intent"

// contentDeskTitles names each Content Desk work kind Planner can hold time for.
var contentDeskTitles = map[string]string{
	"prepare":        "Prepare Content Desk work",
	"review":         "Review Content Desk work",
	"approve":        "Approve Content Desk work",
	"prepare-assets": "Prepare Content Desk assets",
}

// ContentDeskTitle is Planner's title for a Content Desk work kind, or "".
func ContentDeskTitle(semanticType string) string { return contentDeskTitles[semanticType] }

func validContentDeskSemanticType(value string) bool {
	_, ok := contentDeskTitles[value]
	return ok
}

// ContentDeskIntentFor is the intake shape of Content Desk owner work that
// Portfolio publishes and Planner may take in.
func ContentDeskIntentFor(work portfolioread.ContentDeskWork) ContentDeskWorkIntent {
	return ContentDeskWorkIntent{
		ID: work.SourceItemID, Revision: work.Revision, SourceRevisionID: work.SourceRevisionID, SemanticType: work.SemanticType,
		Status: "open", WantedByDate: work.WantedByDate, TimeZone: work.TimeZone, ObservedAt: work.ObservedAt,
		OwnerRoute: work.OwnerRoute, CompletionMeaning: work.CompletionMeaning,
	}
}

// FollowContentDesk delivers what Portfolio's owner work says about Content
// Desk work Planner already took in: newer revisions, so a booked request
// that changed asks for review, and withdrawals (Content Desk's tombstone).
// Work the owner has not taken in stays owner work until they decide.
func (s *Store) FollowContentDesk(ctx context.Context, feed *portfolioread.ScheduleEnvelope) error {
	work, withdrawn := portfolioread.ContentDeskOwnerWork(feed), portfolioread.ContentDeskWithdrawals(feed)
	if len(work) == 0 && len(withdrawn) == 0 {
		return nil
	}
	taken, err := s.List(ctx, ContentDeskSource)
	if err != nil {
		return err
	}
	current := map[string]Intent{}
	for _, entry := range taken {
		current[entry.Intent.Source.ObjectID] = entry.Intent
	}
	var updates []ContentDeskWorkIntent
	for _, item := range work {
		updates = append(updates, ContentDeskIntentFor(item))
	}
	for _, item := range withdrawn {
		updates = append(updates, ContentDeskWorkIntent{ID: item.SourceItemID, Revision: item.Revision,
			SourceRevisionID: item.SourceRevisionID, Status: "withdrawn", Tombstone: true})
	}
	var failures []error
	for _, update := range updates {
		intent, ok := current[update.ID]
		if !ok || intent.Removed || update.Revision <= intent.Source.Sequence {
			continue
		}
		key := fmt.Sprintf("portfolio-follow:%s:%d", hash([]byte(update.ID))[:32], update.Revision)
		if _, err := s.DeliverContentDesk(ctx, update, key); err != nil {
			failures = append(failures, fmt.Errorf("follow Content Desk work %s: %w", update.ID, err))
		}
	}
	return errors.Join(failures...)
}

// FollowError is a Content Desk follow-up delivery that failed after the
// schedule observation itself was saved; the next refresh retries it.
type FollowError struct{ Err error }

func (e FollowError) Error() string { return "follow Portfolio's Content Desk work: " + e.Err.Error() }
func (e FollowError) Unwrap() error { return e.Err }

// ObservePortfolioSchedule records one read of Portfolio's schedule (the
// bytes, or readErr when the read failed) and follows the Content Desk work it
// carries. The owner's refresh and the background reminder refresh both use
// it, so changed bookings surface whichever one reads first. A FollowError
// comes with the saved view.
func ObservePortfolioSchedule(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock, raw []byte, readErr error) (portfolioread.ScheduleView, error) {
	store := portfolioread.NewScheduleStore(db)
	if readErr != nil {
		return store.MarkUnavailable(ctx, clock.Now(), "Portfolio schedule could not be read")
	}
	view, err := store.Observe(ctx, raw, clock.Now())
	if err != nil {
		return view, err
	}
	if err := NewStore(db, clock).FollowContentDesk(ctx, view.Current); err != nil {
		return view, FollowError{err}
	}
	return view, nil
}
