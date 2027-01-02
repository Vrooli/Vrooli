package office

import (
	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"testing"
	"time"
)

func TestDependencyRemovalShiftsAffectedDatesOnly(t *testing.T) {
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	now := time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
	s := New(nil, catalog)
	s.now = func() time.Time { return now }
	d := State{Seller: Seller{Kind: "company"}, Records: map[string]Record{"biz": {Status: "ok"}}}
	plan := func(id string) *Opening { return Estimate(d, s.papers(d), id, "hidden", "linux", true, now) }
	before := map[string]*Opening{}
	for _, shop := range catalog {
		before[shop.ID] = plan(shop.ID)
	}
	delete(d.Records, "biz")
	for _, id := range []string{"ios", "play", "win", "mac"} {
		require.Equal(t, 30, days(before[id].Date, plan(id).Date), id)
		require.Equal(t, "Business number", plan(id).Steps[0].Name)
	}
	require.Equal(t, before["website"].Date, plan("website").Date)
	require.False(t, plan("play").Play.Required)
	require.Contains(t, plan("play").Play.Reason, "Company")
	d.Records["biz"] = Record{Status: "waiting", Requested: "2026-12-22"}
	require.Equal(t, 27, days(before["ios"].Date, plan("ios").Date))
	for _, p := range s.papers(d) {
		if p.ID == "applepay" {
			require.Equal(t, "Business number", p.BlockedBy)
			require.Equal(t, "Apple membership", p.After)
		}
	}
}

func TestPerAppPlayProgressAndReset(t *testing.T) {
	now := time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
	d := State{Seller: Seller{Kind: "me"}}
	const app = "hidden-app"
	save := func(people int, since string, access bool) error {
		_, err := saveTest(&d, Edit{ID: app, Test: PlayRecord{People: people, Since: since, Access: access}}, now)
		return err
	}
	require.ErrorIs(t, save(13, "2026-12-17", true), ErrInvalid)
	require.NoError(t, save(13, "2026-12-17", false))
	test := playStatus(d, app, now)
	require.Equal(t, 9, test.Day)
	require.Equal(t, "2026-12-31", test.Ends)
	require.True(t, test.Pending)
	require.Zero(t, playStatus(d, "other", now).Day)
	require.NoError(t, save(11, "2026-12-17", false))
	require.Zero(t, playStatus(d, app, now).Day)
	require.ErrorIs(t, save(12, "2026-12-17", false), ErrInvalid)
	require.NoError(t, save(12, "2026-12-25", false))
	now = now.AddDate(0, 0, 14)
	require.True(t, playStatus(d, app, now).Pending)
	require.NoError(t, save(12, "2026-12-25", true))
	require.False(t, playStatus(d, app, now).Pending)
	d.Seller.PlayJoined = "2023-11-13"
	require.False(t, playStatus(d, app, now).Required)
	require.ErrorIs(t, save(12, "2026-12-25", true), ErrInvalid)
}

func TestDatedQuestionsReachSellerAndResolveIndividually(t *testing.T) {
	shop := ramp.Shop{ID: "ios", Questions: map[string]string{"age": "Who is it for?"}}
	draft := &ramp.Listing{Facts: map[string]ramp.ListingFact{}}
	now := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	_, notices := ChangeNotices(shop, draft, now.Add(-time.Second))
	require.Empty(t, notices)
	active, notices := ChangeNotices(shop, draft, now)
	require.Len(t, notices, 1)
	require.Len(t, notices[0].Questions, 2)
	require.Equal(t, "2027-01-12", notices[0].Due)
	require.Len(t, active.Questions, 3)
	require.Len(t, shop.Questions, 1)
	for key := range notices[0].Questions {
		draft.Facts[key] = ramp.ListingFact{Source: "operator", Value: "No"}
		break
	}
	_, notices = ChangeNotices(shop, draft, now.AddDate(0, 1, 0))
	require.Len(t, notices[0].Questions, 1)
	for key := range notices[0].Questions {
		draft.Facts[key] = ramp.ListingFact{Source: "operator", Value: "Yes"}
	}
	_, notices = ChangeNotices(shop, draft, now)
	require.Empty(t, notices)
}

func TestPaperDependenciesResolve(t *testing.T) {
	for start := range policy.Papers {
		seen := map[string]bool{}
		for id := start; id != ""; id = policy.Papers[id].After {
			require.Contains(t, policy.Papers, id, start)
			require.False(t, seen[id], "cycle from %s through %s", start, id)
			seen[id] = true
			require.Positive(t, policy.Papers[id].Days)
		}
	}
}

func TestSellerPreviewMatchesCalendar(t *testing.T) {
	plan := sellerPlanning()
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	s := New(nil, nil)
	company := State{Seller: Seller{Kind: "company"}}
	personal := State{Seller: Seller{Kind: "me", PlayJoined: plan.PlayCutoff}}
	require.False(t, playStatus(personal, "notes", now).Required)
	personal.Seller.PlayJoined = ""
	test := playStatus(personal, "notes", now)
	require.True(t, test.Required)
	require.Equal(t, plan.TestPeople, test.Minimum)
	require.Equal(t, plan.TestDays, test.Duration)
	require.False(t, playStatus(company, "notes", now).Required)
	opening := Estimate(company, s.papers(company), "ios", "notes", "ios", false, now)
	require.Equal(t, "Business number", opening.Steps[0].Name)
	require.Equal(t, plan.BusinessDays, opening.Steps[0].Days)
}

