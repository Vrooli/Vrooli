package office

import (
	"database/sql"
	"deployment-manager/internal/shopper"
	"deployment-manager/internal/shops"
	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
	"testing"
	"time"
)

func TestSharedOfficeAndExpiry(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema() + shops.Schema() + shopper.Schema())
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	ctx := t.Context()
	a := New(db, catalog)
	now := time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	v, err := a.View(ctx)
	require.NoError(t, err)
	require.Len(t, v.Papers, 11)
	require.ErrorIs(t, a.Permit(ctx, "open"), ErrAsk)
	require.ErrorIs(t, a.Save(ctx, "operator", Edit{Kind: "rule", ID: "open", Value: "go"}), ErrInvalid)
	require.NoError(t, a.Save(ctx, "operator", Edit{Kind: "seller", Seller: Seller{Kind: "company", Name: "Test"}}))
	require.ErrorIs(t, a.Save(ctx, "operator", Edit{Kind: "alert", ID: "paper", Value: "any"}), ErrConflict)
	require.NoError(t, a.Save(ctx, "operator", Edit{Revision: 1, Kind: "paper", ID: "site", Record: Record{Status: "ok", Ends: "2027-01-06"}}))
	require.NoError(t, a.Save(ctx, "operator", Edit{Revision: 2, Kind: "later", ID: "price:fixture", Value: "later"}))
	require.NoError(t, a.Save(ctx, "operator", Edit{Revision: 3, Kind: "rule", ID: "pack", Value: "ask"}))
	b := New(db, catalog)
	b.now = a.now
	v, err = b.View(ctx)
	require.NoError(t, err)
	require.Equal(t, "soon", v.Papers[0].State)
	require.Equal(t, 12, v.Papers[0].Days)
	require.Len(t, v.Diary, 4)
	require.EqualValues(t, 4, v.Revision)
	require.Contains(t, v.Later, "price:fixture")
	require.ErrorIs(t, b.Permit(ctx, "pack"), ErrAsk)
	parts, err := b.Parts(ctx, "website", "linux", false)
	require.NoError(t, err)
	require.Empty(t, parts)
	parts, err = b.Parts(ctx, "website", "linux", true)
	require.NoError(t, err)
	require.Len(t, parts, 1)
	now = now.AddDate(0, 0, 12)
	parts, err = b.Parts(ctx, "website", "linux", false)
	require.NoError(t, err)
	require.Len(t, parts, 1)
	require.Contains(t, parts[0].What, "expired")
	require.ErrorIs(t, b.Save(ctx, "operator", Edit{Revision: 4, Kind: "paper", ID: "site", Record: Record{Status: "ok", Ends: "bad"}}), ErrInvalid)
	_, err = db.Exec("INSERT INTO shop_calls(call_key,app,shop,platform,channel,request,receipt,effect) VALUES('key','app','website','linux','stable','{\"action\":\"open\"}','{\"state\":\"refused\",\"at\":\"2027-01-01T00:00:00Z\"}',1)")
	require.NoError(t, err)
	v, err = b.View(ctx)
	require.NoError(t, err)
	require.Equal(t, "refusal", v.Diary[0].Category)
}

func TestReleaseRechecksCurrentListingAndPlatform(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	s := New(db, catalog)
	require.NoError(t, s.Save(ctx, "operator", Edit{Kind: "seller", Seller: Seller{Kind: "me", Name: "Test"}}))
	require.NoError(t, s.Save(ctx, "operator", Edit{Revision: 1, Kind: "paper", ID: "site", Record: Record{Status: "ok"}}))
	draft := &ramp.Listing{App: "hidden", Name: "Hidden"}
	draft.Short = "Testing"
	draft.Help = "https://example.org/help"
	draft.Privacy = "https://example.org/privacy"
	parts, err := s.ReleaseParts(ctx, "website", "linux", draft)
	require.NoError(t, err)
	require.Empty(t, parts)
	draft.Privacy = ""
	parts, err = s.ReleaseParts(ctx, "website", "linux", draft)
	require.NoError(t, err)
	require.Len(t, parts, 1)
	require.Equal(t, "Add privacy", parts[0].What)
	_, err = s.ReleaseParts(ctx, "website", "extension", draft)
	require.ErrorIs(t, err, ErrInvalid)
}

