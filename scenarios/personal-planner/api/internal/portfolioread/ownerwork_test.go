package portfolioread

import (
	"encoding/json"
	"testing"
	"time"
)

// contentDeskItem is an owner-work item Planner may take in; cases break one
// rule at a time.
func contentDeskItem() map[string]any {
	return map[string]any{
		"id": "ow-1", "sourceId": "content-desk", "sourceItemId": "cd-1", "revision": 2, "sourceRevisionId": "srv-2",
		"sourceFreshness": "fresh", "sourceCompleteness": "complete", "ownerLifecycle": "open",
		"workIntent": map[string]any{"semanticType": "review", "status": "open"},
		"eventTime":  map[string]any{"value": "2026-12-20", "meaning": "wanted-by", "precision": "date", "timeZone": "UTC"},
		"ownerRoute": "http://127.0.0.1:3999/content?workIntentId=cd-1", "ownerRouteState": "available",
		"ownerMetadata": map[string]any{"completionMeaning": " The draft is approved ", "observedAt": "2026-12-18T12:00:00Z",
			"privacyClass": ApprovedOwnerPrivacyClass},
		"effort":       map[string]any{"state": "known", "minutes": 45},
		"portfolioRef": map[string]any{"line": "SEO", "milestone": "M2"},
	}
}

func ownerWorkFeed(t *testing.T, items ...map[string]any) *ScheduleEnvelope {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"contract": OwnerWorkContract, "version": OwnerWorkVersion, "availability": "available", "completeness": "complete",
		"sourceStates": []map[string]any{{"sourceId": "content-desk", "availability": "available", "completeness": "complete", "freshness": "fresh"}},
		"items":        items,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &ScheduleEnvelope{OwnerWork: raw}
}

