package portfolioread

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestScheduleConsumerRetainsCompleteSnapshotAcrossPartialAndUnavailableReads(t *testing.T) {
	db, err := sql.Open("sqlite", "file:portfolio-schedule-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	store := NewScheduleStore(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	complete := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-10T13:00:00Z","availability":"available","completeness":"complete","timezone":"America/New_York","events":[{"id":"evt-before-dst","title":"Synthetic local-time edge","at":"2027-03-14T01:30:00-05:00","timeMeaning":"unspecified"},{"id":"evt-after-dst","title":"Synthetic local-time edge","at":"2027-03-14T03:30:00-04:00","timeMeaning":"unspecified"}],"roadmap":[],"sources":[],"ownerWork":{"contract":"portfolio.owner-work","version":1,"producer":"portfolio","availability":"available","revision":"ow-1","observedAt":"2026-12-10T11:00:00Z","sourceStates":[{"sourceId":"content-desk","availability":"unavailable","readiness":"trusted-reader-not-configured","completeness":"unknown","freshness":"unknown","items":[]}],"items":[{"id":"content-desk:intent-1","sourceId":"content-desk","sourceItemId":"intent-1","revision":2,"sourceRevisionId":"revision-99","sourceRevision":"17","sourceObservedAt":"2026-12-10T09:00:00Z","sourceFreshness":"fresh","sourceCompleteness":"complete","ownerLifecycle":"open","workIntent":{"semanticType":"review","status":"open"},"eventTime":{"value":"2027-03-14","meaning":"wanted-by","precision":"date","timeZone":"America/New_York"},"ownerRoute":"/content?draftId=draft-7","portfolioRef":{"line":"O15","milestone":"M3"},"provider":{"state":"not-represented-by-source"},"acceptedAllocation":{"state":"not-represented-by-source"},"outcome":{"state":"not-represented-by-source"}}]}}`
	view, err := store.Observe(ctx, []byte(complete), now)
	if err != nil || view.Observation.State != "fresh" || view.LastGood == nil || view.LastGood.Revision != "r1" {
		t.Fatalf("complete observation view=%+v err=%v", view, err)
	}
	if len(view.LastGood.OwnerWork) == 0 || !strings.Contains(string(view.LastGood.OwnerWork), `"ownerRoute":"/content?draftId=draft-7"`) || !strings.Contains(string(view.LastGood.OwnerWork), `"acceptedAllocation":{"state":"not-represented-by-source"}`) {
		t.Fatalf("ownerWork projection was not preserved in last-good snapshot: %s", view.LastGood.OwnerWork)
	}
	if view.Current == nil || len(view.Current.OwnerWork) == 0 || !strings.Contains(string(view.Current.OwnerWork), `"sourceItemId":"intent-1"`) {
		t.Fatalf("ownerWork projection was not preserved in current observation: %+v", view.Current)
	}
	aged, err := store.CurrentAt(ctx, now.Add(2*time.Hour))
	if err != nil || aged.Observation.State != "stale" || aged.LastGood == nil || aged.LastGood.Revision != "r1" || aged.LastGoodFreshness != "stale" ||
		aged.Current == nil || aged.Current.Revision != "r1" || !aged.Observation.CheckedAt.Equal(view.Observation.CheckedAt) {
		t.Fatalf("cached schedule did not age to stale without a source refresh: initial=%+v aged=%+v err=%v", view.Observation, aged, err)
	}
	assertSourceTimesPreserved := func(stage string, events []json.RawMessage, ownerWork []byte) {
		t.Helper()
		if len(events) != 2 || !strings.Contains(string(events[0]), `"at":"2027-03-14T01:30:00-05:00"`) || !strings.Contains(string(events[1]), `"at":"2027-03-14T03:30:00-04:00"`) {
			t.Fatalf("%s normalized or lost source timed values: %s", stage, events)
		}
		if !strings.Contains(string(ownerWork), `"value":"2027-03-14","meaning":"wanted-by","precision":"date","timeZone":"America/New_York"`) {
			t.Fatalf("%s changed the source date-only value or its timezone: %s", stage, ownerWork)
		}
	}
	assertSourceTimesPreserved("initial read", view.LastGood.Events, view.LastGood.OwnerWork)
	partial := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"r2","observedAt":"2026-12-10T11:30:00Z","freshUntil":"2026-12-10T13:30:00Z","availability":"available","completeness":"partial","timezone":"America/New_York","events":[],"roadmap":[],"sources":[],"rejections":[{"id":"bad-record-1","sourceId":"portfolio.operator-schedule","field":"line-or-milestone","status":"rejected","reason":"invalid-plan-reference"}]}`
	view, err = store.Observe(ctx, []byte(partial), now)
	if err != nil || view.Observation.State != "partial" || view.LastGood == nil || view.LastGood.Revision != "r1" || len(view.LastGood.Events) != 2 || view.Current == nil || view.Current.Revision != "r2" || len(view.Current.Rejections) != 1 || view.Current.Rejections[0].ID == nil || *view.Current.Rejections[0].ID != "bad-record-1" {
		t.Fatalf("partial read erased last-good view=%+v err=%v", view, err)
	}
	assertSourceTimesPreserved("partial source", view.LastGood.Events, view.LastGood.OwnerWork)
	outOfOrder := strings.Replace(partial, `"revision":"r2"`, `"revision":"r3"`, 1)
	outOfOrder = strings.Replace(outOfOrder, `2026-12-10T11:30:00Z`, `2026-12-10T11:15:00Z`, 1)
	view, err = store.Observe(ctx, []byte(outOfOrder), now)
	if err != nil || view.Observation.State != "incompatible" || view.LastGood == nil || view.LastGood.Revision != "r1" || view.Current == nil || view.Current.Revision != "r2" {
		t.Fatalf("out-of-order observation overwrote saved schedule view=%+v err=%v", view, err)
	}
	view, err = store.MarkUnavailable(ctx, now.Add(time.Minute), "synthetic source outage")
	if err != nil || view.Observation.State != "unavailable" || view.LastGood == nil || view.LastGood.Revision != "r1" {
		t.Fatalf("unavailable read erased last-good view=%+v err=%v", view, err)
	}
	assertSourceTimesPreserved("unavailable source", view.LastGood.Events, view.LastGood.OwnerWork)
}

