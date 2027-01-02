package portfolioread

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"
	"github.com/vrooli/api-core/storage"

	calendarhandler "personal-planner/handlers/calendar"
	cal "personal-planner/internal/calendar"
	d "personal-planner/internal/portfolioread"
	"personal-planner/internal/work"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"
)

func TestRefreshFailuresAndChangesPreserveAcceptedBaseline(t *testing.T) {
	const base = `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Milestone","status":"active","targetDate":"2026-12-10","uncertainty":"unknown"}]}`
	compatible := strings.ReplaceAll(base, `"revision":"r1"`, `"revision":"r2"`)
	compatible = strings.Replace(compatible, `"revision":"m1"`, `"revision":"m2"`, 1)
	compatible = strings.Replace(compatible, `2026-12-07T11:00:00Z`, `2026-12-07T11:30:00Z`, 1)
	compatible = strings.Replace(compatible, `2026-12-08T11:00:00Z`, `2026-12-08T11:30:00Z`, 1)
	changed := strings.ReplaceAll(compatible, `"revision":"r2"`, `"revision":"r3"`)
	changed = strings.Replace(changed, `"revision":"m2"`, `"revision":"m3"`, 1)
	changed = strings.Replace(changed, `2026-12-07T11:30:00Z`, `2026-12-07T12:00:00Z`, 1)
	changed = strings.Replace(changed, `2026-12-08T11:30:00Z`, `2026-12-08T12:00:00Z`, 1)
	changed = strings.Replace(changed, `2026-12-10`, `2026-12-12`, 1)
	partial := strings.Replace(base, `"complete"`, `"partial"`, 1)
	stale := strings.Replace(base, `2026-12-08T11:00:00Z`, `2026-12-07T10:00:00Z`, 1)
	incompatible := strings.Replace(base, `"version":1`, `"version":99`, 1)
	outOfOrder := strings.Replace(base, `"revision":"r1"`, `"revision":"r99"`, 1)
	outOfOrder = strings.Replace(outOfOrder, `2026-12-07T11:00:00Z`, `2026-12-07T10:00:00Z`, 1)
	outOfOrder = strings.Replace(outOfOrder, `2026-12-08T11:00:00Z`, `2026-12-08T10:00:00Z`, 1)
	reader := &queuedReader{results: []readResult{
		{data: []byte(base)}, {err: errors.New("source unavailable")},
		{data: []byte(partial)}, {data: []byte(stale)}, {data: []byte(incompatible)}, {data: []byte(outOfOrder)},
		{data: []byte(compatible)}, {data: []byte(changed)},
	}}
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), scheduletest.New(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)), reader).Mount(router)
	request := func(method, path, body string) (*httptest.ResponseRecorder, response) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:portfolio-reconcile-test", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var got response
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode route response: %v", err)
			}
		}
		return w, got
	}
	refresh := func() (*httptest.ResponseRecorder, response) { return request(http.MethodPost, RefreshRoot+"O10", "") }
	if w, _ := refresh(); w.Code != http.StatusOK {
		t.Fatalf("initial refresh status=%d", w.Code)
	}
	acceptPath := Root + "/step:O10:M3/acceptance"
	if w, accepted := request(http.MethodPost, acceptPath, `{"accepted":true}`); w.Code != http.StatusOK || !accepted.Fresh {
		t.Fatalf("acceptance status=%d fresh=%t; acceptance response must preserve the projection freshness contract", w.Code, accepted.Fresh)
	}
	for _, name := range []string{"source outage", "partial projection", "stale projection", "incompatible version", "out of order"} {
		t.Run(name, func(t *testing.T) {
			if w, _ := refresh(); w.Code != http.StatusBadGateway {
				t.Fatalf("failed refresh status=%d; want 502", w.Code)
			}
			w, current := request(http.MethodGet, Root, "")
			if w.Code != http.StatusOK || current.Snapshot.Revision != "r1" || len(current.Snapshot.Items) != 1 || !current.Snapshot.Items[0].Accepted || current.Snapshot.Items[0].Item.TargetDate != "2026-12-10" {
				t.Fatalf("failed read damaged accepted baseline: status=%d revision=%q items=%+v", w.Code, current.Snapshot.Revision, current.Snapshot.Items)
			}
		})
	}
	if w, current := refresh(); w.Code != http.StatusOK || !current.Snapshot.Items[0].Accepted || current.Changes[0].ScheduleImpact != "none" {
		t.Fatalf("compatible update lost acceptance or created schedule impact: status=%d accepted=%t impact=%q", w.Code, current.Snapshot.Items[0].Accepted, current.Changes[0].ScheduleImpact)
	}
	if w, current := refresh(); w.Code != http.StatusOK || !current.Snapshot.Items[0].Accepted || current.Changes[0].ScheduleImpact != "review_required" || current.Snapshot.Items[0].AcceptedItem == nil || current.Snapshot.Items[0].AcceptedItem.TargetDate != "2026-12-10" {
		t.Fatalf("changed schedule facts erased the decision or review baseline: status=%d accepted=%t impact=%q acceptedItem=%+v", w.Code, current.Snapshot.Items[0].Accepted, current.Changes[0].ScheduleImpact, current.Snapshot.Items[0].AcceptedItem)
	}
}

