package channelmanager

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func resultsStore(t *testing.T) Store {
	t.Helper()
	s := openCampaignStore(t, ":memory:")
	_, err := s.SaveWorkspace(t.Context(), Workspace{State: json.RawMessage(`{"s":{
 "name":"Current","accounts":[{"p":"LinkedIn"}],"posts":[
 {"id":1,"a":0,"st":"Published","campaign":"Spring Sale","link":"https://shop.example","d":"2026-01-01"},
 {"id":2,"a":0,"st":"Published","link":"https://shop.example/go"},
 {"id":3,"a":0,"st":"Scheduled","link":"https://shop.example/go"}]}}`)})
	require.NoError(t, err)
	return s
}

const saleURL = "https://SHOP.example/?utm_campaign=spring-sale&utm_source=linkedin&utm_content=1"

// [REQ:CHANMGR-P0-026] One checkout cannot be credited to two posts. Visit
// attribution survives a campaign switch and the end of the reporting week.
func TestConversionFollowsOriginalVisitAcrossReportingWindows(t *testing.T) {
	s := resultsStore(t)
	ctx := t.Context()
	now := time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)
	then := now.AddDate(0, 0, -10)
	first := ResultEvent{Kind: "visit", Ref: "spring", At: then, TaggedURL: saleURL}
	second := ResultEvent{Kind: "visit", Ref: "current", At: then, TaggedURL: "https://shop.example/go?utm_campaign=current&utm_source=linkedin&utm_content=2"}
	order := ResultEvent{Kind: "order", Ref: "checkout.1", At: now, Visit: "spring"}
	for _, event := range []ResultEvent{first, second, order} {
		added, err := s.RecordResult(ctx, event, now)
		require.NoError(t, err)
		require.True(t, added)
		added, err = s.RecordResult(ctx, event, now)
		require.NoError(t, err)
		require.False(t, added)
	}
	order.Visit = "current"
	added, err := s.RecordResult(ctx, order, now)
	require.ErrorIs(t, err, ResultConflict)
	require.False(t, added)
	report, err := s.ResultDays(ctx, now)
	require.NoError(t, err)
	require.JSONEq(t, `[{"postId":1,"day":"2026-02-10","kind":"order","count":1,"latestRef":"checkout.1","visit":"spring","at":1770717600000}]`, string(report))
}

func TestResultDaysUsesInclusiveUTCWindowAndStableReceiptOrdering(t *testing.T) {
	s := resultsStore(t)
	ctx := t.Context()
	// January 8 in Tokyo is still January 7 in the reporting zone.
	now := time.Date(2026, 1, 8, 1, 0, 0, 0, time.FixedZone("JST", 9*3600))
	midnight := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, sample := range []struct {
		ref   string
		at    time.Time
		count int64
	}{
		{"previous", midnight.Add(-time.Millisecond), 50},
		{"b", midnight, 3}, {"a", midnight, 2},
		{"cutoff", now, 1}, {"later", now.Add(time.Millisecond), 100},
	} {
		added, err := s.RecordResult(ctx, ResultEvent{Kind: "views", PostID: 1, Ref: sample.ref, At: sample.at, Count: sample.count}, now.Add(time.Hour))
		require.NoError(t, err)
		require.True(t, added)
	}
	report, err := s.ResultDays(ctx, now)
	require.NoError(t, err)
	type bucket struct {
		Day, LatestRef string
		Count          int
	}
	var rows []bucket
	require.NoError(t, json.Unmarshal(report, &rows))
	require.ElementsMatch(t, []bucket{{"2026-01-01", "b", 5}, {"2026-01-07", "cutoff", 1}}, rows)
}

func TestRejectedEvidenceDoesNotReserveReceiptOrPolluteReport(t *testing.T) {
	s := resultsStore(t)
	now := time.Date(2026, 2, 10, 10, 0, 0, 0, time.UTC)
	valid := ResultEvent{Kind: "visit", Ref: "first", At: now, TaggedURL: saleURL}
	cases := map[string]ResultEvent{
		"email in receipt":      {Kind: "views", Ref: "person@example.org", At: now, PostID: 1, Count: 4},
		"future":                {Kind: "views", At: now.Add(time.Hour), PostID: 1, Count: 1},
		"unknown metric":        {Kind: "like", At: now},
		"no observed increment": {Kind: "views", PostID: 1, At: now},
		"before publication":    {Kind: "views", PostID: 1, Count: 2, At: time.Date(2025, 12, 31, 9, 59, 59, 0, time.UTC)},
		"scheduled":             {Kind: "views", PostID: 3, Count: 1, At: now},
		"direct attribution":    {Kind: "order", PostID: 1, Visit: "first", At: now},
		"unknown visit":         {Kind: "signup", Visit: "missing", At: now},
	}
	for name, badURL := range map[string]string{
		"credentialed":       strings.Replace(saleURL, "//", "//user@", 1),
		"ambiguous":          saleURL + "&utm_source=linkedin",
		"missing post":       saleURL + "0",
		"noncanonical":       strings.Replace(saleURL, "content=1", "content=01", 1),
		"different campaign": strings.Replace(saleURL, "spring-sale", "current", 1),
		"different path":     strings.Replace(saleURL, "/?", "/go?", 1),
	} {
		event := valid
		event.TaggedURL = badURL
		cases[name] = event
	}
	for name, event := range cases {
		t.Run(name, func(t *testing.T) {
			if event.Ref == "" {
				event.Ref = valid.Ref
			}
			added, err := s.RecordResult(t.Context(), event, now)
			var invalid ResultError
			require.ErrorAs(t, err, &invalid)
			require.NotEmpty(t, invalid.Error())
			require.False(t, added)
		})
	}
	report, err := s.ResultDays(t.Context(), now)
	require.NoError(t, err)
	require.JSONEq(t, "[]", string(report))
	added, err := s.RecordResult(t.Context(), valid, now)
	require.NoError(t, err)
	require.True(t, added)
}
