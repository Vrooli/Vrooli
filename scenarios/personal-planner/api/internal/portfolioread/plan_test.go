package portfolioread

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// planFeed is a v2.1 schedule in the producer's shape (steward
// plannable.py): two sources for the sections and one row of each kind,
// plus malformed rows the reader must drop.
const planFeed = `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"minorVersion":1,
"revision":"r1","observedAt":"2026-12-19T16:00:00Z","freshUntil":"2026-12-20T16:00:00Z","availability":"available","completeness":"partial",
"timezone":"America/New_York","roadmap":[],
"events":[
 {"id":"meeting","title":"Weekly meeting","at":"2026-12-22T17:00:00-05:00","operator_action":"Join","timeMeaning":"appointment","source":{"id":"portfolio.operator-schedule"}},
 {"id":"approve-copy","title":"Approve copy","at":"2026-12-22T23:30:00-05:00","operator_action":"Approve copy.","timeMeaning":"due-by-day","source":{"id":"portfolio.operator-schedule"}}],
"milestones":[
 {"id":"O3:M1","line":"O3","lineTitle":"Books","lineStatus":"active","milestone":"M1","title":"Approve a book","status":"next","date":"2026-12-22","dateSource":"forecast","low":"2026-12-22","high":"2026-12-23","timeMeaning":"day-marker"},
 {"id":"O1:M7","line":"O1","lineTitle":"Freelance work","lineStatus":"active","milestone":"M7","title":"Review diagnostic","status":"option","date":"2026-12-15","dateSource":"wanted","low":"","high":"","timeMeaning":"day-marker"},
 {"id":"O1:M7","line":"O1","milestone":"M7","date":"2026-12-16","dateSource":"wanted"},
 {"id":"O1:M8","line":"O1","milestone":"M8","date":"2026-02-30","dateSource":"wanted"},
 {"id":"O1:M9","line":"O1","milestone":"M9","date":"2026-12-30","dateSource":"guess"}],
"reviews":[
 {"id":"PARTNER:review","line":"PARTNER","lineTitle":"Partner","lineStatus":"active","date":"2026-12-20","timeMeaning":"day-marker"},
 {"id":"O9:review","line":"O9","lineStatus":"held","date":"2026-12-19"},
 {"id":"O2:review","line":"O2","date":""}],
"recurring":[
 {"id":"O1:recurring:aaaa","line":"O1","lineTitle":"Freelance work","lineStatus":"active","title":"Exact decisions","kind":"web-form","minutes":120,"perWeek":1,"timeMeaning":"weekly-flexible"},
 {"id":"O2:recurring:bbbb","line":"O2","lineTitle":"Partner relationship","lineStatus":"held","title":"Review options","kind":"relationship","minutes":7.5,"perWeek":0.2},
 {"id":"O8:recurring:cccc","line":"O8","title":"Only if needed","kind":"web-form","minutes":0,"perWeek":0}],
"sources":[
 {"id":"portfolio.operator-schedule","revision":"s1","observedAt":"2026-12-19T16:00:00Z","availability":"available","completeness":"partial"},
 {"id":"portfolio.plans","revision":"s2","observedAt":"2026-12-19T16:00:00Z","availability":"available","completeness":"complete","path":"/p/lines"},
 {"id":"portfolio.forecasts","revision":"s3","observedAt":"2026-12-16T17:54:02Z","availability":"available","completeness":"partial"}]}`