func TestScheduleExposesPartialBeforeAnyCompleteSnapshot(t *testing.T) {
	db, err := sql.Open("sqlite", "file:portfolio-schedule-partial-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	store := NewScheduleStore(db)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	partial := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"partial-r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-10T13:00:00Z","availability":"available","completeness":"partial","timezone":"America/New_York","events":[{"id":"partial-evt","title":"Visible partial work"}],"roadmap":[],"sources":[]}`
	view, err := store.Observe(context.Background(), []byte(partial), now)
	if err != nil || view.LastGood != nil || view.Current == nil || view.Current.Revision != "partial-r1" || view.Observation.State != "partial" {
		t.Fatalf("partial-only view=%+v err=%v", view, err)
	}
}

func TestSchedulePreservesOnlySafeRejectionDiagnostics(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	base := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"reject-r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-10T13:00:00Z","availability":"available","completeness":"partial","timezone":"UTC","events":[],"roadmap":[],"sources":[],"rejections":[{"id":"invalid-draft-7","sourceId":"portfolio.operator-schedule","field":"draft","status":"rejected","reason":"invalid-draft-path"}]}`
	feed, observation, err := DecodeSchedule([]byte(base), now)
	if err != nil || observation.State != "partial" || len(feed.Rejections) != 1 || feed.Rejections[0].ID == nil || *feed.Rejections[0].ID != "invalid-draft-7" {
		t.Fatalf("safe rejection was not preserved: feed=%+v observation=%+v err=%v", feed, observation, err)
	}
	contradictory := strings.Replace(base, `"completeness":"partial"`, `"completeness":"complete"`, 1)
	if _, _, err := DecodeSchedule([]byte(contradictory), now); err == nil || err.Error() != "Portfolio schedule rejection diagnostics are inconsistent" || strings.Contains(err.Error(), "invalid-draft-7") {
		t.Fatalf("complete envelope with rejected records was not rejected generically: err=%v", err)
	}
	unsafe := []string{
		strings.Replace(base, `"field":"draft"`, `"field":"/private/secret/path"`, 1),
		strings.Replace(base, `"reason":"invalid-draft-path"`, `"reason":"/private/secret/path"`, 1),
		strings.Replace(base, `"sourceId":"portfolio.operator-schedule"`, `"sourceId":"secret-owner"`, 1),
		strings.Replace(base, `"status":"rejected"`, `"status":"accepted"`, 1),
		strings.Replace(base, `"id":"invalid-draft-7"`, `"id":"../private/path"`, 1),
		strings.Replace(base, `"id":"invalid-draft-7"`, `"id":"invalid-draft-7","unsafe":"/private/path"`, 1),
		strings.Replace(base, `"rejections":[{`, `"rejections":null,"unused":[{`, 1),
	}
	for _, input := range unsafe {
		_, _, err := DecodeSchedule([]byte(input), now)
		if err == nil || strings.Contains(err.Error(), "/private") || strings.Contains(err.Error(), "secret-owner") {
			t.Fatalf("unsafe rejection was not rejected safely: err=%v input=%s", err, input)
		}
	}
}

func TestScheduleRevisionReplayCoversSourceMetadataButNotObservationTimes(t *testing.T) {
	db, err := sql.Open("sqlite", "file:portfolio-schedule-replay-boundary?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	store := NewScheduleStore(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"same-r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-11T11:00:00Z","availability":"available","completeness":"complete","timezone":"UTC","events":[{"id":"evt-1","title":"Synthetic event"}],"roadmap":[],"sources":[{"id":"portfolio.operator-schedule","revision":"source-r1","observedAt":"2026-12-10T11:00:00Z","availability":"available","completeness":"complete"}]}`
	view, err := store.Observe(ctx, []byte(first), now)
	if err != nil || view.Observation.State != "fresh" {
		t.Fatalf("initial schedule observation=%+v err=%v", view.Observation, err)
	}

	refreshed := strings.ReplaceAll(first, "2026-12-10T11:00:00Z", "2026-12-10T11:30:00Z")
	refreshed = strings.Replace(refreshed, "2026-12-11T11:00:00Z", "2026-12-11T11:30:00Z", 1)
	view, err = store.Observe(ctx, []byte(refreshed), now)
	if err != nil || view.Observation.State != "fresh" || view.Current == nil || view.Current.Revision != "same-r1" {
		t.Fatalf("timestamp-only replay should be accepted: observation=%+v current=%+v err=%v", view.Observation, view.Current, err)
	}

	changedSource := strings.Replace(refreshed, `"revision":"source-r1"`, `"revision":"source-r2"`, 1)
	changedSource = strings.Replace(changedSource, "2026-12-10T11:30:00Z", "2026-12-10T11:45:00Z", 1)
	view, err = store.Observe(ctx, []byte(changedSource), now)
	if err != nil || view.Observation.State != "incompatible" || view.Current == nil || view.Current.Sources[0].Revision != "source-r1" {
		t.Fatalf("same outer revision with changed source metadata was not rejected: observation=%+v current=%+v err=%v", view.Observation, view.Current, err)
	}
	changedEvent := strings.Replace(refreshed, `"title":"Synthetic event"`, `"title":"Changed event"`, 1)
	changedEvent = strings.Replace(changedEvent, "2026-12-10T11:30:00Z", "2026-12-10T11:50:00Z", 1)
	view, err = store.Observe(ctx, []byte(changedEvent), now)
	if err != nil || view.Observation.State != "incompatible" || view.Current == nil || !strings.Contains(string(view.Current.Events[0]), `"title":"Synthetic event"`) {
		t.Fatalf("same outer revision with changed event content was not rejected: observation=%+v current=%+v err=%v", view.Observation, view.Current, err)
	}
	withRejection := strings.Replace(refreshed, `"sources":[{`, `"rejections":[{"id":null,"sourceId":"portfolio.operator-schedule","field":"event","status":"rejected","reason":"invalid-event"}],"sources":[{`, 1)
	withRejection = strings.Replace(withRejection, "2026-12-10T11:30:00Z", "2026-12-10T11:55:00Z", 1)
	view, err = store.Observe(ctx, []byte(withRejection), now)
	if err != nil || view.Observation.State != "incompatible" || view.Current == nil || len(view.Current.Rejections) != 0 {
		t.Fatalf("same outer revision with changed rejection diagnostics was not rejected: observation=%+v current=%+v err=%v", view.Observation, view.Current, err)
	}
}

func TestOwnerWorkRevisionReplayAllowsOnlyObservationTimesToAdvance(t *testing.T) {
	db, err := sql.Open("sqlite", "file:portfolio-owner-work-replay-boundary?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	store := NewScheduleStore(db)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"schedule-r1","observedAt":"2026-12-10T11:00:00Z","freshUntil":"2026-12-11T11:00:00Z","availability":"available","completeness":"complete","timezone":"UTC","events":[],"roadmap":[],"sources":[],"ownerWork":{"contract":"portfolio.owner-work","version":1,"producer":"portfolio","availability":"available","revision":"owner-r1","observedAt":"2026-12-10T11:00:00Z","sourceStates":[{"sourceId":"content-desk","availability":"available","completeness":"complete","freshness":"fresh","observedAt":"2026-12-10T10:00:00Z","items":[]}],"items":[{"id":"content-desk:item-1","sourceId":"content-desk","sourceItemId":"item-1","revision":1,"sourceObservedAt":"2026-12-10T10:00:00Z","ownerLifecycle":"open"}]}}`
	view, err := store.Observe(ctx, []byte(first), now)
	if err != nil || view.Observation.State != "fresh" {
		t.Fatalf("initial owner-work observation=%+v err=%v", view.Observation, err)
	}

	refreshed := strings.ReplaceAll(first, "2026-12-10T11:00:00Z", "2026-12-10T11:30:00Z")
	refreshed = strings.ReplaceAll(refreshed, "2026-12-10T10:00:00Z", "2026-12-10T10:30:00Z")
	view, err = store.Observe(ctx, []byte(refreshed), now)
	if err != nil || view.Observation.State != "fresh" {
		t.Fatalf("observation-time-only owner-work replay should be accepted: observation=%+v err=%v", view.Observation, err)
	}

	changedWork := strings.Replace(refreshed, `"ownerLifecycle":"open"`, `"ownerLifecycle":"done"`, 1)
	changedWork = strings.Replace(changedWork, "2026-12-10T11:30:00Z", "2026-12-10T11:45:00Z", 1)
	view, err = store.Observe(ctx, []byte(changedWork), now)
	if err != nil || view.Observation.State != "incompatible" || view.Current == nil || !strings.Contains(string(view.Current.OwnerWork), `"ownerLifecycle":"open"`) {
		t.Fatalf("same owner-work revision with changed stable content was not rejected: observation=%+v current=%+v err=%v", view.Observation, view.Current, err)
	}
}

func TestScheduleV1IsPreservedAsLegacyAndV2FreshnessAges(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	legacy := `{"version":1,"timezone":"UTC","events":[],"roadmap":[]}`
	_, observation, err := DecodeSchedule([]byte(legacy), now)
	if err != nil || observation.State != "legacy" || observation.Freshness != "unknown" {
		t.Fatalf("legacy observation=%+v err=%v", observation, err)
	}
	stale := `{"contract":"portfolio.schedule","producer":"portfolio","version":2,"revision":"r1","observedAt":"2026-12-10T09:00:00Z","freshUntil":"2026-12-10T10:00:00Z","availability":"available","completeness":"complete","timezone":"UTC","events":[],"roadmap":[],"sources":[]}`
	_, observation, err = DecodeSchedule([]byte(stale), now)
	if err != nil || observation.State != "stale" || observation.Freshness != "stale" {
		t.Fatalf("stale observation=%+v err=%v", observation, err)
	}
	unsupported := strings.Replace(stale, `"version":2`, `"version":3`, 1)
	if _, _, err := DecodeSchedule([]byte(unsupported), now); err == nil || !strings.Contains(err.Error(), "version 3 is unsupported") {
		t.Fatalf("unsupported current-contract version was not rejected: err=%v", err)
	}
}