func TestStaleProjectionRefreshPreservesAcceptedLockedAllocation(t *testing.T) {
	const current = `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Milestone","status":"active","targetDate":"2026-12-10","uncertainty":"unknown"}]}`
	const stale = `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r2","observedAt":"2026-12-07T11:30:00Z","freshUntil":"2026-12-07T10:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m2","title":"Milestone","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"}]}`
	reader := &queuedReader{results: []readResult{{data: []byte(current)}, {data: []byte(stale)}}}
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(Schema),
		database.SchemaProviderFunc(cal.Schema), database.SchemaProviderFunc(work.Schema),
		database.SchemaProviderFunc(workspace.Schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
		VALUES('work-accepted-locked','Accepted Planner work',45,45,'2026-12-07T10:00:00Z','2026-12-07T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC))
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), clock, reader).Mount(router)
	calendar := cal.NewService(cal.NewSQLiteRepository(database.NewFromPrimary(db), clock))
	allocation, err := calendar.Create(t.Context(), cal.CreateInput{
		WorkItemID: "work-accepted-locked", LocalDate: "2026-12-10", StartMinutes: 600, DurationMinutes: 45,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO calendar_allocation_locks(allocation_id) VALUES(?)`, allocation.ID); err != nil {
		t.Fatal(err)
	}
	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, RefreshRoot+"O10", strings.NewReader(""))
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:stale-refresh-allocation-test", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	assertAllocationUnchanged := func(stage string) {
		t.Helper()
		day, err := calendar.ListRange(t.Context(), allocation.LocalDate, allocation.LocalDate)
		if err != nil {
			t.Fatalf("%s read accepted allocation: %v", stage, err)
		}
		if len(day.Allocations) != 1 {
			t.Fatalf("%s allocation count=%d; want exactly the existing allocation: %+v", stage, len(day.Allocations), day.Allocations)
		}
		got := day.Allocations[0]
		if got.ID != allocation.ID || got.WorkItemID != allocation.WorkItemID || got.LocalDate != allocation.LocalDate ||
			got.StartMinutes != allocation.StartMinutes || got.DurationMinutes != allocation.DurationMinutes || got.State != allocation.State || !got.Locked {
			t.Fatalf("%s changed accepted locked allocation: got=%+v want={id:%q work:%q date:%q start:%d duration:%d state:%q locked:true}",
				stage, got, allocation.ID, allocation.WorkItemID, allocation.LocalDate, allocation.StartMinutes, allocation.DurationMinutes, allocation.State)
		}
	}
	if w := request(); w.Code != http.StatusOK {
		t.Fatalf("initial current projection status=%d body=%s", w.Code, w.Body)
	}
	assertAllocationUnchanged("before stale refresh")
	if w := request(); w.Code != http.StatusBadGateway {
		t.Fatalf("stale projection refresh status=%d; want 502", w.Code)
	}
	assertAllocationUnchanged("after rejected stale refresh")
}

func TestPortfolioSlipCanDriveAReversibleCalendarMove(t *testing.T) {
	const first = `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-08T11:00:00Z","freshUntil":"2026-12-09T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M1","revision":"m1","title":"Foundation","status":"active","targetDate":"2026-12-09","uncertainty":"unknown"},{"ref":"step:O10:M2","revision":"m2","title":"Release","status":"active","targetDate":"2026-12-10","targetHistory":{"first":"2026-12-10","current":"2026-12-10","moves":0},"uncertainty":"unknown","dependsOn":["step:O10:M1"]},{"ref":"step:O10:M3","revision":"m1","title":"Second priority: research","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"},{"ref":"step:O10:M4","revision":"m1","title":"Optional work","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"}]}`
	const slipped = `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r2","observedAt":"2026-12-08T11:30:00Z","freshUntil":"2026-12-09T11:30:00Z","completeness":"complete","items":[{"ref":"step:O10:M1","revision":"m1","title":"Foundation","status":"active","targetDate":"2026-12-09","uncertainty":"unknown"},{"ref":"step:O10:M2","revision":"m3","title":"Release","status":"active","targetDate":"2026-12-12","targetHistory":{"first":"2026-12-10","current":"2026-12-12","moves":1,"reason":"Upstream dependency delayed"},"uncertainty":"unknown","dependsOn":["step:O10:M1"]},{"ref":"step:O10:M3","revision":"m1","title":"Second priority: research","status":"active","targetDate":"2026-12-12","uncertainty":"unknown"},{"ref":"step:O10:M4","revision":"m2","change":"withdrawn"}]}`
	dbPath := filepath.Join(t.TempDir(), "pp9-weekly-replay.sqlite")
	openDB := func() (*database.RoutedDB, error) {
		dsn, err := storage.SQLiteDSNAt(dbPath, storage.SQLiteTuning{TxLock: "immediate"})
		if err != nil {
			return nil, err
		}
		return database.Open(t.Context(), database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	}
	db, err := openDB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.EnsureSchemas(t.Context(), db.Primary(),
		database.SchemaProviderFunc(Schema),
		database.SchemaProviderFunc(cal.Schema),
		database.SchemaProviderFunc(work.Schema),
		database.SchemaProviderFunc(workspace.Schema),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
		VALUES('work-release','Prepare release',45,45,'2026-12-08T10:00:00Z','2026-12-08T10:00:00Z'),
		('work-review','Review launch packet',30,30,'2026-12-08T10:00:00Z','2026-12-08T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	reader := &queuedReader{results: []readResult{{data: []byte(first)}, {data: []byte(slipped)}}}
	router := mux.NewRouter()
	Module(db, clock, reader).Mount(router)
	calendarhandler.Module(db, clock, log.New(io.Discard, "", 0), nil, nil).Mount(router)
	service := cal.NewService(cal.NewSQLiteRepository(db, clock))
	allocation, err := service.Create(t.Context(), cal.CreateInput{WorkItemID: "work-release", LocalDate: "2026-12-12", StartMinutes: 600, DurationMinutes: 45})
	if err != nil {
		t.Fatal(err)
	}
	competing, err := service.Create(t.Context(), cal.CreateInput{WorkItemID: "work-review", LocalDate: "2026-12-12", StartMinutes: 660, DurationMinutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO calendar_allocation_locks(allocation_id) VALUES(?)`, competing.ID); err != nil {
		t.Fatal(err)
	}
	principal := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:portfolio-slip-replay", Verified: true}
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	busyResponse := request(http.MethodPost, "/api/v1/calendar/events", `{"title":"Synthetic busy time","subject":"weekly replay fixture","availability":"busy","timezone":"America/New_York","all_day":false,"start_at":"2026-12-13T09:00:00-05:00","end_at":"2026-12-13T10:00:00-05:00","idempotency_key":"pp9-weekly-busy"}`)
	var busy cal.Event
	if busyResponse.Code != http.StatusCreated || json.Unmarshal(busyResponse.Body.Bytes(), &busy) != nil {
		t.Fatalf("create synthetic busy fixture status=%d body=%s", busyResponse.Code, busyResponse.Body.String())
	}
	readPortfolio := func() response {
		recorder := request(http.MethodPost, RefreshRoot+"O10", "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("Portfolio refresh status=%d body=%s", recorder.Code, recorder.Body.String())
		}
		var result response
		if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	initial := readPortfolio()
	if len(initial.Changes) != 4 || initial.Snapshot.Revision != "r1" {
		t.Fatalf("initial Portfolio read = %+v", initial)
	}
	accept := request(http.MethodPost, Root+"/step:O10:M2/acceptance", `{"accepted":true}`)
	if accept.Code != http.StatusOK {
		t.Fatalf("accept baseline status=%d body=%s", accept.Code, accept.Body.String())
	}
	if accept := request(http.MethodPost, Root+"/step:O10:M4/acceptance", `{"accepted":true}`); accept.Code != http.StatusOK {
		t.Fatalf("accept second synthetic baseline status=%d body=%s", accept.Code, accept.Body.String())
	}
	changed := readPortfolio()
	var releaseChange *d.Change
	for i := range changed.Changes {
		if changed.Changes[i].Ref == "step:O10:M2" {
			releaseChange = &changed.Changes[i]
			break
		}
	}
	if releaseChange == nil || releaseChange.Kind != "changed" || releaseChange.ScheduleImpact != "review_required" ||
		!releaseChange.Accepted || releaseChange.Before == nil || releaseChange.Before.TargetDate != "2026-12-10" ||
		releaseChange.After == nil || releaseChange.After.TargetDate != "2026-12-12" ||
		len(releaseChange.After.DependsOn) != 1 || releaseChange.After.DependsOn[0] != "step:O10:M1" {
		t.Fatalf("slipped dependency did not produce an explainable accepted-plan review: %+v", releaseChange)
	}
	var withdrawnChange *d.Change
	for i := range changed.Changes {
		if changed.Changes[i].Ref == "step:O10:M4" {
			withdrawnChange = &changed.Changes[i]
			break
		}
	}
	if withdrawnChange == nil || withdrawnChange.Kind != "withdrawn" || !withdrawnChange.Accepted || withdrawnChange.ScheduleImpact != "review_required" {
		t.Fatalf("explicit withdrawal did not retain an accepted review: %+v", withdrawnChange)
	}
	var unknown *d.Tracked
	for i := range changed.Snapshot.Items {
		if changed.Snapshot.Items[i].Item.Ref == "step:O10:M3" {
			unknown = &changed.Snapshot.Items[i]
			break
		}
	}
	if unknown == nil || unknown.Item.Uncertainty != "unknown" || unknown.Item.Forecast != nil {
		t.Fatalf("unknown forecast was inferred during the weekly replay: %+v", unknown)
	}
	previewBody, _ := json.Marshal(map[string]any{
		"allocation_id": allocation.ID, "expected_revision": allocation.Revision,
		// The proposed 10:00 slot starts after the retained 09:00–10:00 busy event.
		"target_local_date": "2026-12-13", "start_minutes": 600,
	})
	previewResponse := request(http.MethodPost, "/api/v1/calendar/move-proposals", string(previewBody))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("move preview status=%d body=%s", previewResponse.Code, previewResponse.Body.String())
	}
	var proposal cal.AllocationMoveProposal
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &proposal); err != nil {
		t.Fatal(err)
	}
	if proposal.State != "feasible" || proposal.Before.LocalDate != "2026-12-12" || proposal.After.LocalDate != "2026-12-13" || proposal.After.StartMinutes != 600 {
		t.Fatalf("preview did not offer a usable alternative: %+v", proposal)
	}
	day, err := service.ListRange(t.Context(), "2026-12-12", "2026-12-12")
	if err != nil || len(day.Allocations) != 2 {
		t.Fatalf("preview mutated accepted work: %+v err=%v", day, err)
	}
	seen := map[string]bool{}
	for _, item := range day.Allocations {
		seen[item.ID] = true
	}
	if !seen[allocation.ID] || !seen[competing.ID] {
		t.Fatalf("preview changed one of the competing commitments: %+v", day.Allocations)
	}
	applyBody, _ := json.Marshal(map[string]any{"expected_schedule_revision": proposal.BaseRevision, "idempotency_key": "pp9-slip-apply"})
	applyResponse := request(http.MethodPost, "/api/v1/calendar/move-proposals/"+proposal.ID+"/apply", string(applyBody))
	if applyResponse.Code != http.StatusOK {
		t.Fatalf("move apply status=%d body=%s", applyResponse.Code, applyResponse.Body.String())
	}
	day, err = service.ListRange(t.Context(), "2026-12-13", "2026-12-13")
	if err != nil || len(day.Allocations) != 1 || day.Allocations[0].ID != allocation.ID || day.Allocations[0].StartMinutes != 600 {
		t.Fatalf("applied move missing from alternative day or moved the wrong commitment: %+v err=%v", day, err)
	}
	day, err = service.ListRange(t.Context(), "2026-12-12", "2026-12-12")
	if err != nil || len(day.Allocations) != 1 || day.Allocations[0].ID != competing.ID || !day.Allocations[0].Locked {
		t.Fatalf("apply disturbed the competing commitment: %+v err=%v", day, err)
	}
	undoResponse := request(http.MethodPost, "/api/v1/calendar/move-proposals/"+proposal.ID+"/undo", `{"idempotency_key":"pp9-slip-undo"}`)
	if undoResponse.Code != http.StatusOK {
		t.Fatalf("move undo status=%d body=%s", undoResponse.Code, undoResponse.Body.String())
	}
	var undone cal.UndoMoveResult
	if err := json.Unmarshal(undoResponse.Body.Bytes(), &undone); err != nil {
		t.Fatal(err)
	}
	if !undone.Restored || undone.Allocation == nil || undone.Allocation.LocalDate != "2026-12-12" {
		t.Fatalf("undo did not restore the prior placement: %+v", undone)
	}
	day, err = service.ListRange(t.Context(), "2026-12-12", "2026-12-13")
	if err != nil || len(day.Allocations) != 2 {
		t.Fatalf("undo did not restore the two-item schedule: %+v err=%v", day, err)
	}
	seen = map[string]bool{}
	for _, item := range day.Allocations {
		seen[item.ID] = true
	}
	if !seen[allocation.ID] || !seen[competing.ID] {
		t.Fatalf("undo failed to preserve both commitments: %+v", day.Allocations)
	}
	for _, item := range day.Allocations {
		if item.ID == competing.ID && !item.Locked {
			t.Fatalf("undo lost the competing locked commitment: %+v", item)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = openDB()
	if err != nil {
		t.Fatal(err)
	}
	router = mux.NewRouter()
	Module(db, clock, reader).Mount(router)
	calendarhandler.Module(db, clock, log.New(io.Discard, "", 0), nil, nil).Mount(router)
	service = cal.NewService(cal.NewSQLiteRepository(db, clock))
	currentResponse := request(http.MethodGet, Root, "")
	var current response
	if currentResponse.Code != http.StatusOK || json.Unmarshal(currentResponse.Body.Bytes(), &current) != nil {
		t.Fatalf("Portfolio review after SQLite reopen status=%d body=%s", currentResponse.Code, currentResponse.Body.String())
	}
	var releaseBaseline *d.Tracked
	for i := range current.Snapshot.Items {
		if current.Snapshot.Items[i].Item.Ref == "step:O10:M2" {
			releaseBaseline = &current.Snapshot.Items[i]
			break
		}
	}
	if releaseBaseline == nil || !releaseBaseline.Accepted || releaseBaseline.AcceptedItem == nil || releaseBaseline.AcceptedItem.TargetDate != "2026-12-10" {
		t.Fatalf("calendar undo changed the preserved Portfolio decision: %+v", releaseBaseline)
	}
	var withdrawnBaseline *d.Tracked
	for i := range current.Snapshot.Items {
		if current.Snapshot.Items[i].Item.Ref == "step:O10:M4" {
			withdrawnBaseline = &current.Snapshot.Items[i]
			break
		}
	}
	if withdrawnBaseline == nil || !withdrawnBaseline.Accepted || withdrawnBaseline.AcceptedItem == nil || withdrawnBaseline.AcceptedItem.TargetDate != "2026-12-12" {
		t.Fatalf("reopened Portfolio store lost the accepted withdrawn baseline: %+v", withdrawnBaseline)
	}
	withdrawalReview := false
	for _, change := range current.Changes {
		if change.Ref == "step:O10:M4" && change.Kind == "withdrawn" && change.ScheduleImpact == "review_required" {
			withdrawalReview = true
		}
	}
	if !withdrawalReview {
		t.Fatalf("reopened Portfolio store lost the explicit withdrawal review: %+v", current.Changes)
	}
	for _, tracked := range current.Snapshot.Items {
		if tracked.Item.Ref == "step:O10:M3" && (tracked.Item.Uncertainty != "unknown" || tracked.Item.Forecast != nil) {
			t.Fatalf("reopened Portfolio store inferred an unknown forecast: %+v", tracked.Item)
		}
	}
	day, err = service.ListRange(t.Context(), "2026-12-12", "2026-12-12")
	if err != nil || len(day.Allocations) != 2 {
		t.Fatalf("reopened weekly schedule did not preserve both commitments: %+v err=%v", day, err)
	}
	seen = map[string]bool{}
	for _, item := range day.Allocations {
		seen[item.ID] = true
		if item.ID == competing.ID && !item.Locked {
			t.Fatalf("reopened weekly schedule lost locked state: %+v", item)
		}
	}
	if !seen[allocation.ID] || !seen[competing.ID] {
		t.Fatalf("reopened weekly schedule changed allocation identity: %+v", day.Allocations)
	}
	if err := db.Primary().QueryRowContext(t.Context(), `SELECT revision FROM calendar_events WHERE id=?`, busy.ID).Scan(&busy.Revision); err != nil || busy.Revision != 1 {
		t.Fatalf("reopened busy-time fixture was not retained: revision=%d err=%v", busy.Revision, err)
	}
}

type readResult struct {
	data []byte
	err  error
}
type queuedReader struct {
	results []readResult
	next    int
}

func (r *queuedReader) Read(context.Context, string) ([]byte, error) {
	if r.next >= len(r.results) {
		return nil, errors.New("test reader exhausted")
	}
	result := r.results[r.next]
	r.next++
	return result.data, result.err
}

func TestRefreshRouteRejectsUnverifiedCallersBeforeSourceRead(t *testing.T) {
	projection := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Milestone","status":"active","uncertainty":"unknown"}]}`
	reader := &queuedReader{results: []readResult{{data: []byte(projection)}}}
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), scheduletest.New(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)), reader).Mount(router)
	unauthorized := httptest.NewRecorder()
	router.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, RefreshRoot+"O10", nil))
	if unauthorized.Code != http.StatusUnauthorized || reader.next != 0 {
		t.Fatalf("unverified refresh reached source: status=%d reads=%d", unauthorized.Code, reader.next)
	}
}

func TestAcceptanceRouteRejectsWithdrawnSourceFacts(t *testing.T) {
	active := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Milestone","status":"active","uncertainty":"unknown"}]}`
	withdrawn := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r2","observedAt":"2026-12-07T11:30:00Z","freshUntil":"2026-12-08T11:30:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m2","change":"withdrawn"}]}`
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	reader := &queuedReader{results: []readResult{{data: []byte(active)}, {data: []byte(withdrawn)}}}
	Module(database.NewFromPrimary(db), scheduletest.New(time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)), reader).Mount(router)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:portfolio-withdrawal-test", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	if w := request(http.MethodPost, RefreshRoot+"O10", ""); w.Code != http.StatusOK {
		t.Fatalf("initial refresh status=%d", w.Code)
	}
	if w := request(http.MethodPost, RefreshRoot+"O10", ""); w.Code != http.StatusOK {
		t.Fatalf("withdrawal refresh status=%d", w.Code)
	}
	w := request(http.MethodPost, Root+"/step:O10:M3/acceptance", `{"accepted":true}`)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "portfolio_item_not_acceptable") {
		t.Fatalf("withdrawn acceptance status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestUnknownForecastAndWithdrawalPreserveAcceptedDecisionAndLockedWork(t *testing.T) {
	const active = `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r1","observedAt":"2026-12-08T11:00:00Z","freshUntil":"2026-12-09T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M2","revision":"m1","title":"Release","status":"active","targetDate":"2026-12-10","uncertainty":"unknown"}]}`
	const withdrawn = `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r2","observedAt":"2026-12-08T11:30:00Z","freshUntil":"2026-12-09T11:30:00Z","completeness":"complete","items":[{"ref":"step:O10:M2","revision":"m2","change":"withdrawn"}]}`
	db := database.NewFromPrimary(databasetest.NewSQLite(t))
	if err := database.EnsureSchemas(t.Context(), db.Primary(), database.SchemaProviderFunc(Schema), database.SchemaProviderFunc(cal.Schema), database.SchemaProviderFunc(work.Schema), database.SchemaProviderFunc(workspace.Schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at) VALUES('work-fixed','Fixed appointment',30,30,'2026-12-08T10:00:00Z','2026-12-08T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	reader := &queuedReader{results: []readResult{{data: []byte(active)}, {data: []byte(withdrawn)}}}
	router := mux.NewRouter()
	Module(db, clock, reader).Mount(router)
	service := cal.NewService(cal.NewSQLiteRepository(db, clock))
	allocation, err := service.Create(t.Context(), cal.CreateInput{WorkItemID: "work-fixed", LocalDate: "2026-12-10", StartMinutes: 600, DurationMinutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO calendar_allocation_locks(allocation_id) VALUES(?)`, allocation.ID); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		principal := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:unknown-withdrawal-replay", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	decode := func(w *httptest.ResponseRecorder) response {
		t.Helper()
		var got response
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode status=%d response: %v", w.Code, err)
		}
		return got
	}
	if w := request(http.MethodPost, RefreshRoot+"O10", ""); w.Code != http.StatusOK {
		t.Fatalf("initial refresh status=%d body=%s", w.Code, w.Body.String())
	} else {
		got := decode(w)
		item := got.Snapshot.Items[0].Item
		if item.TargetDate != "2026-12-10" || item.Forecast != nil || item.Uncertainty != "unknown" {
			t.Fatalf("unknown forecast was inferred or lost: %+v", item)
		}
	}
	if w := request(http.MethodPost, Root+"/step:O10:M2/acceptance", `{"accepted":true}`); w.Code != http.StatusOK {
		t.Fatalf("acceptance status=%d body=%s", w.Code, w.Body.String())
	}
	w := request(http.MethodPost, RefreshRoot+"O10", "")
	if w.Code != http.StatusOK {
		t.Fatalf("withdrawal refresh status=%d body=%s", w.Code, w.Body.String())
	}
	got := decode(w)
	if len(got.Changes) != 1 || got.Changes[0].Kind != "withdrawn" || got.Changes[0].ScheduleImpact != "review_required" || !got.Changes[0].Accepted {
		t.Fatalf("withdrawal did not preserve decision context and request review: %+v", got.Changes)
	}
	w = request(http.MethodGet, Root, "")
	if w.Code != http.StatusOK {
		t.Fatalf("snapshot read status=%d body=%s", w.Code, w.Body.String())
	}
	got = decode(w)
	if len(got.Snapshot.Items) != 1 || !got.Snapshot.Items[0].Accepted || got.Snapshot.Items[0].AcceptedItem == nil || got.Snapshot.Items[0].AcceptedItem.TargetDate != "2026-12-10" {
		t.Fatalf("withdrawal erased accepted baseline: %+v", got.Snapshot.Items)
	}
	day, err := service.ListRange(t.Context(), "2026-12-10", "2026-12-10")
	if err != nil || len(day.Allocations) != 1 || day.Allocations[0].ID != allocation.ID || !day.Allocations[0].Locked {
		t.Fatalf("source withdrawal altered locked personal commitment: %+v err=%v", day, err)
	}
}

func TestReaderFromEnvironmentRequiresAValidArgvArray(t *testing.T) {
	for _, raw := range []string{`not-json`, `[]`, `[""]`, `["bad\u0000arg"]`} {
		if _, err := ReaderFromEnvironment(raw); err == nil {
			t.Errorf("accepted invalid reader config %q", raw)
		}
	}
	if reader, err := ReaderFromEnvironment(""); err != nil || reader != nil {
		t.Fatalf("unset reader = %v, %v", reader, err)
	}
}

// This opt-in proof invokes the independent, read-only Portfolio CLI and sends
// its result through the real Planner refresh route into a disposable SQLite DB.
func TestLivePortfolioProjectionThroughRefreshRoute(t *testing.T) {
	reader, err := ReaderFromEnvironment(os.Getenv("PERSONAL_PLANNER_PORTFOLIO_LIVE_READER"))
	if err != nil {
		t.Fatal(err)
	}
	if reader == nil {
		t.Skip("set PERSONAL_PLANNER_PORTFOLIO_LIVE_READER to a JSON argv array for the read-only producer")
	}
	line := os.Getenv("PERSONAL_PLANNER_PORTFOLIO_LIVE_LINE")
	if line == "" {
		line = "O15"
	}
	if !regexp.MustCompile(`^[A-Z][0-9]{1,3}$`).MatchString(line) {
		t.Fatalf("invalid live Portfolio line identifier %q", line)
	}

	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db,
		database.SchemaProviderFunc(Schema),
		database.SchemaProviderFunc(cal.Schema),
		database.SchemaProviderFunc(work.Schema),
		database.SchemaProviderFunc(workspace.Schema),
	); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Now().UTC())
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), clock, reader).Mount(router)
	calendarhandler.Module(database.NewFromPrimary(db), clock, log.New(io.Discard, "", 0), nil, nil).Mount(router)
	request := func(method, path, body string) (*httptest.ResponseRecorder, response) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:portfolio-live-read-proof", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var got response
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatalf("decode refresh response: %v", err)
			}
		}
		return w, got
	}
	refresh := func() (*httptest.ResponseRecorder, response) {
		return request(http.MethodPost, RefreshRoot+line, "")
	}
	firstStatus, first := refresh()
	if firstStatus.Code != http.StatusOK {
		t.Fatalf("refresh route returned %d (response body withheld)", firstStatus.Code)
	}
	if first.Snapshot.Producer != "portfolio" || first.Snapshot.Version != 1 || first.Snapshot.Completeness != "complete" || first.Snapshot.DateSemantics != "date-only" || first.Snapshot.Revision == "" || len(first.Snapshot.Items) == 0 || !first.Fresh {
		t.Fatalf("real projection failed contract/freshness checks: producer=%q version=%d completeness=%q dateSemantics=%q revisionPresent=%t items=%d fresh=%t", first.Snapshot.Producer, first.Snapshot.Version, first.Snapshot.Completeness, first.Snapshot.DateSemantics, first.Snapshot.Revision != "", len(first.Snapshot.Items), first.Fresh)
	}
	secondStatus, second := refresh()
	if secondStatus.Code != http.StatusOK {
		t.Fatalf("repeat refresh returned %d (response body withheld)", secondStatus.Code)
	}
	if second.Snapshot.Revision != first.Snapshot.Revision || len(second.Snapshot.Items) != len(first.Snapshot.Items) || !second.Fresh {
		t.Fatalf("repeat read changed projection: sameRevision=%t firstItems=%d secondItems=%d fresh=%t", second.Snapshot.Revision == first.Snapshot.Revision, len(first.Snapshot.Items), len(second.Snapshot.Items), second.Fresh)
	}
	datedItems := 0
	for _, row := range first.Snapshot.Items {
		if row.Item.TargetDate != "" {
			datedItems++
		}
	}
	if datedItems == 0 {
		t.Fatalf("read-only Portfolio projection has no dated commitments for scheduling: line=%s items=%d", line, len(first.Snapshot.Items))
	}
	today := clock.Now().UTC().Format("2006-01-02")
	var selected *d.Tracked
	for i := range first.Snapshot.Items {
		row := &first.Snapshot.Items[i]
		if row.Item.TargetDate > today && (selected == nil || row.Item.TargetDate < selected.Item.TargetDate) {
			selected = row
		}
	}
	if selected == nil {
		t.Fatalf("Portfolio projection has no future target for a live-source scheduling replay: line=%s datedItems=%d", line, datedItems)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
		VALUES('live-portfolio-synthetic-work','Synthetic schedule conflict',45,45,?,?)`, clock.Now().UTC().Format(time.RFC3339Nano), clock.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	service := cal.NewService(cal.NewSQLiteRepository(database.NewFromPrimary(db), clock))
	allocation, err := service.Create(t.Context(), cal.CreateInput{WorkItemID: "live-portfolio-synthetic-work", LocalDate: selected.Item.TargetDate, StartMinutes: 600, DurationMinutes: 45})
	if err != nil {
		t.Fatalf("create disposable schedule conflict: %v", err)
	}
	acceptPath := Root + "/" + selected.Item.Ref + "/acceptance"
	if w, _ := request(http.MethodPost, acceptPath, `{"accepted":true}`); w.Code != http.StatusOK {
		t.Fatalf("accept dated source baseline status=%d (response body withheld)", w.Code)
	}
	moveDate, err := time.Parse("2006-01-02", selected.Item.TargetDate)
	if err != nil {
		t.Fatalf("parse source target date: %v", err)
	}
	newDate := moveDate.AddDate(0, 0, 1).Format("2006-01-02")
	previewBody, _ := json.Marshal(map[string]any{
		"allocation_id": allocation.ID, "expected_revision": allocation.Revision,
		"target_local_date": newDate, "start_minutes": 540,
	})
	previewResponse, _ := request(http.MethodPost, "/api/v1/calendar/move-proposals", string(previewBody))
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("live-source schedule preview status=%d (response body withheld)", previewResponse.Code)
	}
	var proposal cal.AllocationMoveProposal
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &proposal); err != nil {
		t.Fatal(err)
	}
	if proposal.State != "feasible" || proposal.Before.LocalDate != selected.Item.TargetDate || proposal.After.LocalDate != newDate {
		t.Fatalf("live-source move preview not feasible: state=%q before=%q after=%q", proposal.State, proposal.Before.LocalDate, proposal.After.LocalDate)
	}
	day, err := service.ListRange(t.Context(), selected.Item.TargetDate, selected.Item.TargetDate)
	if err != nil || len(day.Allocations) != 1 || day.Allocations[0].ID != allocation.ID {
		t.Fatalf("preview mutated disposable schedule: allocations=%d err=%v", len(day.Allocations), err)
	}
	applyBody, _ := json.Marshal(map[string]any{"expected_schedule_revision": proposal.BaseRevision, "idempotency_key": "pp9-live-apply"})
	if w, _ := request(http.MethodPost, "/api/v1/calendar/move-proposals/"+proposal.ID+"/apply", string(applyBody)); w.Code != http.StatusOK {
		t.Fatalf("live-source move apply status=%d (response body withheld)", w.Code)
	}
	if w, _ := request(http.MethodPost, "/api/v1/calendar/move-proposals/"+proposal.ID+"/undo", `{"idempotency_key":"pp9-live-undo"}`); w.Code != http.StatusOK {
		t.Fatalf("live-source move undo status=%d (response body withheld)", w.Code)
	}
	day, err = service.ListRange(t.Context(), selected.Item.TargetDate, selected.Item.TargetDate)
	if err != nil || len(day.Allocations) != 1 || day.Allocations[0].ID != allocation.ID || day.Allocations[0].LocalDate != selected.Item.TargetDate {
		t.Fatalf("undo did not restore disposable schedule: allocations=%d err=%v", len(day.Allocations), err)
	}
	currentStatus, current := request(http.MethodGet, Root, "")
	if currentStatus.Code != http.StatusOK {
		t.Fatalf("accepted Portfolio baseline readback status=%d", currentStatus.Code)
	}
	accepted := false
	for _, row := range current.Snapshot.Items {
		if row.Item.Ref == selected.Item.Ref {
			accepted = row.Accepted && row.AcceptedItem != nil && row.AcceptedItem.TargetDate == selected.Item.TargetDate
		}
	}
	if !accepted {
		t.Fatal("calendar undo did not preserve the accepted live Portfolio baseline")
	}
	t.Logf("live Portfolio scheduling replay: line=%s items=%d datedItems=%d proposal=feasible apply=success undo=restored acceptedBaseline=preserved", line, len(first.Snapshot.Items), datedItems)
}

type response struct {
	Snapshot d.Snapshot `json:"snapshot"`
	Changes  []d.Change `json:"changes"`
	Fresh    bool       `json:"fresh"`
}

func TestExecReaderPassesArgumentsWithoutShellExpansion(t *testing.T) {
	reader := ExecReader{"/usr/bin/printf", "%s|%s|%s|%s"}
	got, err := reader.Read(context.Background(), "O10;touch /tmp/not-created")
	if err != nil {
		t.Fatal(err)
	}
	want := "portfolio-projection|--line|O10;touch /tmp/not-created|"
	if strings.TrimSpace(string(got)) != strings.TrimSpace(want) {
		t.Fatalf("argv output = %q", got)
	}
}

func TestExecScheduleReaderUsesVersionedReadOnlyCommand(t *testing.T) {
	reader := ExecReader{"/usr/bin/printf", "%s|"}
	got, err := reader.ReadSchedule(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "portfolio-schedule-projection|" {
		t.Fatalf("schedule argv output = %q", got)
	}
}

func TestExecReaderFailureKeepsASanitizedStderrTail(t *testing.T) {
	script := `printf 'Traceback (most recent call last):\n  early detail that scrolls away\n' >&2
printf '  File "/home/someone/.vrooli/portfolio/steward/bin/steward.py", line 3002\n' >&2
printf '    raise ValueError(message)\n' >&2
printf 'ValueError: Portfolio schedule times must use America/New_York token=abc123\x1b[0m\n' >&2
exit 3`
	reader := ExecReader{"/bin/sh", "-c", script, "steward"}
	_, err := reader.ReadSchedule(context.Background())
	if err == nil {
		t.Fatal("a failing Portfolio read returned no error")
	}
	msg := err.Error()
	for _, want := range []string{"portfolio-schedule-projection failed", "exit status 3",
		`File "~/.vrooli/portfolio/steward/bin/steward.py"`, "ValueError: Portfolio schedule times must use America/New_York", "token=[redacted]"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("error %q lacks %q", msg, want)
		}
	}
	for _, leaked := range []string{"abc123", "someone", "early detail", "\x1b"} {
		if strings.Contains(msg, leaked) {
			t.Fatalf("error %q leaks %q", msg, leaked)
		}
	}
	if long := StderrTail(strings.Repeat("x", 2000)); len([]rune(long)) != stderrTailRunes+1 {
		t.Fatalf("tail is not bounded: %d runes", len([]rune(long)))
	}
}

type scheduleFixtureReader struct {
	data          string
	err           error
	scheduleReads int
}

func (r *scheduleFixtureReader) Read(context.Context, string) ([]byte, error) {
	return nil, errors.New("unexpected projection read")
}

func (r *scheduleFixtureReader) ReadSchedule(context.Context) ([]byte, error) {
	r.scheduleReads++
	return []byte(r.data), r.err
}

func TestScheduleReadIsCachedAndRefreshRecordsSourceStatus(t *testing.T) {
	reader := &scheduleFixtureReader{data: `{"version":1,"timezone":"America/New_York","events":[],"roadmap":[]}`}
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), scheduletest.New(time.Now()), reader).Mount(router)
	request := func(authenticated bool, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if authenticated {
			p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:portfolio-schedule-test", Verified: true}
			req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	if response := request(false, http.MethodGet, ScheduleRoot); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous response = %d", response.Code)
	}
	if response := request(true, http.MethodGet, ScheduleRoot); response.Code != http.StatusOK || reader.scheduleReads != 0 || !strings.Contains(response.Body.String(), `"state":"unavailable"`) {
		t.Fatalf("cached GET should return the empty saved view without polling: status=%d reads=%d body=%s", response.Code, reader.scheduleReads, response.Body)
	}
	refresh := func() *httptest.ResponseRecorder { return request(true, http.MethodPost, ScheduleRefreshRoot) }
	if response := refresh(); response.Code != http.StatusOK || reader.scheduleReads != 1 || !strings.Contains(response.Body.String(), `"events":[]`) {
		t.Fatalf("initial refresh = %d reads=%d %s", response.Code, reader.scheduleReads, response.Body)
	}
	reader.data = `{"version":1,"timezone":"America/New_York","events":[{"title":"Review YouTube draft"}],"roadmap":[]}`
	if response := request(true, http.MethodGet, ScheduleRoot); response.Code != http.StatusOK ||
		response.Header().Get("Cache-Control") != "private, no-store" ||
		!strings.Contains(response.Body.String(), `"events":[]`) || reader.scheduleReads != 1 {
		t.Fatalf("GET unexpectedly observed source instead of saved view: %d reads=%d %s", response.Code, reader.scheduleReads, response.Body)
	}
	if response := refresh(); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Review YouTube draft") {
		t.Fatalf("refresh did not save updated source = %d %s", response.Code, response.Body)
	}
	reader.data = `{"version":99}`
	if response := refresh(); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"state":"incompatible"`) ||
		!strings.Contains(response.Body.String(), "Review YouTube draft") {
		t.Fatalf("incompatible source did not preserve the last-good schedule: %d %s", response.Code, response.Body)
	}
	reader.err = errors.New("synthetic outage")
	if response := refresh(); response.Code != http.StatusOK ||
		!strings.Contains(response.Body.String(), `"state":"unavailable"`) ||
		!strings.Contains(response.Body.String(), "Review YouTube draft") {
		t.Fatalf("unavailable source did not preserve the last-good schedule: %d %s", response.Code, response.Body)
	}
}

func TestLiveScheduleRejectsMismatchedWorkspaceBeforeSourceRead(t *testing.T) {
	reader := &scheduleFixtureReader{data: `{"version":1,"timezone":"America/New_York","events":[],"roadmap":[]}`}
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(database.NewFromPrimary(db), scheduletest.New(time.Now()), reader).Mount(router)
	principal := identity.Principal{
		Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator,
		Subject: "private-workspace-owner-a", Verified: true,
	}
	req := httptest.NewRequest(http.MethodPost, ScheduleRefreshRoot, nil)
	req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
	req.Header.Set(workspaceaccess.WorkspaceHeader, "workspace-b")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("mismatched workspace response = %d %s", response.Code, response.Body)
	}
	if reader.scheduleReads != 0 {
		t.Fatalf("Portfolio was read %d times for a mismatched workspace", reader.scheduleReads)
	}
	if response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("private workspace response cache policy = %q", response.Header().Get("Cache-Control"))
	}
}

func TestLiveSchedulePreservesOwnerWorkAcrossOutageAndRecovery(t *testing.T) {
	const initial = `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"schedule-r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-10T13:00:00Z","availability":"available","completeness":"complete","timezone":"America/New_York","events":[],"roadmap":[],"sources":[],"ownerWork":{"contract":"portfolio.owner-work","version":1,"producer":"portfolio","availability":"available","revision":"owner-r17","observedAt":"2026-12-10T11:00:00Z","sourceStates":[{"sourceId":"content-desk","availability":"available","completeness":"complete","freshness":"fresh","sourceRevision":"17"}],"items":[{"id":"content-desk:intent-review-7","sourceId":"content-desk","sourceItemId":"intent-review-7","revision":2,"sourceRevision":"17","sourceFreshness":"fresh","sourceCompleteness":"complete","eventTime":{"value":"2026-12-15","meaning":"wanted-by","precision":"date","timeZone":"America/New_York"},"acceptedAllocation":{"state":"not-represented-by-source"}}]}}`
	const recovered = `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"schedule-r2","observedAt":"2026-12-10T14:00:00Z","freshUntil":"2026-12-10T16:00:00Z","availability":"available","completeness":"complete","timezone":"America/New_York","events":[],"roadmap":[],"sources":[],"ownerWork":{"contract":"portfolio.owner-work","version":1,"producer":"portfolio","availability":"available","revision":"owner-r18","observedAt":"2026-12-10T14:00:00Z","sourceStates":[{"sourceId":"content-desk","availability":"available","completeness":"complete","freshness":"fresh","sourceRevision":"18"}],"items":[{"id":"content-desk:intent-review-7","sourceId":"content-desk","sourceItemId":"intent-review-7","revision":3,"sourceRevision":"18","sourceFreshness":"fresh","sourceCompleteness":"complete","eventTime":{"value":"2026-12-16","meaning":"wanted-by","precision":"date","timeZone":"America/New_York"},"acceptedAllocation":{"state":"not-represented-by-source"}}]}}`
	reader := &scheduleFixtureReader{data: initial}
	db := database.NewFromPrimary(databasetest.NewSQLite(t))
	if err := database.EnsureSchemas(t.Context(), db.Primary(),
		database.SchemaProviderFunc(Schema),
		database.SchemaProviderFunc(cal.Schema),
		database.SchemaProviderFunc(work.Schema),
		database.SchemaProviderFunc(workspace.Schema),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
		VALUES('work-existing-allocation','Prepare release',45,45,'2026-12-10T10:00:00Z','2026-12-10T10:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	router := mux.NewRouter()
	Module(db, clock, reader).Mount(router)
	calendarhandler.Module(db, clock, log.New(io.Discard, "", 0), nil, nil).Mount(router)
	calendar := cal.NewService(cal.NewSQLiteRepository(db, clock))
	allocation, err := calendar.Create(t.Context(), cal.CreateInput{
		WorkItemID: "work-existing-allocation", LocalDate: "2026-12-15", StartMinutes: 600, DurationMinutes: 45,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO calendar_allocation_locks(allocation_id) VALUES(?)`, allocation.ID); err != nil {
		t.Fatal(err)
	}
	request := func() d.ScheduleView {
		req := httptest.NewRequest(http.MethodPost, ScheduleRefreshRoot, nil)
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:portfolio-recovery-test", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("schedule response = %d %s", w.Code, w.Body)
		}
		var view d.ScheduleView
		if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
			t.Fatalf("decode schedule response: %v", err)
		}
		return view
	}
	assertAllocationUnchanged := func(stage string) {
		t.Helper()
		day, err := calendar.ListRange(t.Context(), allocation.LocalDate, allocation.LocalDate)
		if err != nil {
			t.Fatalf("%s list existing Planner allocation: %v", stage, err)
		}
		if len(day.Allocations) != 1 {
			t.Fatalf("%s allocation count = %d; owner-work must not create allocations: %+v", stage, len(day.Allocations), day.Allocations)
		}
		got := day.Allocations[0]
		if got.ID != allocation.ID || got.WorkItemID != allocation.WorkItemID || got.LocalDate != allocation.LocalDate ||
			got.StartMinutes != allocation.StartMinutes || got.DurationMinutes != allocation.DurationMinutes ||
			got.State != allocation.State || !got.Locked {
			t.Fatalf("%s changed existing locked Planner allocation: got=%+v want={id:%q work:%q date:%q start:%d duration:%d state:%q locked:true}",
				stage, got, allocation.ID, allocation.WorkItemID, allocation.LocalDate, allocation.StartMinutes,
				allocation.DurationMinutes, allocation.State)
		}
	}
	initialView := request()
	if initialView.Observation.State != "fresh" || initialView.LastGood == nil ||
		!strings.Contains(string(initialView.LastGood.OwnerWork), `"sourceRevision":"17"`) ||
		!strings.Contains(string(initialView.LastGood.OwnerWork), `"acceptedAllocation":{"state":"not-represented-by-source"}`) {
		t.Fatalf("initial owner-work baseline = %+v", initialView)
	}
	assertAllocationUnchanged("initial read")

	// Let the persisted v2 projection age past freshUntil before the next
	// source read fails, so this route-level outage also checks stale last-good.
	clock.Advance(2 * time.Hour)
	reader.err = errors.New("synthetic Portfolio transport outage")
	duringOutage := request()
	if duringOutage.Observation.State != "unavailable" || duringOutage.LastGood == nil ||
		duringOutage.LastGoodFreshness != "stale" ||
		!strings.Contains(string(duringOutage.LastGood.OwnerWork), `"sourceRevision":"17"`) ||
		!strings.Contains(string(duringOutage.LastGood.OwnerWork), `"acceptedAllocation":{"state":"not-represented-by-source"}`) {
		t.Fatalf("stale-cache outage did not preserve stale last-good owner-work: %+v", duringOutage)
	}
	assertAllocationUnchanged("reader outage")

	// Portfolio is unavailable, but Planner's independent personal-calendar
	// route should still accept and return a normal owner event from its store.
	calendarRequest := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:portfolio-recovery-test", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	createEvent := calendarRequest(http.MethodPost, "/api/v1/calendar/events", `{"title":"Personal study block","subject":"owner","availability":"busy","timezone":"America/New_York","all_day":true,"start_date":"2026-12-20","end_date_exclusive":"2026-12-21","idempotency_key":"portfolio-down-personal-event"}`)
	var personalEvent cal.Event
	if createEvent.Code != http.StatusCreated || json.Unmarshal(createEvent.Body.Bytes(), &personalEvent) != nil || personalEvent.ID == "" {
		t.Fatalf("personal calendar create while Portfolio is unavailable = %d %s", createEvent.Code, createEvent.Body)
	}
	listEvent := calendarRequest(http.MethodGet, "/api/v1/calendar/events?start_local_date=2026-12-20&end_local_date=2026-12-20", "")
	var personalEvents struct {
		Events []cal.Event `json:"events"`
	}
	if listEvent.Code != http.StatusOK || json.Unmarshal(listEvent.Body.Bytes(), &personalEvents) != nil ||
		len(personalEvents.Events) != 1 || personalEvents.Events[0].ID != personalEvent.ID || personalEvents.Events[0].Title != "Personal study block" {
		t.Fatalf("personal calendar list while Portfolio is unavailable = %d %s", listEvent.Code, listEvent.Body)
	}
	lastGoodRequest := calendarRequest(http.MethodGet, ScheduleRoot, "")
	var lastGood d.ScheduleView
	if lastGoodRequest.Code != http.StatusOK || json.Unmarshal(lastGoodRequest.Body.Bytes(), &lastGood) != nil ||
		lastGood.Observation.State != "unavailable" || lastGood.LastGood == nil || lastGood.LastGoodFreshness != "stale" ||
		!strings.Contains(string(lastGood.LastGood.OwnerWork), `"sourceRevision":"17"`) || reader.scheduleReads != 2 {
		t.Fatalf("Portfolio view changed during personal calendar operation: status=%d reads=%d body=%s", lastGoodRequest.Code, reader.scheduleReads, lastGoodRequest.Body)
	}

	reader.err = nil
	reader.data = recovered
	afterRecovery := request()
	if afterRecovery.Observation.State != "fresh" || afterRecovery.LastGoodFreshness != "fresh" ||
		afterRecovery.LastGood == nil ||
		!strings.Contains(string(afterRecovery.LastGood.OwnerWork), `"sourceRevision":"18"`) ||
		!strings.Contains(string(afterRecovery.LastGood.OwnerWork), `"sourceItemId":"intent-review-7","revision":3`) ||
		!strings.Contains(string(afterRecovery.LastGood.OwnerWork), `"acceptedAllocation":{"state":"not-represented-by-source"}`) {
		t.Fatalf("recovered owner-work projection = %+v", afterRecovery)
	}
	assertAllocationUnchanged("recovered source revision")
}