func decodePlanFeed(t *testing.T, raw string) *ScheduleEnvelope {
	t.Helper()
	feed, _, err := DecodeSchedule([]byte(raw), time.Date(2026, 12, 19, 16, 5, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return &feed
}

func TestPlanReadsMilestonesReviewsAndRecurringTime(t *testing.T) {
	plan := PlanFrom(decodePlanFeed(t, planFeed))

	if len(plan.Milestones) != 2 {
		t.Fatalf("milestones = %+v", plan.Milestones)
	}
	wanted, forecast := plan.Milestones[0], plan.Milestones[1]
	if wanted.Ref != "O1:M7" || wanted.ID != "M7" || wanted.Date != "2026-12-15" || wanted.DateSource != DateWanted ||
		wanted.Low != "" || wanted.Line != "O1" || wanted.LineTitle != "Freelance work" || wanted.LineStatus != "active" {
		t.Fatalf("wanted milestone = %+v", wanted)
	}
	if forecast.Ref != "O3:M1" || forecast.DateSource != DateForecast || forecast.Low != "2026-12-22" || forecast.High != "2026-12-23" {
		t.Fatalf("forecast milestone = %+v", forecast)
	}
	if len(plan.Reviews) != 2 || plan.Reviews[0].Line != "O9" || plan.Reviews[0].LineTitle != "O9" || plan.Reviews[0].LineStatus != "held" ||
		plan.Reviews[1].Line != "PARTNER" || plan.Reviews[1].Date != "2026-12-20" {
		t.Fatalf("reviews = %+v", plan.Reviews)
	}
	if len(plan.Recurring) != 2 {
		t.Fatalf("recurring = %+v", plan.Recurring)
	}
	decisions, options := plan.Recurring[0], plan.Recurring[1]
	if decisions.ID != "O1:recurring:aaaa" || decisions.Minutes != 120 || decisions.PerWeek != 1 || decisions.Kind != "web-form" {
		t.Fatalf("weekly decisions = %+v", decisions)
	}
	if options.Minutes != 8 || options.PerWeek != 0.2 || options.LineStatus != "held" {
		t.Fatalf("fractional recurring time = %+v", options)
	}
}

func TestActionsStateWhetherTheirTimeIsAnAppointment(t *testing.T) {
	plan := PlanFrom(decodePlanFeed(t, planFeed))

	if len(plan.Actions) != 2 {
		t.Fatalf("actions = %+v", plan.Actions)
	}
	meeting, copy := plan.Actions[0], plan.Actions[1]
	if meeting.TimeMeaning != TimeAppointment || meeting.DateOnly || meeting.DueDate != "2026-12-22" {
		t.Fatalf("appointment = %+v", meeting)
	}
	// 23:30 in New York is the next day in UTC; the due day stays the schedule's own day.
	if copy.TimeMeaning != TimeDueByDay || !copy.DateOnly || copy.DueDate != "2026-12-22" {
		t.Fatalf("due-by-day action = %+v", copy)
	}
	legacy := strings.Replace(planFeed, `"timeMeaning":"appointment"`, `"timeMeaning":"unspecified"`, 1)
	if got := PlanFrom(decodePlanFeed(t, legacy)).Actions[0]; got.TimeMeaning != TimeDueByDay || !got.DateOnly {
		t.Fatalf("an unspecified time reads as due-by-day: %+v", got)
	}
}

func TestPlanSectionsNeedAnAvailablePlansSource(t *testing.T) {
	unavailable := strings.Replace(planFeed, `"availability":"available","completeness":"complete","path"`, `"availability":"unavailable","completeness":"partial","path"`, 1)
	plan := PlanFrom(decodePlanFeed(t, unavailable))
	if len(plan.Actions) != 2 || plan.Milestones != nil || plan.Reviews != nil || plan.Recurring != nil {
		t.Fatalf("an unavailable plans source contributes no rows: %+v", plan)
	}
	var older map[string]any
	if err := json.Unmarshal([]byte(planFeed), &older); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"minorVersion", "milestones", "reviews", "recurring"} {
		delete(older, key)
	}
	older["sources"] = older["sources"].([]any)[:1]
	raw, _ := json.Marshal(older)
	if plan := PlanFrom(decodePlanFeed(t, string(raw))); len(plan.Actions) != 2 || plan.Milestones != nil || plan.Recurring != nil {
		t.Fatalf("a v2.0 producer yields actions only: %+v", plan)
	}
	if plan := PlanFrom(nil); plan.Actions != nil || plan.Milestones != nil {
		t.Fatalf("no feed has no plan: %+v", plan)
	}
}

func TestScheduleRevisionReplayCoversPlanSections(t *testing.T) {
	db, err := sql.Open("sqlite", "file:portfolio-schedule-plan-replay?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	store := NewScheduleStore(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 16, 5, 0, 0, time.UTC)
	if view, err := store.Observe(ctx, []byte(planFeed), now); err != nil || view.Observation.State != "partial" {
		t.Fatalf("initial observation=%+v err=%v", view.Observation, err)
	}
	moved := strings.Replace(planFeed, `"date":"2026-12-20","timeMeaning"`, `"date":"2026-12-27","timeMeaning"`, 1)
	moved = strings.Replace(moved, `"observedAt":"2026-12-19T16:00:00Z","freshUntil"`, `"observedAt":"2026-12-19T16:01:00Z","freshUntil"`, 1)
	view, err := store.Observe(ctx, []byte(moved), now)
	if err != nil || view.Observation.State != "incompatible" || view.Plan().Reviews[1].Date != "2026-12-20" {
		t.Fatalf("a reused revision with a moved review was accepted: observation=%+v err=%v", view.Observation, err)
	}
}
