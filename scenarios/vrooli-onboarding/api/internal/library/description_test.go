package library

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

type availableDesktop struct{ appinstall.Runtime }

func (availableDesktop) Refusal(context.Context, string) (string, error) { return "", nil }

func TestOnlyInspectedDesktopOffersReachApproval(t *testing.T) {
	var calls atomic.Int32
	app := &libraryv1.App{Id: "story", Origin: libraryv1.Origin_ORIGIN_SITE}
	offer := appinstall.App{OfferDigest: "one", Offered: &appinstall.Release{ID: "v1"}, Price: appinstall.PriceIncluded}
	now := &look{offers: map[string]appinstall.App{app.Id: offer}, site: appinstall.SiteStatus{Sequence: 12, Fresh: true, Reachable: true}}
	l := New(Config{Control: &world{}, Desktop: availableDesktop{}, Describe: func(ctx context.Context, id, digest string, seq uint64) ([]byte, error) {
		calls.Add(1)
		if id != app.Id || seq != 12 || digest != "one" {
			return nil, errors.New("offer changed")
		}
		return []byte(`{"service":{"displayName":"Story"},"components":{"ui":{}}}`), nil
	}})
	first := l.desktopEligibility(t.Context(), now, app, offer)
	if first.State != libraryv1.Availability_AVAILABILITY_NEEDS_CHECK || Reviewable(first) || calls.Load() != 0 {
		t.Fatal(first)
	}
	app.Eligibility = first
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item := l.inspected(t.Context(), now, app)
			if item.Eligibility.State != libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL || !item.Eligibility.NativeVerified || !item.HasScreen ||
				supportsMode(item, libraryv1.Mode_MODE_ALWAYS_ON) || !supportsMode(item, libraryv1.Mode_MODE_WHEN_NEEDED) || canRestart(item) {
				t.Errorf("bad actions: %v", item)
			}
		}()
	}
	wg.Wait()
	if app.HasScreen || offer.Offered.Qualified || calls.Load() != 1 {
		t.Fatal("inspection modified inventory or repeated metadata reads", app, offer, calls.Load())
	}
	for _, c := range []struct {
		sequence    uint64
		fingerprint string
	}{{13, "one"}, {12, "two"}, {12, "two"}} {
		now.site.Sequence = c.sequence
		offer.OfferDigest = c.fingerprint
		now.offers[app.Id] = offer
		if item := l.inspected(t.Context(), now, app); Reviewable(item.Eligibility) || item.Eligibility.NativeVerified {
			t.Fatalf("stale metadata after %v", c)
		}
	}
	if calls.Load() != 4 {
		t.Fatal("failed checks must be retryable", calls.Load())
	}
}

func TestUnavailableDesktopEditionNeverPromisesAReview(t *testing.T) {
	app := &libraryv1.App{Id: "local", Origin: libraryv1.Origin_ORIGIN_SITE}
	offer := appinstall.App{OfferDigest: "v", Offered: &appinstall.Release{}, Price: appinstall.PriceIncluded}
	l := New(Config{Control: &world{}, Desktop: availableDesktop{}})
	for _, tc := range []struct {
		status appinstall.SiteStatus
		want   libraryv1.Availability
	}{
		{appinstall.SiteStatus{}, libraryv1.Availability_AVAILABILITY_UNVERIFIED},
		{appinstall.SiteStatus{Fresh: true}, libraryv1.Availability_AVAILABILITY_OFFLINE},
		{appinstall.SiteStatus{Fresh: true, Reachable: true}, libraryv1.Availability_AVAILABILITY_UNVERIFIED},
	} {
		if got := l.desktopEligibility(t.Context(), &look{site: tc.status}, app, offer); got.State != tc.want || Reviewable(got) || got.Reason == "" {
			t.Error(got)
		}
	}
}

func TestFailedRefreshCannotReuseAReachableStatusToOfferABlockedDownload(t *testing.T) {
	w := newWorld(t)
	w.library.Files.Bundled = true
	w.library.Desktop = availableDesktop{}
	w.library.AskSite = func(context.Context) error { return errors.New("storage failure") }
	w.library.Describe = func(context.Context, string, string, uint64) ([]byte, error) {
		t.Error("unavailable download was inspected")
		return nil, errors.New("unreachable")
	}
	w.offers.Site = appinstall.SiteStatus{Sequence: 10, Reachable: true, Fresh: true, CanRefresh: true}
	w.offer("writer", "Publisher", "", "", 100)
	w.offers.Apps[0].OfferDigest = "demo"
	w.offers.Apps[0].Price = appinstall.PriceIncluded
	list, err := w.library.Apps(t.Context(), &libraryv1.ListAppsRequest{Refresh: true})
	if err != nil || list.Site.Reachable || list.Site.RefusedReason == "" || len(list.Apps) != 1 || list.Apps[0].GetEligibility().GetState() != libraryv1.Availability_AVAILABILITY_UNVERIFIED {
		t.Fatal(list, err)
	}
	now, err := w.library.look(t.Context())
	if err != nil || now.site.Reachable || now.site.RefusedReason != list.Site.RefusedReason {
		t.Fatal("plan and app list see different site facts", err)
	}
}