func TestLiveScheduleHandlerRecoversAfterForcedProcessLoss(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "portfolio-handler-process-recovery.db")
	sourcePath := filepath.Join(t.TempDir(), "portfolio-schedule.json")
	if err := os.WriteFile(sourcePath, []byte(httpRecoveryScheduleR1), 0o600); err != nil {
		t.Fatalf("write initial synthetic Portfolio schedule: %v", err)
	}
	seedCtx, seedCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer seedCancel()
	seedCmd := exec.CommandContext(seedCtx, os.Args[0], "-test.run=^TestPortfolioReadHTTPRecoveryHelper$")
	seedCmd.Env = append(os.Environ(),
		"PP9_HTTP_RECOVERY_HELPER=1",
		"PP9_HTTP_RECOVERY_PHASE=seed",
		"PP9_HTTP_RECOVERY_DB="+dbPath,
		"PP9_HTTP_RECOVERY_SOURCE="+sourcePath,
	)
	stdout, err := seedCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	seedCmd.Stderr = &stderr
	if err := seedCmd.Start(); err != nil {
		t.Fatal(err)
	}
	ready, err := bufio.NewReader(stdout).ReadString('\n')
	fields := strings.Fields(ready)
	if err != nil || len(fields) != 3 || fields[0] != "http-snapshot-committed" {
		_ = seedCmd.Process.Kill()
		_ = seedCmd.Wait()
		t.Fatalf("HTTP seed process did not confirm persisted schedule: ready=%q err=%v stderr=%s", ready, err, stderr.String())
	}
	if err := seedCmd.Process.Kill(); err != nil {
		_ = seedCmd.Wait()
		t.Fatalf("force-stop Planner handler process after commit: %v", err)
	}
	if err := seedCmd.Wait(); err == nil {
		t.Fatal("Planner handler process unexpectedly exited cleanly instead of being force-stopped")
	}
	// The Portfolio producer advances its synthetic source while Planner is
	// unavailable. Planner's durable snapshot remains at r1 until a later read.
	if err := os.WriteFile(sourcePath, []byte(httpRecoveryScheduleR2), 0o600); err != nil {
		t.Fatalf("advance synthetic Portfolio schedule while Planner is down: %v", err)
	}

	recoveryCtx, recoveryCancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer recoveryCancel()
	recoveryCmd := exec.CommandContext(recoveryCtx, os.Args[0], "-test.run=^TestPortfolioReadHTTPRecoveryHelper$")
	recoveryCmd.Env = append(os.Environ(),
		"PP9_HTTP_RECOVERY_HELPER=1",
		"PP9_HTTP_RECOVERY_PHASE=recover",
		"PP9_HTTP_RECOVERY_DB="+dbPath,
		"PP9_HTTP_RECOVERY_SOURCE="+sourcePath,
		"PP9_HTTP_RECOVERY_ALLOCATION_ID="+fields[1],
		"PP9_HTTP_RECOVERY_ALLOCATION_STATE="+fields[2],
	)
	if output, err := recoveryCmd.CombinedOutput(); err != nil {
		t.Fatalf("Planner handler recovery process failed: %v\n%s", err, output)
	}
}