func TestReminderSurvivesBusyDiary(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema() + shops.Schema() + shopper.Schema())
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	s := New(db, catalog)
	s.now = func() time.Time { return time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC) }
	_, err = db.Exec(`
 INSERT INTO shop_calls(call_key,app,shop,platform,channel,request,receipt,effect) VALUES
 ('trial','app','website','linux','stable','{"action":"halt","profile":"dev","audience":"first_ten","version":"2"}','{"state":"halted","at":"2026-12-24T14:00:00Z"}',1),
 ('older','app','website','linux','stable','{"action":"halt","profile":"dev","audience":"first_ten","version":"2"}','{"state":"halted","at":"2026-12-23T14:00:00Z"}',1),
 ('expired','app','website','linux','stable','{"action":"open"}','{"state":"refused","at":"2026-12-12T14:00:00Z"}',1);
 WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<101)
 INSERT INTO office_diary(at,actor,event) SELECT '2026-12-25T08:00:00Z','operator','Change '||x FROM n;
 `)
	require.NoError(t, err)
	v, err := s.View(t.Context())
	require.NoError(t, err)
	require.Len(t, v.Diary, 100)
	require.Equal(t, "Change 101", v.Diary[0].Event)
	require.Len(t, v.Reminders, 1)
	require.Equal(t, "Trial stopped", v.Reminders[0].Event)
	require.Equal(t, "dev", v.Reminders[0].Profile)
	require.Equal(t, "2026-12-24T14:00:00Z", v.Reminders[0].At)
}

func TestReleaseQuestionsMatchAppStoreNoticeAcrossActivationAndDeadline(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	service := New(db, catalog)
	activation := time.Date(2026, time.November, 16, 0, 0, 0, 0, time.UTC)
	draft := &ramp.Listing{App: "example", Facts: map[string]ramp.ListingFact{}}
	check := func(now time.Time, want int) {
		t.Helper()
		service.now = func() time.Time { return now }
		parts, err := service.ReleaseParts(t.Context(), "ios", "ios", draft)
		require.NoError(t, err)
		var count int
		for _, part := range parts {
			if part.QuestionID == "apple_2027_dating" || part.QuestionID == "apple_2027_location" {
				count++
			}
		}
		require.Equal(t, want, count)
	}
	check(activation.Add(-time.Second), 0)
	check(activation, 2)
	_, notices := ChangeNotices(ramp.Shop{ID: "ios"}, nil, activation)
	require.Len(t, notices, 1)
	clear(notices[0].Questions)
	check(activation, 2)
	draft.Facts["apple_2027_dating"] = ramp.ListingFact{Source: "operator", Value: "No"}
	draft.Facts["apple_2027_location"] = ramp.ListingFact{Source: "operator", Value: "  "}
	after := time.Date(2027, time.January, 13, 0, 0, 0, 0, time.UTC)
	check(after, 1)
	draft.Facts["apple_2027_location"] = ramp.ListingFact{Source: "operator", Value: "No"}
	check(after, 0)
}

func TestDistributionSetup(t *testing.T) {
	papers := []Paper{
		{ID: "biz", Shops: []string{"play", "ios", "mac", "win"}},
		{ID: "applepay", Shops: []string{"ios"}},
		{ID: "googlepay", Shops: []string{"play"}},
		{ID: "bank", Shops: []string{"linux"}},
		{ID: "Developer ID", Shops: []string{"mac"}},
	}
	for _, tt := range []struct {
		shop, account string
		paid          bool
		business      []string
	}{
		{"ios", "Apple Developer Program", true, []string{"biz", "applepay"}},
		{"mac", "Apple Developer Program", false, []string{"biz"}},
		{"mac", "Apple Developer Program", true, []string{"biz", "applepay"}},
		{"play", "Google Play Console", false, []string{"biz"}},
		{"play", "Google Play Console", true, []string{"biz", "googlepay"}},
		{"win", "Partner Center", false, []string{"biz"}},
		{"linux", "site", true, []string{"bank"}},
	} {
		require.Equal(t, &StoreSetup{Account: tt.account, Business: tt.business}, SetupFor(papers, tt.shop, "", tt.paid))
	}
	require.Nil(t, SetupFor(papers, "website", "", false))
}