func TestRemovedAppKeepsCurrentDataSeparateFromCopiesAndPermissions(t *testing.T) {
	w := newWorld(t)
	w.library.Files.Bundled = true
	w.offers.RetainedBytes = map[string]uint64{"gone": 0, "example": 441}
	w.offers.KeptData = map[string][]appinstall.DataCopy{"example": {{ID: "one", Bytes: 63}}}
	list, err := w.library.Apps(t.Context(), &libraryv1.ListAppsRequest{})
	if err != nil || len(list.KeptApps) != 2 {
		t.Fatal(err, list)
	}
	first, second := list.KeptApps[0], list.KeptApps[1]
	if first.Id != "example" || first.GetRetainedBytes() != 441 || first.Bytes != 63 || first.Copies != 1 ||
		second.Id != "gone" || second.RetainedBytes == nil || second.Copies != 0 {
		t.Error(first, second)
	}
	detail, err := w.library.App(t.Context(), "example")
	if err != nil || detail.Detail.GetRetainedBytes() != 441 || len(detail.Detail.KeptData) != 1 ||
		Reviewable(detail.Detail.App.Eligibility) || detail.Detail.App.GetEligibility().GetState() != libraryv1.Availability_AVAILABILITY_UNAVAILABLE {
		t.Fatal(err, detail)
	}
	w.library.Forget()
	w.offers.RetainedBytes = map[string]uint64{"gone": 0}
	next, err := w.library.Apps(t.Context(), &libraryv1.ListAppsRequest{})
	if err != nil || next.Revision == list.Revision || next.KeptApps[0].RetainedBytes != nil {
		t.Fatal(err, next)
	}
}

func TestAppSummaryDoesNotRepeatTheProductName(t *testing.T) {
	record, err := parseApp([]byte(`{"service":{"displayName":"Notebook","description":"Notebook — save your thoughts."}}`))
	if err != nil || record.line != "Save your thoughts" {
		t.Fatal(err, record.line)
	}
}

func TestDesktopInspectionIsAboutTheWholeSignedList(t *testing.T) {
	w := newWorld(t)
	w.library.Files.Bundled = true
	w.offers.Site = appinstall.SiteStatus{Sequence: 12, Included: true, Fresh: true}
	w.offer("notes", "Publisher", "", "", 200)
	w.offer("files", "Publisher", "", "", 300)
	for i := range w.offers.Apps {
		w.offers.Apps[i].Offered.Included = true
		w.offers.Apps[i].Price = appinstall.PriceIncluded
	}
	page := func(want bool) {
		t.Helper()
		w.library.Forget()
		list, err := w.library.Apps(t.Context(), &libraryv1.ListAppsRequest{Query: "notes"})
		if err != nil || list.Site.ViewOnly != want || len(list.Apps) != 1 || Reviewable(list.Apps[0].Eligibility) {
			t.Error(list, err)
		}
	}
	page(true)
	w.offers.Apps[1].Offered.Qualified = true
	page(false)
	if got := startupReason("windows", false); got != "This installer has no verified Windows version of this app. It cannot download a replacement." {
		t.Fatal(got)
	}
	if got := startupReason("windows", true); got == startupReason("windows", false) {
		t.Fatal("unavailable retry channel")
	}
}

func TestWithdrawnOfferClosesAnOpenReviewWithoutInventingAnInstallation(t *testing.T) {
	w := newWorld(t)
	w.library.Files.Bundled = true
	w.offers.Site = appinstall.SiteStatus{Sequence: 2, Fresh: true}
	w.offers.Withdrawn = []string{"notes"}
	list, err := w.library.Apps(t.Context(), &libraryv1.ListAppsRequest{})
	if err != nil || list.Total != 0 || len(list.Apps) != 0 || len(list.KeptApps) != 0 {
		t.Fatal(list, err)
	}
	detail, err := w.library.App(t.Context(), "notes")
	app := detail.GetDetail().GetApp()
	if err != nil || app.GetEligibility().GetReason() != withdrawnOffer || Reviewable(app.GetEligibility()) || isSetUp(app) {
		t.Fatal(detail, err)
	}
	if _, err := w.library.App(t.Context(), "unknown"); !errors.Is(err, ErrNotFound) {
		t.Fatal("an unknown app is distinct from a withdrawn one", err)
	}
	plan := w.plan(planner(w), addApp("notes"))
	if len(plan.Blockers) != 1 || plan.Blockers[0] != withdrawnOffer || len(plan.Steps) != 0 {
		t.Fatalf("delisted plan %+v", plan)
	}
	w.offers.RetainedBytes = map[string]uint64{"notes": 7}
	w.library.Forget()
	detail, err = w.library.App(t.Context(), "notes")
	if err != nil || detail.GetDetail().GetRetainedBytes() != 7 || detail.GetDetail().GetApp().GetEligibility().GetReason() != withdrawnOffer+" Your saved data stays on this computer." {
		t.Fatal(detail, err)
	}
}