const httpRecoveryScheduleR1 = `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"schedule-http-r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-10T13:00:00Z","availability":"available","completeness":"complete","timezone":"America/New_York","events":[],"roadmap":[],"sources":[],"ownerWork":{"contract":"portfolio.owner-work","version":1,"producer":"portfolio","availability":"available","revision":"owner-http-r17","observedAt":"2026-12-10T11:00:00Z","sourceStates":[{"sourceId":"content-desk","availability":"available","completeness":"complete","freshness":"fresh","sourceRevision":"17"}],"items":[{"id":"content-desk:intent-review-7","sourceId":"content-desk","sourceItemId":"intent-review-7","revision":2,"sourceRevision":"17","sourceFreshness":"fresh","sourceCompleteness":"complete","eventTime":{"value":"2026-12-15","meaning":"wanted-by","precision":"date","timeZone":"America/New_York"},"acceptedAllocation":{"state":"not-represented-by-source"}}]}}`

const httpRecoveryScheduleR2 = `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"schedule-http-r2","observedAt":"2026-12-10T11:30:00Z","freshUntil":"2026-12-10T13:30:00Z","availability":"available","completeness":"complete","timezone":"America/New_York","events":[],"roadmap":[],"sources":[],"ownerWork":{"contract":"portfolio.owner-work","version":1,"producer":"portfolio","availability":"available","revision":"owner-http-r18","observedAt":"2026-12-10T11:30:00Z","sourceStates":[{"sourceId":"content-desk","availability":"available","completeness":"complete","freshness":"fresh","sourceRevision":"18"}],"items":[{"id":"content-desk:intent-review-7","sourceId":"content-desk","sourceItemId":"intent-review-7","revision":3,"sourceRevision":"18","sourceFreshness":"fresh","sourceCompleteness":"complete","eventTime":{"value":"2026-12-16","meaning":"wanted-by","precision":"date","timeZone":"America/New_York"},"acceptedAllocation":{"state":"not-represented-by-source"}}]}}`