func TestContentDeskOwnerWorkAcceptsOnlyEligibleItems(t *testing.T) {
	got := ContentDeskOwnerWork(ownerWorkFeed(t, contentDeskItem()))
	if len(got) != 1 {
		t.Fatalf("eligible item = %+v", got)
	}
	work := got[0]
	observed := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	if work.SourceItemID != "cd-1" || work.Revision != 2 || work.SourceRevisionID != "srv-2" || work.SemanticType != "review" ||
		work.WantedByDate != "2026-12-20" || work.TimeZone != "UTC" || !work.ObservedAt.Equal(observed) ||
		work.OwnerRoute != "/content?workIntentId=cd-1" || work.CompletionMeaning != "The draft is approved" ||
		work.EffortMinutes == nil || *work.EffortMinutes != 45 || work.Line != "SEO" || work.Milestone != "M2" {
		t.Fatalf("mapped item = %+v", work)
	}

	undated := contentDeskItem()
	undated["eventTime"] = map[string]any{"value": nil, "meaning": "none", "precision": "none", "timeZone": "UTC"}
	if got := ContentDeskOwnerWork(ownerWorkFeed(t, undated)); len(got) != 1 || got[0].WantedByDate != "" {
		t.Fatalf("work without a date is eligible with no wanted-by date: %+v", got)
	}

	// Planner derives the route from the work id, so Portfolio need not
	// publish one (it cannot while Content Desk's UI origin is unknown).
	for name, noRoute := range map[string]func(map[string]any){
		"empty route":       func(item map[string]any) { item["ownerRoute"] = "" },
		"absent route":      func(item map[string]any) { delete(item, "ownerRoute") },
		"route unavailable": func(item map[string]any) { item["ownerRoute"], item["ownerRouteState"] = "", "unavailable" },
	} {
		item := contentDeskItem()
		noRoute(item)
		if got := ContentDeskOwnerWork(ownerWorkFeed(t, item)); len(got) != 1 || got[0].OwnerRoute != "/content?workIntentId=cd-1" {
			t.Errorf("%s: work without a published route is eligible with Planner's route: %+v", name, got)
		}
	}

	broken := map[string]func(map[string]any){
		"another source":      func(item map[string]any) { item["sourceId"] = "seo-optimizer" },
		"stale source item":   func(item map[string]any) { item["sourceFreshness"] = "stale" },
		"partial source item": func(item map[string]any) { item["sourceCompleteness"] = "partial" },
		"closed lifecycle":    func(item map[string]any) { item["ownerLifecycle"] = "closed" },
		"done work": func(item map[string]any) {
			item["workIntent"] = map[string]any{"semanticType": "review", "status": "done"}
		},
		"unsupported kind": func(item map[string]any) {
			item["workIntent"] = map[string]any{"semanticType": "publish", "status": "open"}
		},
		"unapproved metadata":   func(item map[string]any) { item["ownerMetadata"].(map[string]any)["privacyClass"] = "private" },
		"no completion meaning": func(item map[string]any) { item["ownerMetadata"].(map[string]any)["completionMeaning"] = " " },
		"no observation time":   func(item map[string]any) { delete(item["ownerMetadata"].(map[string]any), "observedAt") },
		"fractional revision":   func(item map[string]any) { item["revision"] = 1.5 },
		"no revision":           func(item map[string]any) { item["revision"] = 0 },
		"no source revision":    func(item map[string]any) { item["sourceRevisionId"] = "" },
		"no timezone":           func(item map[string]any) { item["eventTime"].(map[string]any)["timeZone"] = nil },
		"due, not wanted-by":    func(item map[string]any) { item["eventTime"].(map[string]any)["meaning"] = "due" },
		"timed, not a date":     func(item map[string]any) { item["eventTime"].(map[string]any)["precision"] = "instant" },
		"remote route":          func(item map[string]any) { item["ownerRoute"] = "http://example.com:3999/content?workIntentId=cd-1" },
		"https route":           func(item map[string]any) { item["ownerRoute"] = "https://127.0.0.1:3999/content?workIntentId=cd-1" },
		"route without a port":  func(item map[string]any) { item["ownerRoute"] = "http://127.0.0.1/content?workIntentId=cd-1" },
		"route with credentials": func(item map[string]any) {
			item["ownerRoute"] = "http://me:pw@127.0.0.1:3999/content?workIntentId=cd-1"
		},
		"route with fragment":    func(item map[string]any) { item["ownerRoute"] = "http://127.0.0.1:3999/content?workIntentId=cd-1#x" },
		"route for another item": func(item map[string]any) { item["ownerRoute"] = "http://127.0.0.1:3999/content?workIntentId=cd-2" },
		"route with extra query": func(item map[string]any) {
			item["ownerRoute"] = "http://127.0.0.1:3999/content?workIntentId=cd-1&draft=1"
		},
		"id needing escape": func(item map[string]any) {
			item["sourceItemId"], item["ownerRoute"] = "cd 1", "http://127.0.0.1:3999/content?workIntentId=cd+1"
		},
	}
	for name, breakRule := range broken {
		item := contentDeskItem()
		breakRule(item)
		if got := ContentDeskOwnerWork(ownerWorkFeed(t, item)); len(got) != 0 {
			t.Errorf("%s: item was eligible: %+v", name, got)
		}
	}

	feed := ownerWorkFeed(t, contentDeskItem(), contentDeskItem())
	if got := ContentDeskOwnerWork(feed); len(got) != 1 {
		t.Fatalf("a repeated item is listed once: %+v", got)
	}
	var doc map[string]any
	if err := json.Unmarshal(feed.OwnerWork, &doc); err != nil {
		t.Fatal(err)
	}
	for name, breakFeed := range map[string]func(map[string]any){
		"another contract":     func(doc map[string]any) { doc["contract"] = "portfolio.other" },
		"another version":      func(doc map[string]any) { doc["version"] = 2 },
		"unavailable":          func(doc map[string]any) { doc["availability"] = "unavailable" },
		"partial":              func(doc map[string]any) { doc["completeness"] = "partial" },
		"stale Content Desk":   func(doc map[string]any) { doc["sourceStates"].([]any)[0].(map[string]any)["freshness"] = "stale" },
		"no Content Desk feed": func(doc map[string]any) { doc["sourceStates"] = []any{} },
	} {
		copied := map[string]any{}
		raw, _ := json.Marshal(doc)
		_ = json.Unmarshal(raw, &copied)
		breakFeed(copied)
		raw, _ = json.Marshal(copied)
		if got := ContentDeskOwnerWork(&ScheduleEnvelope{OwnerWork: raw}); len(got) != 0 {
			t.Errorf("%s: owner work was read: %+v", name, got)
		}
	}
	if ContentDeskOwnerWork(nil) != nil || ContentDeskOwnerWork(&ScheduleEnvelope{}) != nil {
		t.Fatal("no feed has no owner work")
	}
}

func TestContentDeskWithdrawalsRelayTombstones(t *testing.T) {
	withdrawn := contentDeskItem()
	withdrawn["revision"], withdrawn["ownerLifecycle"] = 3, "withdrawn"
	withdrawn["workIntent"] = map[string]any{"semanticType": "review", "status": "withdrawn"}
	open := contentDeskItem()
	open["sourceItemId"] = "cd-2"
	stale := contentDeskItem()
	stale["sourceItemId"], stale["ownerLifecycle"], stale["sourceFreshness"] = "cd-3", "withdrawn", "stale"
	stale["workIntent"] = map[string]any{"semanticType": "review", "status": "withdrawn"}
	got := ContentDeskWithdrawals(ownerWorkFeed(t, withdrawn, open, stale))
	if len(got) != 1 || got[0] != (ContentDeskWithdrawal{SourceItemID: "cd-1", Revision: 3, SourceRevisionID: "srv-2"}) {
		t.Fatalf("withdrawals = %+v", got)
	}
	if len(ContentDeskOwnerWork(ownerWorkFeed(t, withdrawn))) != 0 {
		t.Fatal("withdrawn work is not owner work")
	}
}