func TestForeignInstallationGuidanceReplacesRepairAdvice(t *testing.T) {
	w := newWorld(t)
	w.library.Files.Bundled = true
	w.library.Desktop = availableDesktop{}
	w.app("nooch", false, nil, nil)
	w.added("nooch", "1-old")
	contract, err := repocontract.LoadDefault(w.root)
	if err != nil {
		t.Fatal(err)
	}
	w.library.Files.Contract = contract
	w.runs("nooch", operatorstate.ModeWhenNeeded, controlplane.StateStopped)
	w.offers.Unreadable = map[string]string{"nooch": `its description is not signed with this Vrooli's key: /secret/hash`}
	w.offers.Verification = map[string]appinstall.Verification{"nooch": appinstall.VerificationOtherInstallation}

	now := w.look()
	app := now.byID["nooch"]
	if app == nil || app.Origin != libraryv1.Origin_ORIGIN_PACKAGE {
		t.Fatalf("foreign app = %v", app)
	}
	eligibility := app.Eligibility
	if Reviewable(eligibility) || eligibility.GetState() != libraryv1.Availability_AVAILABILITY_UNAVAILABLE {
		t.Fatalf("foreign eligibility = %v", eligibility)
	}
	for _, forbidden := range []string{"Repair", "repair", "reset", "reinstall", "secret", "/secret", "hash", "key"} {
		if strings.Contains(eligibility.GetReason(), forbidden) {
			t.Fatalf("eligibility leaked or misled with %q: %q", forbidden, eligibility.GetReason())
		}
	}
	for _, required := range []string{"original Vrooli version and account", "open or back up your saved work", "different Vrooli installation or account"} {
		if !strings.Contains(eligibility.GetReason(), required) {
			t.Fatalf("eligibility reason missing %q: %q", required, eligibility.GetReason())
		}
	}
	if len(now.attention) != 1 {
		t.Fatalf("attention = %v", now.attention)
	}
	item := now.attention[0]
	if len(item.Actions) != 0 || strings.Contains(item.Detail, "Close the app window") || !strings.Contains(item.Detail, "original Vrooli version and account") {
		t.Fatalf("unsafe foreign attention = %v", item)
	}
	list, err := w.library.Apps(t.Context(), &libraryv1.ListAppsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Unreadable) != 1 || strings.Contains(list.Unreadable[0].Reason, "secret") || !strings.Contains(list.Unreadable[0].Reason, "original Vrooli version and account") {
		t.Fatalf("unreadable API reason = %v", list.Unreadable)
	}
	detail, err := w.library.App(t.Context(), "nooch")
	if err != nil {
		t.Fatal(err)
	}
	if Reviewable(detail.Detail.App.Eligibility) || strings.Contains(detail.Detail.App.Eligibility.Reason, "secret") {
		t.Fatalf("app API eligibility = %v", detail.Detail.App.Eligibility)
	}
	if _, err := w.library.Open(t.Context(), "nooch"); err == nil || strings.Contains(err.Error(), "repair") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("open refusal = %v", err)
	}
}

func TestChangedFilesKeepDistinctRepairAdvice(t *testing.T) {
	w := newWorld(t)
	w.library.Files.Bundled = true
	w.library.Desktop = availableDesktop{}
	w.app("nooch", false, nil, nil)
	w.added("nooch", "1-old")
	contract, err := repocontract.LoadDefault(w.root)
	if err != nil {
		t.Fatal(err)
	}
	w.library.Files.Contract = contract
	w.offer("nooch", "Vrooli", repocontract.AppAdded, appinstall.UpdateChangedHere, 0)
	w.offers.Apps[0].Installed = &appinstall.Release{ID: "1-old", Version: "1.0.0", Publisher: "Vrooli"}
	w.offers.Apps[0].ChangedFileCount = 2
	app := w.one("nooch")
	eligibility := app.Eligibility
	if Reviewable(eligibility) || eligibility.GetState() != libraryv1.Availability_AVAILABILITY_UNVERIFIED {
		t.Fatalf("changed files eligibility = %v", eligibility)
	}
	reason := eligibility.GetReason()
	if !strings.Contains(reason, "changed on this computer") || !strings.Contains(reason, "repair") || strings.Contains(reason, "original Vrooli version and account") {
		t.Fatalf("changed files reason = %q", reason)
	}
}
