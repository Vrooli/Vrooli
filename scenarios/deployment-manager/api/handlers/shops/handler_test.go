package shops_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"deployment-manager/deployments"
	"deployment-manager/handlers/shops"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/listing"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/office"
	reviews "deployment-manager/internal/readiness"
	"deployment-manager/internal/shopper"
	domain "deployment-manager/internal/shops"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
)

func TestShopHTTPKeepsUnprovedSitesClosed(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := modules.Initialize(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	catalog, err := ramp.Shops()
	if err != nil {
		t.Fatal(err)
	}
	catalog = append(catalog, ramp.Shop{ID: "tenth", Name: "Unconnected", Building: "gable", Accepts: []string{"linux"}})
	ledger := domain.Ledger{DB: db}
	service := shops.Handler{Office: office.New(db, catalog), Ledger: ledger, Listings: listing.New(db), Catalog: catalog, Adapters: map[string]ramp.ShopAdapter{"website": shops.Website{Ledger: ledger, Shopper: shopper.New(db, nil)}}}
	router := mux.NewRouter()
	service.RegisterRoutes(router)
	invoke := func(method, path, body string, code int) []byte {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, "/api/v1/shops"+path, strings.NewReader(body)))
		if response.Code != code {
			t.Fatalf("%s status %d, body %s", path, response.Code, response.Body.String())
		}
		return response.Body.Bytes()
	}
	const check = `{"app":"test-app","key":"check-1"}`
	first := invoke("POST", "/website/check", check, 200)
	if string(first) != string(invoke("POST", "/website/check", check, 200)) {
		t.Fatal("receipt changed on retry")
	}
	for _, action := range []string{"open", "restore", "withdraw", "halt", "put"} {
		invoke(http.MethodPost, "/website/"+action, check, 403)
	}
	var result struct {
		Shops []shops.View `json:"shops"`
	}
	if err := json.Unmarshal(invoke("GET", "?app=test-app&profile=p1", "", 200), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Shops) != len(catalog) {
		t.Fatal(result)
	}
	for _, view := range result.Shops {
		if view.State != "none" || view.Profile != "p1" || slices.Contains(view.Actions, "open") {
			t.Fatal(view)
		}
		if view.ID == "tenth" && (!slices.Equal(view.Actions, []string{"check"}) || len(view.Parts) == 0) {
			t.Fatal(view)
		}
	}
}

// guest supplies isolated measurements so the projection test exercises
// the real shopper policy and persisted verdict.
type guest struct{}

