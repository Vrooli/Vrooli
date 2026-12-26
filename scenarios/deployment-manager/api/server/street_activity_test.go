package server

import (
	"context"
	"crypto/sha256"
	"deployment-manager/deployments"
	"deployment-manager/internal/business"
	"deployment-manager/internal/shopper"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	businesshandler "deployment-manager/handlers/business"
	shophandler "deployment-manager/handlers/shops"
	"deployment-manager/profiles"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// This adapter has no transport. Activity recordings exercise the real
// permission, request, ledger and reload paths without reaching a storefront.
type recordedDestination string

const streetDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func (d recordedDestination) Call(_ context.Context, q ramp.ShopRequest) (string, string, error) {
	if (q.Key == "nooch-trial" || q.Key == "aquila-trial") && q.Action == "open" {
		return "waiting", "Trial started", nil
	}
	if q.Action == "observe" {
		return string(d), "Recorded destination observation", nil
	}
	if q.Action == "withdraw" && q.Shop == "website" && q.App == "web-console" && q.ApprovalID == "aquila-release" && q.Profile == "aquila" && q.Digest == streetDigest && q.Version == "1.2.0" && q.Channel == "stable" && q.Platform == "linux" {
		return "closed", "The website has withdrawn this version.", nil
	}
	return "", "", fmt.Errorf("unexpected action %s", q.Action)
}

func (d recordedDestination) Project(_ context.Context, v *shophandler.View, app, platform, channel string) error {
	// The candidate is private and the previous trial remains stopped.
	if app == "nutrition-planner" && v.Profile == "nooch" && v.ID == "website" && platform == "linux" && channel == "stable" {
		v.Version, v.Digest, v.ApprovalID, v.State = "1.5.0", "sha256:"+strings.Repeat("a", 64), "nooch-repair", "ready"
		v.Actions = []string{"open"}
	}
	if app == "web-console" && v.State == "open" && v.Profile == "aquila" && platform == "linux" && channel == "stable" {
		v.ReleaseID = "aquila-release"
		v.Actions = []string{"withdraw"}
	}
	return nil
}

// Project the real profile and receipt, but never call an external store.
type recordedChrome struct{ shophandler.Destination }

func (recordedChrome) Call(context.Context, ramp.ShopRequest) (string, string, error) {
	return "", "", fmt.Errorf("store calls disabled in browser recordings")
}

func seedStreetActivity(t *testing.T, repo *profiles.SQLRepository, api *shophandler.Handler, sales *businesshandler.Handler) {
	t.Helper()
	five, two := 5, 2
	share := "Share a dashboard with teammates"
	for _, q := range []business.Question{
		{App: "web-console", Shop: "Mac", Key: "work", Kind: "Review", Reviewer: "Teo", Stars: &five, Body: "Finally one place for all of it. I closed six windows."},
		{App: "web-console", Shop: "Your website", Key: "share", Kind: "Review", Reviewer: "Dana", Wish: &share, Stars: &two, Body: "I can see the dashboard, but my teammate can’t open the same view."},
		{App: "nutrition-planner", Shop: "App Store", Key: "review", Kind: "Store refusal", Body: "We couldn’t sign in with the reviewer account on the submitted build."},
		{App: "nutrition-planner", Shop: "Your website", Key: "return", Kind: "Refund", Body: "I bought the yearly plan twice. Can you return the second payment?", Due: time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)},
	} {
		if err := sales.Inbox.Add(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	chrome := recordedChrome{shophandler.Destination{Profiles: repo}}
	api.Adapters = map[string]ramp.ShopAdapter{"website": recordedDestination("open"), "chrome": chrome}
	settings := map[string]any{"shops": map[string]any{"chrome": map[string]string{
		"version": "1.2.0", "sha256": streetDigest[len("sha256:"):], "publisher_id": "seller", "build_id": "build", "item_id": "abcdefghijklmnopabcdefghijklmnop",
	}}}
	for _, p := range []profiles.Profile{
		{ID: "aquila", Settings: settings, Name: "Aquila", Scenario: "web-console", Tiers: []int{2}},
		{ID: "nooch", Name: "Nooch", Scenario: "nutrition-planner", Tiers: []int{2}},
	} {
		if _, err := repo.Create(t.Context(), &p); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("NASHIRA_BROWSER_CAPTURES") == "1" {
		seedAppFrames(t, api)
	}
	for _, shop := range api.Catalog {
		app, profile, state := "web-console", "aquila", "open"
		platform := "linux"
		if len(shop.Accepts) == 1 {
			platform = shop.Accepts[0]
		}
		switch shop.ID {
		case "ios":
			// A rejected submission is stuck. A refused command leaves the previous shop state intact.
			app, profile, state = "nutrition-planner", "nooch", "stuck"
		case "chrome":
			state = "listed"
		case "vrooli":
			app, profile, state = "nutrition-planner", "nooch", "listed"
		case "play":
			app, profile = "nutrition-planner", "nooch"
		case "dir":
			state = "working"
		case "mac":
			state = "stuck"
		}
		q := ramp.ShopRequest{Key: "activity-" + shop.ID, Shop: shop.ID, App: app, Profile: profile, Platform: platform, Channel: "stable", Action: "observe", Version: "1.2.0", Digest: streetDigest}
		if shop.ID == "linux" && os.Getenv("NASHIRA_BROWSER_CAPTURES") == "1" {
			q.Digest, q.Version = aquilaDownload, "0.0.1"
		}
		if shop.ID == "chrome" {
			view := shophandler.View{Shop: shop, Profile: profile}
			if err := chrome.Project(t.Context(), &view, app, platform, "stable"); err != nil || view.ApprovalID == "" {
				t.Fatalf("Chrome profile: %v", err)
			}
			q.ApprovalID, q.Digest = view.ApprovalID, view.Digest
		}
		r, err := api.Ledger.Call(t.Context(), q, recordedDestination(state))
		if err != nil || r.State != state {
			t.Fatalf("seed %s: %v %v", shop.ID, r, err)
		}
	}
	walks := shopper.New(api.Ledger.DB, warningGuest{})
	candidate := shopper.Candidate{App: "nutrition-planner", Shop: "linux", Platform: "linux", Version: "1.2.0", Digest: streetDigest, Action: "save a meal", Expected: "Meal added", Offer: ramp.ObservedOffer{Currency: "USD", AmountMinor: 400, Interval: "month", TrialDays: 7, Audience: "new"}}
	result, err := walks.Run(t.Context(), candidate)
	if err != nil || result.Disposition != ramp.DispositionFailed || result.Steps[2].Decision.Verdict != "turned_back" {
		t.Fatalf("expected a warning at launch: %+v %v", result, err)
	}
	// Keep the incomplete privacy log separate from the repairable Linux
	// walk. A partial log cannot establish a fault for an agent task.
	candidate.Shop = "website"
	partial, err := shopper.New(api.Ledger.DB, warningGuest{partial: true}).Run(t.Context(), candidate)
	if err != nil || !partial.Walk.DestinationsIncomplete {
		t.Fatalf("expected partial website contacts: %v", err)
	}
	for _, trial := range []struct {
		app, profile, version string
		artifact              int64
	}{{"nutrition-planner", "nooch", "1.4.0", 57}, {"web-console", "aquila", "1.3.0", 58}} {
		q := ramp.ShopRequest{Key: trial.profile + "-trial", Shop: "linux", App: trial.app, Profile: trial.profile, Platform: "linux", Channel: "stable", Action: "open", Audience: "first_ten", Version: trial.version, Predecessor: 7, ApprovalID: "approval", Digest: streetDigest}
		if _, err := api.Ledger.Call(t.Context(), q, recordedDestination("waiting")); err != nil {
			t.Fatal(err)
		}
		if err := api.Ledger.BindTrial(t.Context(), q.Key, trial.artifact); err != nil {
			t.Fatal(err)
		}
	}
	api.Adapters["linux"] = shophandler.Website{Profiles: repo, Config: recordedTrialConfig{}, Client: recordedTrialOwner{}, Shopper: walks, Listings: api.Listings, Ledger: api.Ledger}
	sales.Read = func(_ context.Context, month string) (businesshandler.Sales, error) {
		live, test := true, false
		orders := int64(1)
		aquilaFee, noochFee := int64(114), int64(65)
		return businesshandler.Sales{Month: month,
			Checkouts: []businesshandler.Checkout{{App: "web-console", Shop: "website", Started: 5, Paid: &orders}, {App: "nutrition-planner", Shop: "website", Started: 1, Paid: &orders}},
			Activity:  []businesshandler.Activity{{App: "web-console", Downloads: 18, Updates: 7}},
			Sales: []businesshandler.Total{
				{App: "web-console", Shop: "website", Currency: "usd", Orders: 1, Matched: &orders, Live: &live, Gross: 2900, Fees: &aquilaFee},
				{App: "nutrition-planner", Shop: "website", Currency: "usd", Orders: 1, Matched: &orders, Live: &live, Gross: 1200, Fees: &noochFee},
				{App: "web-console", Shop: "website", Currency: "usd", Orders: 1, Matched: &orders, Live: &test, Gross: 9900},
			}}, nil
	}
}

// warningGuest feeds synthetic measurements through the same six-step judge
// as a live walk. The warning must stop the walk before any test purchase.
type warningGuest struct{ partial bool }

func (g warningGuest) Acquire(context.Context) (shopper.Session, shopper.Isolation, error) {
	boot := "recording"
	if g.partial {
		boot = "website-recording"
	}
	return g, shopper.Isolation{Device: "Linux guest", SystemVersion: "Ubuntu 24.04", ImageSHA256: strings.Repeat("c", 64), BootID: boot, FreshDisk: true, CleanBrowser: true, HostDenied: true, LANDenied: true, NoHostShares: true, EgressLogged: true}, nil
}
func (g warningGuest) Destroy(context.Context) ([]string, error) {
	if !g.partial {
		return []string{"download.nooch.invalid"}, nil
	}
	return []string{"nooch.invalid", "invalid host entry"}, nil
}
func (warningGuest) VerifyTestCheckout(context.Context, shopper.Candidate) error {
	return fmt.Errorf("unexpected checkout")
}
func (warningGuest) Observe(_ context.Context, c shopper.Candidate, step string) (shopper.Observation, error) {
	o := shopper.Observation{}
	switch step {
	case "finds":
		o.Words = "Nooch · $4 a month"
		o.Found, o.PriceLink, o.CardField = true, true, true
		o.Offer = &ramp.ObservedOffer{Currency: "USD", AmountMinor: 400, Interval: "month", TrialDays: 7, Audience: "new"}
	case "gets":
		o.Words = "Nooch.AppImage downloaded"
		o.DownloadSHA256 = streetDigest
	case "opens":
		o.Warning = true
		o.Words = "Nooch cannot start. The file is missing permission to run."
	default:
		return o, fmt.Errorf("unexpected step %s", step)
	}
	for _, side := range []string{"before", "after"} {
		id := step + "-" + side
		o.Pictures = append(o.Pictures, ramp.EvidenceReference{ID: id, URI: "device-control://" + id, Checksum: strings.Repeat("a", 64), Redacted: true})
	}
	return o, nil
}

// Replay only the two app frames from the isolated Aquila rehearsal. No
// payment step or release approval may be supplied by this offline source.
const aquilaDownload = "562c15d657ce07bc802392c85d46c5a0901625c1e601368a61071af2eed8c80e"

type frameGuest struct {
	warningGuest
	frames []ramp.ListingFrame
}

func (g frameGuest) Acquire(ctx context.Context) (shopper.Session, shopper.Isolation, error) {
	_, i, err := g.warningGuest.Acquire(ctx)
	i.BootID = "b79c052c-3104-471c-8f33-dfde77b199db"
	return g, i, err
}
func (frameGuest) Destroy(context.Context) ([]string, error) { return []string{"aquila.invalid"}, nil }
func (g frameGuest) Observe(ctx context.Context, c shopper.Candidate, step string) (shopper.Observation, error) {
	o, err := g.warningGuest.Observe(ctx, c, step)
	switch step {
	case "finds":
		o.Words = "Aquila"
	case "gets":
		o.Words = "Aquila-0.0.1.AppImage"
		o.DownloadSHA256 = aquilaDownload
	case "opens":
		o.Opened, o.Warning, o.Words, o.Action = true, false, "AQUILA-SAVED", "save a terminal note"
		o.ListingFrames = g.frames
		for i, f := range g.frames {
			o.Pictures[i].Checksum = fmt.Sprintf("%x", sha256.Sum256(f.PNG))
		}
	}
	return o, err
}
func seedAppFrames(t *testing.T, api *shophandler.Handler) {
	t.Helper()
	dir := filepath.Join(os.Getenv("VROOLI_SOURCE_ROOT"), ".vrooli/work/deployment-manager-redesign/audit/shopper/b79c052c-3104-471c-8f33-dfde77b199db")
	guest := frameGuest{}
	for _, f := range []struct{ page, id, hash string }{
		{"opens", "opens-before", "3afc2d8614d6b9078d77f718d5d278e06443ede55187f4afa004c1d90bbab79a"},
		{"session", "opens-after", "fe4aa7e5f38802f4eeebc7aa7e3a69f0c64728f5384ea98d443a9a7a2be418be"},
	} {
		raw, err := os.ReadFile(filepath.Join(dir, f.page+".png"))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != f.hash {
			t.Fatalf("unverified frame %s: %v", f.page, err)
		}
		guest.frames = append(guest.frames, ramp.ListingFrame{Page: f.page, CaptureID: f.id, PNG: raw})
	}
	walks := shopper.New(api.Ledger.DB, guest).WithListingRefresh(api.Listings.Refresh)
	result, err := walks.Run(t.Context(), shopper.Candidate{App: "web-console", Shop: "linux", Platform: "linux", Version: "0.0.1", Digest: aquilaDownload, Action: "save a terminal note", Expected: "AQUILA-SAVED", Offer: ramp.ObservedOffer{Currency: "USD", AmountMinor: 400, Interval: "month", TrialDays: 7, Audience: "new"}})
	if err != nil || result.Disposition != ramp.DispositionUnavailable || result.Walk.ListingNote != "2 pictures changed" {
		t.Fatalf("expected a preview only: %+v %v", result, err)
	}
}

type recordedTrialConfig struct {
	profiles.LPBSReleaseConfigRepository
}

func (recordedTrialConfig) Get(_ context.Context, id string) (*profiles.LPBSReleaseConfig, error) {
	if id != "nooch" && id != "aquila" {
		return nil, nil
	}
	return &profiles.LPBSReleaseConfig{LPBSRemoteProfile: id + "-site", LPBSAppKey: id}, nil
}

type recordedTrialOwner struct{}

func (recordedTrialOwner) WebsiteTrial(_ context.Context, remote string, q deployments.TrialChange) (deployments.Trial, error) {
	if remote == "aquila-site" && q.AppKey == "aquila" && q.Action == "" && q.Platform == "linux" {
		return deployments.Trial{Revision: 7, ArtifactID: 58, State: "testing", Version: "1.3.0", StableVersion: "1.2.0", Limit: 10, Admitted: 8, Opened: 6}, nil
	}
	if remote != "nooch-site" || q.Action != "" || q.AppKey != "nooch" || q.Platform != "linux" {
		return deployments.Trial{}, fmt.Errorf("unexpected trial request")
	}
	var candidate *deployments.TrialCandidate
	if q.Version != "" {
		if q.Version != "1.5.0" {
			return deployments.Trial{}, fmt.Errorf("unexpected version")
		}
		candidate = &deployments.TrialCandidate{Version: q.Version, Eligible: true}
	}
	return deployments.Trial{Candidate: candidate, Revision: 7, ArtifactID: 57, State: "stopped", Version: "1.4.0", StableVersion: "1.3.0", StopCause: "launch_failed", Reason: "An installation failed to start.", Limit: 10, Admitted: 10, Opened: 8, Failed: 2}, nil
}
func (recordedTrialOwner) GetChannelHead(context.Context, *deployments.Promotion) (*deployments.ChannelHead, error) {
	return nil, fmt.Errorf("channel disabled")
}
func (recordedTrialOwner) HaltChannel(context.Context, *deployments.LPBSRecoveryRequest) (*deployments.LPBSRecoveryReceipt, error) {
	return nil, fmt.Errorf("halt disabled")
}