func TestSellerChangeRequiresConfirmationOnlyForLostTestProgress(t *testing.T) {
	s := New(nil, nil)
	before := Seller{Kind: "me", Name: "Robin", PlayJoined: "2025-07-01"}
	for _, change := range []Seller{{Kind: "company", Name: "Notes"}, {Kind: "me", Name: "Robin", PlayJoined: "2025-08-01"}} {
		d := State{Seller: before, Play: map[string]PlayRecord{"notes": {People: 12}, "calendar": {Access: true}}}
		contact := before
		contact.Email = "robin@example.invalid"
		_, err := s.edit(&d, Edit{Kind: "seller", Seller: contact})
		require.NoError(t, err)
		require.Len(t, d.Play, 2)
		_, err = s.edit(&d, Edit{Kind: "seller", Seller: change})
		require.ErrorIs(t, err, ErrInvalid)
		require.Equal(t, contact, d.Seller)
		require.Len(t, d.Play, 2)
		event, err := s.edit(&d, Edit{Kind: "seller", Seller: change, ConfirmPlayReset: true})
		require.NoError(t, err)
		require.Contains(t, event, "2 apps")
		require.Empty(t, d.Play)
		require.Equal(t, change, d.Seller)
	}
}

func TestPlayDatesAndEmptyAttendance(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 15, 0, 0, time.UTC)
	d := State{Seller: Seller{Kind: "me", PlayJoined: "2026-12-01"}}
	plan := func() *Opening { return Estimate(d, nil, "play", "notes", "android", false, now) }
	before := plan()
	require.Equal(t, "2026-12-01", before.Play.Earliest)
	require.Equal(t, "2026-12-26", before.Play.Today)
	_, err := saveTest(&d, Edit{ID: "notes", Test: PlayRecord{People: 0}}, now)
	require.NoError(t, err)
	require.Equal(t, before.Steps, plan().Steps)
	require.Equal(t, plan().Play.Today, plan().Play.Earliest)
	_, err = saveTest(&d, Edit{ID: "notes", Test: PlayRecord{People: 12, Since: "2026-12-25"}}, now)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = saveTest(&d, Edit{ID: "notes", Test: PlayRecord{People: 12, Since: "2026-12-26"}}, now)
	require.NoError(t, err)
	now = now.AddDate(0, 0, 13)
	require.Equal(t, 14, plan().Play.Day)
	require.Equal(t, "2026-12-26", plan().Play.Earliest)
	require.Equal(t, "2027-01-09", plan().Play.Ends)
	require.True(t, plan().Play.Pending)
}

func TestRunningCohortOverlapsPendingPaperwork(t *testing.T) {
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	d := State{Seller: Seller{Kind: "me"}, Play: map[string]PlayRecord{"notes": {People: 12, Since: "2026-12-18", Checked: date(now)}}}
	plan := func(papers ...Paper) *Opening { return Estimate(d, papers, "play", "notes", "android", true, now) }
	console := Paper{ID: "Google Play Console", Name: "Console", Shops: []string{"play"}}
	payments := Paper{ID: "googlepay", Name: "Payments", Shops: []string{"play"}}
	require.Equal(t, 20, plan().Days)
	require.Equal(t, 20, plan(console).Days)
	require.Equal(t, 21, plan(console, payments).Days)
	require.Equal(t, "2027-01-01", plan(console, payments).Play.Ends)
}

func TestPaperFollowUpDoesNotClearReleaseBlock(t *testing.T) {
	s := New(nil, nil)
	d := State{Records: map[string]Record{"biz": {Status: "waiting", Requested: "2026-12-22"}}, Seller: Seller{Kind: "company"}}
	now := time.Date(2027, 1, 20, 23, 59, 59, 0, time.UTC)
	s.now = func() time.Time { return now }
	check := func(due bool, who string, minutes int) {
		t.Helper()
		for _, p := range s.papers(d) {
			if p.ID != "biz" {
				continue
			}
			require.Equal(t, "2027-01-21", p.FollowUp)
			require.Equal(t, due, p.Due)
			parts := RequiredParts(d.Seller, []Paper{p}, "ios", "ios", false)
			require.Len(t, parts, 1)
			require.Equal(t, who, parts[0].Who)
			require.EqualValues(t, minutes, parts[0].Minutes)
			return
		}
		t.Fatal("missing business number")
	}
	check(false, "provider", 0)
	now = now.Add(time.Second)
	check(true, "you", 3)
}

func TestPaperRequestDateBelongsToOffice(t *testing.T) {
	s := New(nil, nil)
	now := time.Date(2027, 1, 20, 23, 59, 59, 0, time.UTC)
	s.now = func() time.Time { return now }
	d := State{Records: map[string]Record{}}
	save := func(status, expected string) {
		t.Helper()
		_, err := s.updatePaper(&d, Edit{ID: "site", Record: Record{Status: status, Requested: "2025-01-01"}})
		require.NoError(t, err)
		require.Equal(t, expected, d.Records["site"].Requested)
	}
	save("waiting", "2027-01-20")
	now = now.Add(time.Second)
	save("waiting", "2027-01-20")
	save("missing", "")
	save("waiting", "2027-01-21")
	save("ok", "")
}