func (guest) Acquire(context.Context) (shopper.Session, shopper.Isolation, error) {
	return guest{}, shopper.Isolation{Device: "vm", SystemVersion: "Linux", ImageSHA256: strings.Repeat("c", 64), BootID: "boot1", FreshDisk: true, CleanBrowser: true, HostDenied: true, LANDenied: true, NoHostShares: true, EgressLogged: true}, nil
}
func (guest) Destroy(context.Context) ([]string, error)                   { return []string{"hidden.invalid"}, nil }
func (guest) VerifyTestCheckout(context.Context, shopper.Candidate) error { return nil }
func (guest) Observe(_ context.Context, c shopper.Candidate, step string) (shopper.Observation, error) {
	o := shopper.Observation{Offer: &ramp.ObservedOffer{Currency: "USD", AmountMinor: 300, Interval: "month", Audience: "new"}, Words: c.Expected, Found: true, PriceLink: true, CardField: true, DownloadSHA256: c.Digest, Opened: true, Action: c.Action, TestMode: true, TestOrder: true, Unlocked: true, Receipt: true, PreviousVersion: c.PreviousVersion, CurrentVersion: c.Version, Automatic: true, SavedDataKept: true, Cancelled: true, Refunded: true, Removed: true}
	for _, name := range []string{"before", "after"} {
		o.Pictures = append(o.Pictures, ramp.EvidenceReference{ID: step + name, URI: "device-control://" + step + name, Redacted: true, Checksum: strings.Repeat("b", 64)})
	}
	return o, nil
}
func TestProjectionRequiresMatchingProfileFileAndPassingWalk(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := modules.Initialize(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	dig := strings.Repeat("a", 64)
	repo := releases.NewSQLRepository(db)
	file, err := repo.RegisterCandidate(t.Context(), releases.Candidate{
		SourceRevision: "commit", ProfileRevision: "one", BuildInputs: map[string]string{"go": "1.25"}, DependencyLockDigest: "lock", PolicyDigest: "policy",
		Artifacts: []releases.CandidateArtifact{{Target: releases.TargetIdentity{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "amd64", Format: "AppImage"}, ImmutableRef: "object://release/linux", Digest: "sha256:" + dig, SizeBytes: 42, SignatureDigest: "signature", SignerRef: "authority://desktop"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	config := &projectionConfig{remote: "site"}
	cfg, _ := config.Get(t.Context(), "owner")
	dest, err := repo.RegisterDestinationRevision(t.Context(), releases.DestinationRevision{Kind: "lpbs", DestinationID: "site", Channel: "stable", ConfigurationDigest: cfg.ConfigurationDigest(), ExpectedChannelRevision: "7"})
	if err != nil {
		t.Fatal(err)
	}
	store := reviews.NewSQLRepository(db, "sqlite")
	review := &readiness.Review{Identity: readiness.ReviewIdentity{
		Scenario: "hidden", ProfileID: "owner", CandidateCommit: "commit", ArtifactDigest: file.ArtifactManifestDigest, Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 1, CandidateID: file.ID, DestinationRevisionID: dest.ID, AuthorizationEpoch: 1,
	}}
	if _, err := store.CreateOrGet(t.Context(), review); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE readiness_reviews SET status='approved' WHERE review_key=?", review.Key); err != nil {
		t.Fatal(err)
	}
	walk := shopper.New(db, guest{})
	candidate := shopper.Candidate{App: "hidden", Shop: "website", Platform: "linux", Version: "2", PreviousVersion: "1", Offer: ramp.ObservedOffer{Currency: "USD", AmountMinor: 300, Interval: "month", Audience: "new"}, Digest: dig, Action: "save", Expected: "saved"}
	if _, err := walk.Run(t.Context(), candidate); err != nil {
		t.Fatal(err)
	}
	listings := listing.New(db)
	draft, err := listings.Save(t.Context(), ramp.Listing{App: "hidden", Price: ramp.ListingPrice{MonthlyCents: 300, Audience: "new"}})
	if err != nil {
		t.Fatal(err)
	}
	owner := &projectionHead{head: deployments.ChannelHead{AppKey: "hidden", VariantKey: "default", Revision: 7, ArtifactIDs: map[string]int64{"linux": 41}, ArtifactVersions: map[string]string{"linux": "1"}}}
	site := shops.Website{Profiles: projectionProfiles{}, Client: owner, Ledger: domain.Ledger{DB: db}, Shopper: walk, Listings: listings, Reviews: store, Config: config, Releases: repo}
	project := func(profile string, want string) shops.View {
		v := shops.View{Shop: ramp.Shop{ID: "website"}, Profile: profile}
		if err := site.Project(t.Context(), &v, "hidden", "linux", "stable"); err != nil {
			t.Fatal(err)
		}
		if v.State != want || slices.Contains(v.Actions, "open") != (want == "ready") {
			t.Fatalf("expected %s for %s, got %#v", want, profile, v)
		}
		return v
	}
	ready := project("owner", "ready")
	stale := ramp.ShopRequest{Shop: "website", App: "hidden", Profile: ready.Profile, Action: "open", Channel: "stable", Platform: "linux", Version: ready.Version, Digest: ready.Digest, ApprovalID: ready.ApprovalID}
	blocked := func(reason string) {
		t.Helper()
		v := project("owner", "stuck")
		if v.ApprovalID != "" || len(v.Parts) != 1 || !strings.Contains(v.Parts[0].What, reason) {
			t.Fatalf("missing explanation: %+v", v)
		}
		state, note, err := site.Call(t.Context(), stale)
		if err != nil || state != "refused" || note != v.Parts[0].What {
			t.Fatalf("stale action: %q %q %v", state, note, err)
		}
	}
	owner.head.ArtifactVersions["linux"] = "1.5"
	blocked("Run the shopper again")
	delete(owner.head.ArtifactVersions, "linux")
	blocked("confirm which version")
	owner.head.ArtifactVersions["linux"] = "1"
	owner.head.Revision++
	blocked("changed after approval")
	owner.head.Revision--
	owner.head.Halted = true
	blocked("stopped offering")
	owner.head.Halted = false
	site.Client = nil
	blocked("connection")
	site.Client = owner
	project("different", "working")
	config.remote = "different"
	project("owner", "working")
	assertChangedDestinationBlocksNotes(t, site, review.Key, dig)
	config.remote = "site"
	for _, column := range []string{"candidate_commit", "artifact_digest", "targets_json"} {
		var original string
		if err := db.QueryRow("SELECT " + column + " FROM readiness_reviews").Scan(&original); err != nil {
			t.Fatal(err)
		}
		value := "other"
		if column == "targets_json" {
			value = `["win-x64"]`
		}
		if _, err := db.Exec("UPDATE readiness_reviews SET "+column+"=?", value); err != nil {
			t.Fatal(err)
		}
		project("owner", "working")
		if _, err := db.Exec("UPDATE readiness_reviews SET "+column+"=?", original); err != nil {
			t.Fatal(err)
		}
	}
	project("owner", "ready")
	draft.Price.MonthlyCents = 400
	draft, err = listings.Save(t.Context(), *draft)
	if err != nil {
		t.Fatal(err)
	}
	project("owner", "stuck")
	draft.Price.MonthlyCents = 300
	draft.Price.Tax = true
	if _, err = listings.Save(t.Context(), *draft); err != nil {
		t.Fatal(err)
	}
	project("owner", "ready")
	if _, err := db.Exec(`INSERT INTO releases(id,profile_id,git_commit_hash,release_version,channel,status,readiness_review_key,candidate_id,destination_revision_id,artifact_digest)
 VALUES('published-file','owner','commit','2','stable','published',?,?,?,?)`, review.Key, file.ID, dest.ID, file.ArtifactManifestDigest); err != nil {
		t.Fatal(err)
	}
	resume := func(want bool) {
		v := shops.View{Shop: ramp.Shop{ID: "website"}, Profile: "owner", Version: "2", Digest: dig, State: "closed", Receipt: &ramp.ShopReceipt{ShopRequest: ramp.ShopRequest{Profile: "owner"}, At: time.Now().Add(time.Minute)}}
		if err := site.Project(t.Context(), &v, "hidden", "linux", "stable"); err != nil {
			t.Fatal(err)
		}
		if v.State != "closed" || slices.Contains(v.Actions, "open") != want || (v.ApprovalID != "") != want {
			t.Fatalf("resume wanted %t: %+v", want, v)
		}
	}
	resume(false)
	update := func(query string) {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	update("UPDATE readiness_reviews SET status='promoted'")
	resume(false)
	update("INSERT INTO release_platforms(release_id,platform,status,lpbs_artifact_id) VALUES('published-file','linux-x64','published',23)")
	resume(true)
	config.remote = "different"
	resume(false)
	config.remote = "site"
	update("UPDATE releases SET authorization_epoch=2")
	resume(false)
	update("UPDATE releases SET authorization_epoch=1,status='publishing'")
	resume(false)
	update("UPDATE readiness_reviews SET status='approved'")
	if _, err := db.Exec("UPDATE release_candidates SET canonical_json='{}'"); err != nil {
		t.Fatal(err)
	}
	project("owner", "working")
	// This guest cannot prove that it booted afresh twice. The failed walk
	// supersedes a prior success even for a previously accepted file.
	walk.Run(t.Context(), candidate)
	project("owner", "stuck")
}

type projectionConfig struct {
	profiles.LPBSReleaseConfigRepository
	remote string
}

func (c *projectionConfig) Get(_ context.Context, id string) (*profiles.LPBSReleaseConfig, error) {
	return &profiles.LPBSReleaseConfig{ProfileID: id, LPBSRemoteProfile: c.remote, LPBSAppKey: "hidden"}, nil
}

func assertChangedDestinationBlocksNotes(t *testing.T, site shops.Website, key, digest string) {
	t.Helper()
	service := shops.Handler{Adapters: map[string]ramp.ShopAdapter{"website": site}}
	router := mux.NewRouter()
	service.RegisterRoutes(router)
	body, err := json.Marshal(map[string]string{"app": "hidden", "profile": "owner", "approval_id": key, "digest": digest})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/shops/website/notes", strings.NewReader(string(body)))
	actor := identity.Principal{Kind: identity.ActorHuman, Subject: "test-owner", Verified: true, Scopes: []string{authz.ReadCapability, authz.WriteCapability}}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request.WithContext(identity.WithPrincipal(request.Context(), actor)))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "approved site has changed") {
		t.Fatalf("stale notes: %d %s", response.Code, response.Body.String())
	}
}

func TestShopViewDistinguishesUncheckedFromEmptyDraft(t *testing.T) {
	for _, tc := range []struct {
		fields []string
		want   string
	}{{nil, ""}, {[]string{}, "[]"}, {[]string{"short"}, `["short"]`}} {
		data, err := json.Marshal(shops.View{CompletedFields: tc.fields, Parts: []ramp.Part{{Field: "name"}}})
		if err != nil {
			t.Fatal(err)
		}
		var view map[string]json.RawMessage
		if err := json.Unmarshal(data, &view); err != nil {
			t.Fatal(err)
		}
		if string(view["completed_fields"]) != tc.want || !strings.Contains(string(view["parts"]), `"field":"name"`) {
			t.Fatal(string(data))
		}
	}
}

type projectionHead struct {
	deployments.LPBSRecoveryClient
	head deployments.ChannelHead
}

func (p *projectionHead) GetChannelHead(ctx context.Context, req *deployments.Promotion) (*deployments.ChannelHead, error) {
	if req.AppKey != "hidden" || req.RemoteProfile != "site" || req.Channel != "stable" {
		return nil, sql.ErrNoRows
	}
	return &p.head, nil
}

type projectionProfiles struct{ profiles.Repository }

func (projectionProfiles) Get(context.Context, string) (*profiles.Profile, error) {
	return &profiles.Profile{ID: "owner", Scenario: "hidden"}, nil
}

func TestPortfolioProjectsExactProfilesWithoutReturningListingOrActions(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := modules.Initialize(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO profiles(id,name,scenario) VALUES('one','Clock','clock'),('two','Clock','clock');
 INSERT INTO shop_calls(call_key,app,shop,platform,channel,request,receipt,effect,uncertain,current_state)
 VALUES ('k','clock','website','linux','stable','{"profile":"two"}','{"state":"open","message":"receipt only"}',1,0,1)`)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := ramp.Shops()
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	(&shops.Handler{Office: office.New(db, catalog), Ledger: domain.Ledger{DB: db}, Listings: listing.New(db), Catalog: catalog}).RegisterRoutes(router)
	get := func(q string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/shops/portfolio?"+q, nil))
		if w.Code != code {
			t.Fatalf("%s returned %d, %s", q, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	body := get("profile=one&profile=two", 200)
	for _, field := range []string{`"actions":`, `"listing":`, `"receipt":`, "receipt only"} {
		if strings.Contains(body, field) {
			t.Fatalf("unexpected %s", field)
		}
	}
	var rows map[string]struct {
		App   string
		Shops []shops.View
	}
	if err := json.Unmarshal([]byte(body), &rows); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"one": "none", "two": "open"} {
		row := rows[id]
		mac := slices.IndexFunc(row.Shops, func(v shops.View) bool { return v.ID == "mac" })
		if mac < 0 || row.Shops[mac].MacAppStore == nil || row.Shops[mac].StoreReview != nil {
			t.Errorf("%s did not distinguish the Mac App Store from direct downloads", id)
		}
		play := slices.IndexFunc(row.Shops, func(v shops.View) bool { return v.ID == "play" })
		if play < 0 || row.Shops[play].StoreSetup == nil || row.Shops[play].StoreSetup.Account != "Google Play Console" {
			t.Errorf("%s lost Google Play account requirements in the portfolio", id)
		}
		i := slices.IndexFunc(row.Shops, func(v shops.View) bool { return v.ID == "website" })
		if row.App != "clock" || i < 0 || row.Shops[i].State != want {
			t.Errorf("%s expected website %s, got %.500s", id, want, body)
		}
	}
	get("", 400)
	get("profile=Clock", 409)
	get("profile=one&profile=one", 409)
}
