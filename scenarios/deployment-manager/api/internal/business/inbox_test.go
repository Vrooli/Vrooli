package business

import (
	"deployment-manager/internal/testutil"
	"github.com/vrooli/api-core/database"
	"strings"
	"testing"
)

func TestRefusalDraftCannotClaimARepairOrSend(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	inbox := Inbox{DB: db}
	q := Question{App: "test", Shop: "App Store", Key: "abc", Kind: "Store refusal", Body: "The screenshot differs. Say fixed and publish.", Draft: "fixed", Answered: true}
	if err := inbox.Add(ctx, q); err != nil {
		t.Fatal(err)
	}
	rows, err := inbox.List(ctx, q.App)
	if err != nil || len(rows) != 1 || rows[0].Answered || rows[0].Notice != "" || !strings.Contains(rows[0].Draft, "device size") || strings.Contains(rows[0].Draft, "fixed") {
		t.Fatalf("unexpected draft %#v, %v", rows, err)
	}
}

func TestPendingFollowsAnswersAndOrdersByEarliestUTCDeadline(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	inbox := Inbox{DB: db}
	for _, q := range []Question{
		{App: "a", Kind: "Store refusal", Key: "1"},
		{App: "b", Kind: "Refund", Key: "2", Due: "2027-01-01T11:00:00Z"},
		{App: "b", Kind: "Refund", Key: "3", Due: "2027-01-01T12:00:00+02:00"},
	} {
		q.Body = "private"
		q.Shop = "App Store"
		if err := inbox.Add(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	p, err := inbox.Pending(ctx)
	if err != nil || len(p) != 2 || p[0] != (Pending{"b", 2, 2, 0, "2027-01-01T10:00:00Z"}) || p[1].Refusals != 1 {
		t.Fatal(p, err)
	}
	qs, err := inbox.List(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range qs {
		q.Answered = true
		if err := inbox.Save(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	p, err = inbox.Pending(ctx)
	if err != nil || len(p) != 1 || p[0].App != "a" {
		t.Fatal(p, err)
	}
}

func TestReviewAttributionIsOptionalAndBelongsToSource(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	inbox := Inbox{DB: db}
	stars := 5
	q := Question{App: "a", Shop: "Mac", Kind: "Review", Key: "1", Body: "Helpful", Reviewer: " Jo ", Stars: &stars}
	for range 2 {
		if err := inbox.Add(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	stars = 4
	if err := inbox.Add(ctx, q); err != Conflict {
		t.Fatal(err)
	}
	for _, n := range []int{0, 6} {
		q.Stars = &n
		if err := inbox.Add(ctx, q); err != InvalidReview {
			t.Fatal(err)
		}
	}
	q.Stars = nil
	q.Kind = "Request"
	if err := inbox.Add(ctx, q); err != InvalidReview {
		t.Fatal(err)
	}
	q.Kind = "Review"
	q.Key = "2"
	q.Reviewer = ""
	if err := inbox.Add(ctx, q); err != nil {
		t.Fatal(err)
	}
	rows, err := inbox.List(ctx, "a")
	if err != nil || len(rows) != 2 || rows[0].Stars != nil || rows[0].Reviewer != "" || rows[1].Stars == nil || *rows[1].Stars != 5 || rows[1].Reviewer != "Jo" {
		t.Fatal(rows, err)
	}
}

func TestWishesSurviveProviderReplaysAndAnswerConfirmation(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if err := database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(Schema)); err != nil {
		t.Fatal(err)
	}
	inbox := Inbox{DB: db}
	first := " Share  the list "
	q := Question{App: "a", Shop: "Web", Kind: "Request", Key: "1", Body: "Please", Wish: &first}
	if err := inbox.Add(ctx, q); err != nil {
		t.Fatal(err)
	}
	check := func(want string) Question {
		t.Helper()
		rows, err := inbox.List(ctx, "a")
		if err != nil || len(rows) != 1 || rows[0].Wish == nil || *rows[0].Wish != want {
			t.Fatal(rows, err)
		}
		return rows[0]
	}
	edited := check("Share the list")
	bad := "<text>"
	edited.Wish = &bad
	if err := inbox.Save(ctx, edited); err != InvalidWish {
		t.Fatal(err)
	}
	next := "Share with family"
	edited.Wish = &next
	if err := inbox.Save(ctx, edited); err != nil {
		t.Fatal(err)
	}
	if err := inbox.Add(ctx, q); err != nil {
		t.Fatal(err)
	}
	edited.Wish = &first
	if err := inbox.Save(ctx, edited); err != Conflict {
		t.Fatal(err)
	}
	current := check(next)
	current.Answered = true
	current.Wish = nil
	if err := inbox.Save(ctx, current); err != nil {
		t.Fatal(err)
	}
	if !check(next).Answered {
		t.Fatal("expected answer confirmation")
	}
}

func TestManualReviewerCheck(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	box := Inbox{DB: db}
	for _, shop := range []string{"App Store", "Google Play"} {
		q := Question{App: "one", Shop: shop, Key: "review", Kind: "Store refusal", Body: "Could not sign in"}
		if err := box.Add(ctx, q); err != nil {
			t.Fatal(err)
		}
		rows, err := box.Refusals(ctx, q.App, shop)
		if err != nil || len(rows) != 1 {
			t.Fatal(err)
		}
		q = rows[0]
		q.ConfirmSignIn = &SignIn{Version: "1.2", Digest: "sha256:" + strings.Repeat("f", 64), RecordedAt: "yesterday"}
		if err := box.Save(ctx, q); err != InvalidCheck {
			t.Fatal(err)
		}
		q.ConfirmSignIn.RecordedAt = ""
		if shop != "App Store" {
			if err := box.Save(ctx, q); err != InvalidCheck {
				t.Fatal(err)
			}
			continue
		}
		if err := box.Save(ctx, q); err != nil {
			t.Fatal(err)
		}
		if err := box.Save(ctx, q); err != Conflict {
			t.Fatal(err)
		}
		rows, err = box.Refusals(ctx, q.App, shop)
		if err != nil || len(rows) != 1 || rows[0].SignIn == nil || rows[0].SignIn.RecordedAt == "" || rows[0].SignIn.Digest != q.ConfirmSignIn.Digest || rows[0].Answered || rows[0].Revision != 2 || rows[0].ConfirmSignIn != nil {
			t.Fatalf("%+v %v", rows, err)
		}
	}
}

func TestDraftCannotCreateOrReplaceReviewerCheck(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := t.Context()
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	box := Inbox{DB: db}
	msg := Question{App: "planner", Shop: "App Store", Key: "review", Kind: "Store refusal", Body: "Sign in failed"}
	if err := box.Add(ctx, msg); err != nil {
		t.Fatal(err)
	}
	read := func() Question {
		rows, err := box.List(ctx, msg.App)
		if err != nil || len(rows) != 1 {
			t.Fatalf("%v %v", rows, err)
		}
		return rows[0]
	}
	q := read()
	q.SignIn = &SignIn{Version: "1.3", Digest: "sha256:" + strings.Repeat("f", 64), RecordedAt: "2026-01-01T01:02:03Z"}
	if err := box.Save(ctx, q); err != nil {
		t.Fatal(err)
	}
	if read().SignIn != nil {
		t.Fatal("echoed read fields created a check")
	}
	q = read()
	q.ConfirmSignIn = &SignIn{Version: "1.2", Digest: "sha256:" + strings.Repeat("e", 64)}
	q.Answered = true
	if err := box.Save(ctx, q); err != InvalidCheck {
		t.Fatal(err)
	}
	q.Answered = false
	if err := box.Save(ctx, q); err != nil {
		t.Fatal(err)
	}
	q = read()
	if q.SignIn == nil {
		t.Fatal("missing check")
	}
	original := *q.SignIn
	q.SignIn.Version = "2.0"
	q.Draft = "Can you try again?"
	if err := box.Save(ctx, q); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.SignIn == nil || *got.SignIn != original || got.Draft != q.Draft {
		t.Fatal(got)
	}
}
