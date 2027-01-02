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
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"
	"github.com/vrooli/api-core/storage"

	cal "personal-planner/internal/calendar"
	d "personal-planner/internal/portfolioread"
	"personal-planner/internal/work"
)

type pp9OutageReader struct{ raw []byte }

func (r *pp9OutageReader) Read(context.Context, string) ([]byte, error) { return nil, nil }
func (r *pp9OutageReader) ReadSchedule(context.Context) ([]byte, error) {
	return append([]byte(nil), r.raw...), nil
}

func openPP9OutageDB(t *testing.T, path string) *database.RoutedDB {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{TxLock: "immediate"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.EnsureSchemas(t.Context(), db.Primary(), database.SchemaProviderFunc(Schema), database.SchemaProviderFunc(cal.Schema), database.SchemaProviderFunc(work.Schema)); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestPP9CrossConsumerScheduleOutageRecovery(t *testing.T) {
	pathsJSON := os.Getenv("PP9_OUTAGE_ENVELOPES")
	if pathsJSON == "" {
		t.Skip("run via PP9 synthetic cross-consumer outage rehearsal")
	}
	var paths []string
	if err := json.Unmarshal([]byte(pathsJSON), &paths); err != nil || len(paths) != 3 {
		t.Fatalf("three stage envelope paths required: %v %v", paths, err)
	}
	read := func(index int) []byte {
		t.Helper()
		b, err := os.ReadFile(paths[index])
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	dbPath := t.TempDir() + "/planner.sqlite"
	clock := scheduletest.New(time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC))
	reader := &pp9OutageReader{raw: read(0)}
	db := openPP9OutageDB(t, dbPath)
	now := clock.Now().Format(time.RFC3339Nano)
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at) VALUES('pp9-outage-work','Accepted synthetic commitment',45,45,?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at) VALUES('pp9-outage-allocation','pp9-outage-work','2026-12-15',600,45,'accepted',?)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO calendar_allocation_locks(allocation_id) VALUES('pp9-outage-allocation')`); err != nil {
		t.Fatal(err)
	}
	allocationBefore := outageAllocation(t, db.Primary())
	refresh := func(db *database.RoutedDB, reader *pp9OutageReader) d.ScheduleView {
		t.Helper()
		router := mux.NewRouter()
		Module(db, clock, reader).Mount(router)
		req := httptest.NewRequest(http.MethodPost, ScheduleRefreshRoot, strings.NewReader(""))
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:pp9-cross-consumer-outage", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		if response.Code != http.StatusOK {
			t.Fatalf("refresh status %d: %s", response.Code, response.Body.String())
		}
		var view d.ScheduleView
		if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	baseline := refresh(db, reader)
	if baseline.Current == nil || baseline.Current.OwnerWork == nil {
		t.Fatal("baseline owner work missing")
	}
	assertRejectedDraft := func(stage string, current *d.ScheduleEnvelope) {
		t.Helper()
		if current == nil || len(current.Rejections) != 1 {
			t.Fatalf("%s rejection diagnostics missing: %+v", stage, current)
		}
		got := current.Rejections[0]
		if got.ID == nil || *got.ID != "synthetic-invalid-draft" || got.SourceID != "portfolio.operator-schedule" ||
			got.Field != "draft" || got.Status != "rejected" || got.Reason != "invalid-draft-path" {
			t.Fatalf("%s rejection diagnostics changed across producer/consumer route: %+v", stage, got)
		}
	}
	assertRejectedDraft("baseline", baseline.Current)
	reader.raw = read(1)
	during := refresh(db, reader)
	if during.Observation.State != "partial" || during.Observation.Availability != "available" || during.Current == nil || during.LastGood != nil {
		t.Fatalf("source-specific outage state not retained: %+v", during.Observation)
	}
	assertRejectedDraft("source outage", during.Current)
	var outage struct {
		Items []struct {
			ID              string `json:"id"`
			Revision        int    `json:"revision"`
			SourceRevision  string `json:"sourceRevision"`
			SourceFreshness string `json:"sourceFreshness"`
		} `json:"items"`
		SourceStates []struct {
			SourceID     string `json:"sourceId"`
			Availability string `json:"availability"`
			Freshness    string `json:"freshness"`
		} `json:"sourceStates"`
	}
	if err := json.Unmarshal(during.Current.OwnerWork, &outage); err != nil {
		t.Fatal(err)
	}
	items := map[string]struct {
		Revision                  int
		SourceRevision, Freshness string
	}{}
	for _, item := range outage.Items {
		items[item.ID] = struct {
			Revision                  int
			SourceRevision, Freshness string
		}{item.Revision, item.SourceRevision, item.SourceFreshness}
	}
	if item, ok := items["content-desk:intent-review-7"]; !ok || item.Revision != 3 || item.SourceRevision != "18" || item.Freshness != "fresh" {
		t.Fatalf("healthy source did not advance: %+v", item)
	}
	if item, ok := items["seo-optimizer:seo-verify-4"]; !ok || item.Revision != 3 || item.SourceRevision != "6" || item.Freshness != "stale" {
		t.Fatalf("failed source last-good item not preserved stale: %+v", item)
	}
	seoUnavailable := false
	for _, state := range outage.SourceStates {
		if state.SourceID == "seo-optimizer" && state.Availability == "unavailable" {
			seoUnavailable = true
		}
	}
	if !seoUnavailable {
		t.Fatalf("SEO source-specific unavailable state missing: %+v", outage.SourceStates)
	}
	if got := outageAllocation(t, db.Primary()); got != allocationBefore {
		t.Fatalf("refresh changed accepted allocation: before=%+v after=%+v", allocationBefore, got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openPP9OutageDB(t, dbPath)
	reopened := mux.NewRouter()
	Module(db, clock, reader).Mount(reopened)
	get := httptest.NewRequest(http.MethodGet, ScheduleRoot, nil)
	principal := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:pp9-cross-consumer-outage", Verified: true}
	get = get.WithContext(identity.WithPrincipal(get.Context(), principal))
	saved := httptest.NewRecorder()
	reopened.ServeHTTP(saved, get)
	var reopenedView d.ScheduleView
	if saved.Code != http.StatusOK || json.Unmarshal(saved.Body.Bytes(), &reopenedView) != nil || reopenedView.Observation.State != "partial" || reopenedView.Current == nil {
		t.Fatalf("saved partial state did not survive SQLite reopen: %d %s", saved.Code, saved.Body.String())
	}
	assertRejectedDraft("SQLite reopen", reopenedView.Current)
	var persisted struct {
		Items []struct {
			ID              string `json:"id"`
			Revision        int    `json:"revision"`
			SourceRevision  string `json:"sourceRevision"`
			SourceFreshness string `json:"sourceFreshness"`
		} `json:"items"`
	}
	if err := json.Unmarshal(reopenedView.Current.OwnerWork, &persisted); err != nil {
		t.Fatal(err)
	}
	persistedItems := map[string]struct {
		Revision        int
		SourceRevision  string
		SourceFreshness string
	}{}
	for _, item := range persisted.Items {
		persistedItems[item.ID] = struct {
			Revision        int
			SourceRevision  string
			SourceFreshness string
		}{item.Revision, item.SourceRevision, item.SourceFreshness}
	}
	if persistedItems["content-desk:intent-review-7"].SourceRevision != "18" ||
		persistedItems["seo-optimizer:seo-verify-4"].SourceRevision != "6" ||
		persistedItems["seo-optimizer:seo-verify-4"].SourceFreshness != "stale" {
		t.Fatalf("source-specific state did not survive Planner SQLite reopen: %+v", persistedItems)
	}
	if got := outageAllocation(t, db.Primary()); got != allocationBefore {
		t.Fatalf("SQLite reopen changed accepted allocation: before=%+v after=%+v", allocationBefore, got)
	}
	reader.raw = read(2)
	recovered := refresh(db, reader)
	if recovered.Current == nil {
		t.Fatal("recovered Portfolio view missing")
	}
	assertRejectedDraft("recovery", recovered.Current)
	var after struct {
		Items []struct {
			ID              string `json:"id"`
			Revision        int    `json:"revision"`
			SourceRevision  string `json:"sourceRevision"`
			SourceFreshness string `json:"sourceFreshness"`
		} `json:"items"`
		SourceStates []struct {
			SourceID     string `json:"sourceId"`
			Availability string `json:"availability"`
			Freshness    string `json:"freshness"`
		} `json:"sourceStates"`
	}
	if err := json.Unmarshal(recovered.Current.OwnerWork, &after); err != nil {
		t.Fatal(err)
	}
	seoRecovered := false
	seoCount := 0
	for _, item := range after.Items {
		if item.ID == "seo-optimizer:seo-verify-4" {
			seoCount++
			seoRecovered = item.Revision == 4 && item.SourceRevision == "7" && item.SourceFreshness == "fresh"
		}
	}
	if !seoRecovered || seoCount != 1 {
		t.Fatalf("recovery duplicated/erased or failed to advance SEO item: %+v", after.Items)
	}
	if got := outageAllocation(t, db.Primary()); got != allocationBefore {
		t.Fatalf("recovery changed accepted allocation: before=%+v after=%+v", allocationBefore, got)
	}
}

type outageAllocationSnapshot struct {
	ID, WorkID, Date string
	Start, Duration  int
	State            string
	Locked           bool
}

func outageAllocation(t *testing.T, db *sql.DB) outageAllocationSnapshot {
	t.Helper()
	var got outageAllocationSnapshot
	var locked int
	err := db.QueryRowContext(t.Context(), `SELECT a.id,a.work_item_id,a.local_date,a.start_minutes,a.duration_minutes,a.state,EXISTS(SELECT 1 FROM calendar_allocation_locks l WHERE l.allocation_id=a.id) FROM calendar_allocations a WHERE a.id='pp9-outage-allocation'`).Scan(&got.ID, &got.WorkID, &got.Date, &got.Start, &got.Duration, &got.State, &locked)
	if err != nil {
		t.Fatal(err)
	}
	got.Locked = locked == 1
	return got
}