// TestPortfolioReadHTTPRecoveryHelper is called only by
// TestLiveScheduleHandlerRecoversAfterForcedProcessLoss. It mounts the real
// portfolio-read module handlers over a disposable file-backed SQLite store.
func TestPortfolioReadHTTPRecoveryHelper(t *testing.T) {
	if os.Getenv("PP9_HTTP_RECOVERY_HELPER") != "1" {
		return
	}
	dbPath := os.Getenv("PP9_HTTP_RECOVERY_DB")
	if dbPath == "" {
		t.Fatal("HTTP recovery helper database path is required")
	}
	sourcePath := os.Getenv("PP9_HTTP_RECOVERY_SOURCE")
	if sourcePath == "" {
		t.Fatal("HTTP recovery helper synthetic source path is required")
	}
	dsn, err := storage.SQLiteDSNAt(dbPath, storage.SQLiteTuning{TxLock: "immediate"})
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), database.Config{
		Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.EnsureSchemas(t.Context(), db.Primary(),
		database.SchemaProviderFunc(Schema),
		database.SchemaProviderFunc(cal.Schema),
		database.SchemaProviderFunc(work.Schema),
		database.SchemaProviderFunc(workspace.Schema),
	); err != nil {
		t.Fatal(err)
	}
	clock := scheduletest.New(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	phase := os.Getenv("PP9_HTTP_RECOVERY_PHASE")
	if phase != "seed" && phase != "recover" {
		t.Fatalf("unknown HTTP recovery phase %q", phase)
	}
	sourceData, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatalf("read synthetic Portfolio schedule for %s phase: %v", phase, err)
	}
	reader := &scheduleFixtureReader{data: string(sourceData)}
	router := mux.NewRouter()
	Module(db, clock, reader).Mount(router)
	request := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		principal := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator, Subject: "personal-planner:http-process-recovery-test", Verified: true}
		req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	assertLockedAllocation := func(stage string) {
		t.Helper()
		calendar := cal.NewService(cal.NewSQLiteRepository(db, clock))
		day, err := calendar.ListRange(t.Context(), "2026-12-15", "2026-12-15")
		if err != nil {
			t.Fatalf("%s read locked allocation: %v", stage, err)
		}
		if len(day.Allocations) != 1 {
			t.Fatalf("%s allocation count=%d; want the one existing Planner allocation", stage, len(day.Allocations))
		}
		got := day.Allocations[0]
		if expectedID := os.Getenv("PP9_HTTP_RECOVERY_ALLOCATION_ID"); phase == "recover" && (expectedID == "" || got.ID != expectedID) {
			t.Fatalf("%s changed Planner allocation identity: got=%q want=%q", stage, got.ID, expectedID)
		}
		if expectedState := os.Getenv("PP9_HTTP_RECOVERY_ALLOCATION_STATE"); phase == "recover" && (expectedState == "" || got.State != expectedState) {
			t.Fatalf("%s changed Planner allocation state: got=%q want=%q", stage, got.State, expectedState)
		}
		if got.WorkItemID != "work-http-recovery" || got.LocalDate != "2026-12-15" || got.StartMinutes != 600 || got.DurationMinutes != 45 || !got.Locked {
			t.Fatalf("%s changed the accepted locked Planner allocation: %+v", stage, got)
		}
	}

	if phase == "seed" {
		if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
			VALUES('work-http-recovery','Synthetic locked work',45,45,'2026-12-10T10:00:00Z','2026-12-10T10:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		calendar := cal.NewService(cal.NewSQLiteRepository(db, clock))
		allocation, err := calendar.Create(t.Context(), cal.CreateInput{WorkItemID: "work-http-recovery", LocalDate: "2026-12-15", StartMinutes: 600, DurationMinutes: 45})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Primary().ExecContext(t.Context(), `INSERT INTO calendar_allocation_locks(allocation_id) VALUES(?)`, allocation.ID); err != nil {
			t.Fatal(err)
		}
		response := request(http.MethodPost, ScheduleRefreshRoot)
		var view d.ScheduleView
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &view) != nil || view.LastGood == nil || view.LastGood.Revision != "schedule-http-r1" {
			t.Fatalf("seed HTTP refresh status=%d body=%s", response.Code, response.Body)
		}
		assertLockedAllocation("seeded handler process")
		if _, err := os.Stdout.WriteString(fmt.Sprintf("http-snapshot-committed %s %s\n", allocation.ID, allocation.State)); err != nil {
			t.Fatal(err)
		}
		select {}
	}

	get := request(http.MethodGet, ScheduleRoot)
	var cached d.ScheduleView
	if get.Code != http.StatusOK || get.Header().Get("Cache-Control") != "private, no-store" ||
		json.Unmarshal(get.Body.Bytes(), &cached) != nil || cached.Observation.State != "fresh" || cached.LastGood == nil ||
		cached.LastGood.Revision != "schedule-http-r1" || !strings.Contains(string(cached.LastGood.OwnerWork), `"sourceRevision":"17"`) || reader.scheduleReads != 0 {
		t.Fatalf("cached GET after process loss = %d reads=%d body=%s", get.Code, reader.scheduleReads, get.Body)
	}
	refresh := request(http.MethodPost, ScheduleRefreshRoot)
	var refreshed d.ScheduleView
	if refresh.Code != http.StatusOK || json.Unmarshal(refresh.Body.Bytes(), &refreshed) != nil ||
		refreshed.Observation.State != "fresh" || refreshed.LastGood == nil || refreshed.LastGood.Revision != "schedule-http-r2" ||
		!strings.Contains(string(refreshed.LastGood.OwnerWork), `"sourceRevision":"18"`) || reader.scheduleReads != 1 {
		t.Fatalf("refresh after Planner downtime and source advance = %d reads=%d body=%s", refresh.Code, reader.scheduleReads, refresh.Body)
	}
	if !strings.Contains(string(refreshed.LastGood.OwnerWork), `"sourceItemId":"intent-review-7","revision":3`) {
		t.Fatalf("new source item revision was not reconciled after Planner restart: %s", refreshed.LastGood.OwnerWork)
	}
	assertLockedAllocation("recovered handler process after source advanced during downtime")
}
