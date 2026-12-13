package portfolioread

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"

	cal "personal-planner/internal/calendar"
	d "personal-planner/internal/portfolioread"
	"personal-planner/internal/work"
)

type rehearsalScheduleReader []byte

func (r rehearsalScheduleReader) Read(context.Context, string) ([]byte, error) {
	return append([]byte(nil), r...), nil
}

func (r rehearsalScheduleReader) ReadSchedule(context.Context) ([]byte, error) {
	return append([]byte(nil), r...), nil
}

// TestPP9CrossConsumerScheduleRefresh is invoked by the PP9 Python orchestrator
// after the real Portfolio CLI has emitted a synthetic v2 envelope into a
// TemporaryDirectory. It exercises Planner's mounted refresh route and store.
func TestPP9CrossConsumerScheduleRefresh(t *testing.T) {
	path := os.Getenv("PP9_SCHEDULE_ENVELOPE_PATH")
	if path == "" {
		t.Skip("run via PP9 synthetic cross-consumer rehearsal")
	}
	contentItemObservedAt := os.Getenv("PP9_CONTENT_ITEM_OBSERVED_AT")
	seoItemUpdatedAt := os.Getenv("PP9_SEO_ITEM_UPDATED_AT")
	if contentItemObservedAt == "" || seoItemUpdatedAt == "" {
		t.Fatal("run-relative synthetic item timestamps are required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var produced d.ScheduleEnvelope
	if err := json.Unmarshal(raw, &produced); err != nil {
		t.Fatalf("decode Portfolio CLI envelope: %v", err)
	}
	if produced.Contract != d.ScheduleContract || produced.Producer != "portfolio" || produced.Version != 2 ||
		produced.Revision == "" || produced.Completeness != "partial" || produced.Availability != "available" {
		t.Fatalf("unexpected Portfolio source identity or completeness: contract=%q producer=%q version=%d revision=%q availability=%q completeness=%q",
			produced.Contract, produced.Producer, produced.Version, produced.Revision, produced.Availability, produced.Completeness)
	}
	sourceIDs := map[string]bool{}
	for _, source := range produced.Sources {
		sourceIDs[source.ID] = true
		if source.Availability != "available" || source.Completeness != "partial" || source.Revision == "" {
			t.Fatalf("invalid Portfolio source observation: %+v", source)
		}
	}
	if !sourceIDs["portfolio.operator-schedule"] || !sourceIDs["portfolio.roadmap"] {
		t.Fatalf("Portfolio source identities missing: %v", sourceIDs)
	}

	now := time.Now().UTC()
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db,
		database.SchemaProviderFunc(Schema),
		database.SchemaProviderFunc(cal.Schema),
		database.SchemaProviderFunc(work.Schema),
	); err != nil {
		t.Fatal(err)
	}
	// Seed one already accepted and locked Planner commitment. A source refresh
	// may update Portfolio observations, but it must not change this allocation.
	if _, err := db.ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
		VALUES('pp9-rehearsal-work','Synthetic accepted commitment',45,45,?,?)`, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
		VALUES('pp9-rehearsal-allocation','pp9-rehearsal-work','2026-12-15',600,45,'accepted',?)`, now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO calendar_allocation_locks(allocation_id) VALUES('pp9-rehearsal-allocation')`); err != nil {
		t.Fatal(err)
	}
	before := allocationState(t, db)

	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), scheduletest.New(now), rehearsalScheduleReader(raw)).Mount(router)
	req := httptest.NewRequest(http.MethodPost, ScheduleRefreshRoot, strings.NewReader(""))
	principal := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator,
		Subject: "personal-planner:pp9-cross-consumer-rehearsal", Verified: true}
	req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("Planner schedule refresh status=%d body=%s", response.Code, response.Body.String())
	}
	var view d.ScheduleView
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode Planner refresh result: %v", err)
	}
	if view.Current == nil || view.Current.Contract != "portfolio.schedule" || view.Current.Producer != "portfolio" ||
		view.Current.Revision != produced.Revision || view.Observation.SourceRevision != produced.Revision {
		t.Fatalf("Planner did not retain the produced source identity and revision: view=%+v", view)
	}
	if view.Observation.State != "partial" || view.Observation.Availability != "available" ||
		view.Observation.Completeness != "partial" || view.Observation.Freshness != "fresh" {
		t.Fatalf("Planner partial/freshness semantics changed: %+v", view.Observation)
	}
	if view.LastGood != nil {
		t.Fatalf("partial observation unexpectedly replaced or created last-good snapshot: %+v", view.LastGood)
	}
	var ownerWork struct {
		Items []struct {
			ID                 string `json:"id"`
			SourceID           string `json:"sourceId"`
			SourceItemID       string `json:"sourceItemId"`
			SourceRevisionID   string `json:"sourceRevisionId"`
			SourceRevision     string `json:"sourceRevision"`
			Revision           int    `json:"revision"`
			SourceFreshness    string `json:"sourceFreshness"`
			SourceCompleteness string `json:"sourceCompleteness"`
			OwnerRoute         string `json:"ownerRoute"`
			OwnerRouteState    string `json:"ownerRouteState"`
			OwnerRouteReady    string `json:"ownerRouteReadiness"`
			PrivacyClass       string `json:"privacyClass"`
			OwnerContext       string `json:"ownerContext"`
			OwnerUpdatedAt     string `json:"ownerUpdatedAt"`
			OwnerMetadata      struct {
				DraftID           string `json:"draftId"`
				CompletionMeaning string `json:"completionMeaning"`
				ObservedAt        string `json:"observedAt"`
				PrivacyClass      string `json:"privacyClass"`
			} `json:"ownerMetadata"`
			WorkIntent struct {
				SemanticType string `json:"semanticType"`
			} `json:"workIntent"`
			EventTime struct {
				Value     string `json:"value"`
				Meaning   string `json:"meaning"`
				Precision string `json:"precision"`
				TimeZone  string `json:"timeZone"`
			} `json:"eventTime"`
			Effort struct {
				State string `json:"state"`
			} `json:"effort"`
			Dependencies struct {
				State string `json:"state"`
			} `json:"dependencies"`
			AcceptedAllocation struct {
				State string `json:"state"`
			} `json:"acceptedAllocation"`
		} `json:"items"`
		SourceStates []struct {
			SourceID  string `json:"sourceId"`
			Freshness string `json:"freshness"`
		} `json:"sourceStates"`
	}
	if err := json.Unmarshal(view.Current.OwnerWork, &ownerWork); err != nil {
		t.Fatalf("decode owner-work projection: %v", err)
	}
	itemFreshness := map[string]string{}
	for _, item := range ownerWork.Items {
		itemFreshness[item.ID] = item.SourceFreshness
	}
	if itemFreshness["content-desk:intent-review-7"] != "fresh" || itemFreshness["seo-optimizer:seo-verify-4"] != "stale" {
		t.Fatalf("owner source freshness was not preserved through Planner refresh: %v", itemFreshness)
	}
	type observedItem struct {
		SourceID, SourceItemID, SourceRevisionID, SourceRevision, SemanticType string
		TimeValue, TimeMeaning, TimePrecision, TimeZone                        string
		EffortState, DependenciesState                                         string
		Revision                                                               int
		SourceCompleteness, SourceFreshness                                    string
		OwnerRoute, OwnerRouteState, RouteReady                                string
		PrivacyClass, OwnerContext, UpdatedAt                                  string
		DraftID, CompletionMeaning, ItemObservedAt, MetadataPrivacyClass       string
		AcceptedAllocationState                                                string
	}
	itemsByID := map[string]observedItem{}
	for _, item := range ownerWork.Items {
		itemsByID[item.ID] = observedItem{
			SourceID: item.SourceID, SourceItemID: item.SourceItemID, SourceRevisionID: item.SourceRevisionID,
			SourceRevision: item.SourceRevision, SemanticType: item.WorkIntent.SemanticType,
			TimeValue: item.EventTime.Value, TimeMeaning: item.EventTime.Meaning, TimePrecision: item.EventTime.Precision,
			TimeZone:    item.EventTime.TimeZone,
			EffortState: item.Effort.State, DependenciesState: item.Dependencies.State, Revision: item.Revision,
			SourceFreshness: item.SourceFreshness, SourceCompleteness: item.SourceCompleteness,
			OwnerRoute: item.OwnerRoute, OwnerRouteState: item.OwnerRouteState, RouteReady: item.OwnerRouteReady,
			PrivacyClass: item.PrivacyClass, OwnerContext: item.OwnerContext, UpdatedAt: item.OwnerUpdatedAt,
			DraftID: item.OwnerMetadata.DraftID, CompletionMeaning: item.OwnerMetadata.CompletionMeaning,
			ItemObservedAt: item.OwnerMetadata.ObservedAt, MetadataPrivacyClass: item.OwnerMetadata.PrivacyClass,
			AcceptedAllocationState: item.AcceptedAllocation.State,
		}
	}
	marketing := itemsByID["content-desk:intent-review-7"]
	if marketing.SourceID != "content-desk" || marketing.SourceItemID != "intent-review-7" ||
		marketing.SemanticType != "review" || marketing.SourceRevisionID != "revision-99" || marketing.SourceRevision != "17" ||
		marketing.TimeValue != "2026-12-15" || marketing.TimeMeaning != "wanted-by" ||
		marketing.TimePrecision != "date" || marketing.TimeZone != "America/New_York" ||
		marketing.SourceFreshness != "fresh" || marketing.SourceCompleteness != "complete" ||
		marketing.EffortState != "unknown" || marketing.DependenciesState != "unknown" ||
		marketing.DraftID != "draft-7" || marketing.CompletionMeaning != "reviewed" ||
		marketing.ItemObservedAt != contentItemObservedAt || marketing.MetadataPrivacyClass != "internal_project_metadata" ||
		marketing.OwnerRoute != "http://127.0.0.1:21700/content?workIntentId=intent-review-7" ||
		marketing.OwnerRouteState != "available" || marketing.RouteReady != "" ||
		marketing.AcceptedAllocationState != "not-represented-by-source" {
		t.Fatalf("Planner changed calendar-ready owner facts: %+v", marketing)
	}
	seo := itemsByID["seo-optimizer:seo-verify-4"]
	if seo.SourceID != "seo-optimizer" || seo.SemanticType != "verification" ||
		seo.TimeMeaning != "wanted-by" || seo.TimePrecision != "date" ||
		seo.EffortState != "unknown" || seo.DependenciesState != "unknown" ||
		seo.OwnerContext != "Verify canonical metadata" || seo.UpdatedAt != seoItemUpdatedAt ||
		seo.PrivacyClass != "internal_project_metadata" ||
		seo.AcceptedAllocationState != "not-represented-by-source" {
		t.Fatalf("Planner changed SEO owner facts: %+v", seo)
	}
	for _, unapproved := range []string{`"remaining_effort_minutes"`, `"draft_id"`, `"evidence_uri"`, `"privacy_class"`, `"completion_meaning"`, `"seo-evidence://`} {
		if strings.Contains(string(view.Current.OwnerWork), unapproved) {
			t.Fatalf("Planner projection exposed an unratified owner field: %s", unapproved)
		}
	}
	sourceFreshness := map[string]string{}
	for _, source := range ownerWork.SourceStates {
		sourceFreshness[source.SourceID] = source.Freshness
	}
	if sourceFreshness["content-desk"] != "fresh" || sourceFreshness["seo-optimizer"] != "stale" {
		t.Fatalf("owner source-state freshness was not preserved through Planner refresh: %v", sourceFreshness)
	}
	after := allocationState(t, db)
	if before != after {
		t.Fatalf("Portfolio refresh changed accepted Planner allocation: before=%+v after=%+v", before, after)
	}
	t.Logf("accepted allocation remained unchanged: id=%s date=%s start=%d duration=%d state=%s locked=%t; source revision=%s partial/fresh",
		before.ID, before.Date, before.Start, before.Duration, before.State, before.Locked, produced.Revision)
}

type allocationSnapshot struct {
	ID, WorkItemID, Date string
	Start, Duration      int
	State                string
	Locked               bool
}

func allocationState(t *testing.T, db *sql.DB) allocationSnapshot {
	t.Helper()
	var got allocationSnapshot
	var locked int
	if err := db.QueryRowContext(t.Context(), `SELECT a.id,a.work_item_id,a.local_date,a.start_minutes,a.duration_minutes,a.state,
		EXISTS(SELECT 1 FROM calendar_allocation_locks l WHERE l.allocation_id=a.id)
		FROM calendar_allocations a WHERE a.id='pp9-rehearsal-allocation'`).Scan(
		&got.ID, &got.WorkItemID, &got.Date, &got.Start, &got.Duration, &got.State, &locked); err != nil {
		t.Fatal(err)
	}
	got.Locked = locked != 0
	return got
}
