package shops

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"deployment-manager/internal/shops"
	"deployment-manager/profiles"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	list "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain/domainconnect"
	"google.golang.org/protobuf/types/known/timestamppb"
	_ "modernc.org/sqlite"
)

type profileFixture struct {
	profiles.Repository
	p profiles.Profile
}

func (f profileFixture) Get(context.Context, string) (*profiles.Profile, error) { return &f.p, nil }
func (f profileFixture) List(context.Context) ([]profiles.Profile, error) {
	return []profiles.Profile{f.p}, nil
}
func destinationFixture(t *testing.T, c destinationConfig, shop, platform string) (Destination, ramp.ShopRequest) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec(shops.Schema()); err != nil {
		t.Fatal(err)
	}
	p := profiles.Profile{ID: "p", Scenario: "tides", Settings: map[string]any{"shops": map[string]any{shop: c}}}
	a := Destination{Profiles: profileFixture{p: p}, Ledger: shops.Ledger{DB: db}}
	v := View{Shop: ramp.Shop{ID: shop}}
	if err := a.Project(t.Context(), &v, "tides", platform, "stable"); err != nil || v.Version != c.Version {
		t.Fatalf("%+v %v", v, err)
	}
	return a, ramp.ShopRequest{Profile: v.Profile, ApprovalID: v.ApprovalID, App: "tides", Shop: shop, Platform: platform, Version: v.Version, Digest: v.Digest, Channel: "stable"}
}

type redirectTo struct {
	client http.RoundTripper
	host   string
}

func (r redirectTo) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Host = r.host
	response, err := r.client.RoundTrip(clone)
	if response != nil {
		response.Request = req
	}
	return response, err
}
func targetClient(s *httptest.Server) *http.Client {
	c := s.Client()
	c.Transport = redirectTo{c.Transport, strings.TrimPrefix(s.URL, "https://")}
	return c
}
func TestChromeReviewAndPublicationStaySeparate(t *testing.T) {
	zip := "sample zip"
	c := destinationConfig{SHA: fmt.Sprintf("%x", sha256.Sum256([]byte(zip))), Version: "1.0", Publisher: "abc", Item: strings.Repeat("a", 32), Build: "build-1"}
	a, q := destinationFixture(t, c, "chrome", "extension")
	name := "publishers/abc/items/" + c.Item
	stage := ""
	uploads, publishes := 0, 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/detail/") {
			if r.Header.Get("Authorization") != "" {
				t.Error("publisher token leaked to public site")
			}
			fmt.Fprintf(w, `<link rel="canonical" href="https://chromewebstore.google.com/detail/tides/%s">`, c.Item)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Header.Get("Authorization") != "" {
				t.Error("token leaked to packager")
			}
			switch {
			case strings.Contains(r.URL.Path, "status/"):
				fmt.Fprintf(w, `{"scenario_name":"tides","artifact_sha256":"%s"}`, c.SHA)
			case strings.HasSuffix(r.URL.Path, "metadata"):
				fmt.Fprintf(w, `{"artifact_sha256":"%s","extension_id":"%s","version":"1.0","artifact_bytes":%d}`, c.SHA, c.Item, len(zip))
			default:
				io.WriteString(w, zip)
			}
			return
		}
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing token")
		}
		switch r.URL.Path {
		case "/v2/" + name + ":fetchStatus":
			fmt.Fprintf(w, `{"name":"%s","lastAsyncUploadState":"SUCCEEDED"%s}`, name, stage)
		case "/upload/v2/" + name + ":upload":
			b, _ := io.ReadAll(r.Body)
			if string(b) != zip {
				t.Error("wrong zip")
			}
			uploads++
			fmt.Fprintf(w, `{"name":"%s","uploadState":"SUCCEEDED","crxVersion":"1.0"}`, name)
		case "/v2/" + name + ":publish":
			b, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(b), []string{"STAGED_PUBLISH", "DEFAULT_PUBLISH"}[publishes]) || !strings.Contains(string(b), `"blockOnWarnings":true`) {
				t.Error(string(b))
			}
			publishes++
			io.WriteString(w, "{}")
		default:
			t.Errorf("unexpected call %s", r.URL)
		}
	}))
	defer server.Close()
	a.Resolve = func(context.Context, string) (string, error) { return server.URL, nil }
	a.token = func(string) (string, error) { return "test", nil }
	a.client = targetClient(server)
	a.public = a.client
	run := func(key, action, want string) {
		t.Helper()
		q.Key, q.Action = key, action
		r, err := a.Ledger.Call(t.Context(), q, a)
		if err != nil || r.State != want {
			t.Fatalf("%s: %+v %v", key, r, err)
		}
	}
	run("no-upload", "submit", "refused")
	stage = `,"submittedItemRevisionStatus":{"state":"STAGED","distributionChannels":[{"crxVersion":"1.0"}]}`
	run("orphan-stage", "observe", "needs_you")
	stage = ""
	run("put", "put", "ready_to_send")
	run("put", "put", "ready_to_send")
	run("observe-draft", "observe", "ready_to_send")
	run("send", "submit", "in_review")
	run("early", "open", "refused")
	stage = `,"submittedItemRevisionStatus":{"state":"STAGED","distributionChannels":[{"crxVersion":"1.0"}]}`
	run("check", "observe", "ready")
	run("publish", "open", "waiting")
	run("stale-stage", "observe", "waiting")
	stage = `,"publishedItemRevisionStatus":{"state":"PUBLISHED","distributionChannels":[{"crxVersion":"1.0"}]}`
	run("verify", "observe", "listed")
	if uploads != 1 || publishes != 2 {
		t.Fatal(uploads, publishes)
	}
}

type signedListFixture struct {
	catalog.UnimplementedAppListServiceHandler
	signed *list.SignedAppList
}

func (f *signedListFixture) GetAppList(context.Context, *connect.Request[list.GetAppListRequest]) (*connect.Response[list.GetAppListResponse], error) {
	return connect.NewResponse(&list.GetAppListResponse{Signed: f.signed}), nil
}
func TestLibraryChecksSignedSequenceAndPackage(t *testing.T) {
	data := "public package"
	c := destinationConfig{Site: "https://example.test", Target: "site", SHA: fmt.Sprintf("%x", sha256.Sum256([]byte(data))), Version: "1.0"}
	a, q := destinationFixture(t, c, "vrooli", "scenario")
	q.Action = "observe"
	now := timestamppb.Now()
	entry := offers.EntryURL(c.Site, q.App, c.SHA)
	pkg := &list.AppPackage{Os: "linux", Arch: "amd64", Sha256: c.SHA, Version: c.Version, ReleasedAt: now, DownloadBytes: uint64(len(data)), EntryUrl: entry}
	messages := &list.AppList{Sequence: 10, PublishedAt: now, Apps: []*list.ListedApp{{Id: q.App, Name: "Tides", Publisher: "Vrooli", Price: list.AppPrice_APP_PRICE_INCLUDED, Packages: []*list.AppPackage{pkg}}}}
	key := releasetest.NewKey(t)
	fixture := &signedListFixture{signed: key.List(t, messages)}
	mux := http.NewServeMux()
	mux.Handle(catalog.NewAppListServiceHandler(fixture))
	mux.HandleFunc("/api/v1/apps/", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, data) })
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	a.trust, a.public = key.PublicPEM, targetClient(server)
	verify := func(want string) {
		t.Helper()
		state, msg, err := a.Call(t.Context(), q)
		if state != want {
			t.Fatalf("%q %s %v", state, msg, err)
		}
	}
	verify("listed")
	data = "corrupt"
	verify("not_sure")
	messages.Sequence--
	fixture.signed = key.List(t, messages)
	verify("")
	fixture.signed.List[0] ^= 1
	verify("refused")
	change := &domain.PlanAppListResponse{SingleChange: &domain.AppListChange{AppId: q.App, Packages: []*domain.AppListPackage{{Sha256: c.SHA, Version: c.Version, EntryUrl: entry}}}}
	if !singleChange(change, q.App, c, false) || singleChange(change, q.App, c, true) || singleChange(change, "other", c, false) {
		t.Fatal("wrong action or app")
	}
}

type packageOwner struct {
	domainconnect.UnimplementedAppReleaseServiceHandler
	plan      *domain.PlanAppListResponse
	published int
}

func (o *packageOwner) PlanAppList(_ context.Context, r *connect.Request[domain.PlanAppListRequest]) (*connect.Response[domain.PlanAppListResponse], error) {
	if r.Header().Get("Authorization") != "Bearer person" || r.Msg.Target != "site" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	return connect.NewResponse(o.plan), nil
}
func (o *packageOwner) PublishAppList(_ context.Context, r *connect.Request[domain.PublishAppListRequest]) (*connect.Response[domain.PublishAppListResponse], error) {
	if r.Header().Get("Authorization") != "Bearer person" || r.Msg.Target != "site" || r.Msg.PlanDigest != o.plan.Plan.Digest {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	o.published++
	return connect.NewResponse(&domain.PublishAppListResponse{Sequence: 11}), nil
}

func TestOnlyTheReviewedLibraryChangeCanPublish(t *testing.T) {
	c := destinationConfig{Site: "https://example.test", Target: "site", ListPlan: strings.Repeat("1", 64), SHA: strings.Repeat("a", 64), Version: "1.0"}
	a, q := destinationFixture(t, c, "vrooli", "scenario")
	pkg := &domain.AppListPackage{Version: c.Version, Sha256: c.SHA, EntryUrl: offers.EntryURL(c.Site, q.App, c.SHA)}
	owner := &packageOwner{plan: &domain.PlanAppListResponse{Changed: true, Plan: &domain.AppReleasePlan{Digest: c.ListPlan}}}
	mux := http.NewServeMux()
	mux.Handle(domainconnect.NewAppReleaseServiceHandler(owner))
	server := httptest.NewServer(mux)
	defer server.Close()
	a.Resolve = func(context.Context, string) (string, error) { return server.URL, nil }
	ctx := context.WithValue(t.Context(), ownerSession{}, "Bearer person")
	q.Action = "open"
	run := func(key, want string) {
		t.Helper()
		q.Key = key
		r, err := a.Ledger.Call(ctx, q, a)
		if err != nil || r.State != want {
			t.Fatalf("%s: %+v %v", key, r, err)
		}
	}
	run("batch", "refused")
	owner.plan.SingleChange = &domain.AppListChange{AppId: q.App, Packages: []*domain.AppListPackage{pkg}}
	pkg.Sha256 = strings.Repeat("b", 64)
	run("wrong", "refused")
	pkg.Sha256 = c.SHA
	owner.plan.Plan.Digest = strings.Repeat("c", 64)
	run("stale", "refused")
	owner.plan.Plan.Digest = c.ListPlan
	run("agreed", "waiting")
	run("agreed", "waiting")
	if owner.published != 1 {
		t.Fatal(owner.published)
	}
}

func TestChromeInstallationIsShopWorkOnlyAfterPublication(t *testing.T) {
	for _, state := range []string{"in_review", "open", "listed"} {
		v := &View{State: state}
		v.ID = "chrome"
		item := strings.Repeat("a", 32)
		destinationConfig{Item: item}.actions(v)
		if (state == "in_review" && v.ChromeItem != "") || (state != "in_review" && v.ChromeItem != item) {
			t.Fatal("wrong public item", v.ChromeItem)
		}
		if state == "in_review" && len(v.Parts) != 0 {
			t.Fatal("premature installation task", v.Parts)
		}
		if state != "in_review" && (len(v.Parts) != 1 || v.Parts[0].ShopAction != "verify-install" || v.Parts[0].QuestionID != "") {
			t.Fatal("installation must route to Chrome", v.Parts)
		}
	}
}

func TestChromeItemChangeRequiresFreshObservation(t *testing.T) {
	c := destinationConfig{SHA: strings.Repeat("a", 64), Version: "1.0", Publisher: "seller", Item: strings.Repeat("a", 32), Build: "build"}
	receipt := &ramp.ShopReceipt{}
	receipt.Version, receipt.Digest, receipt.ApprovalID = c.Version, c.SHA, c.approval()
	c.Item = strings.Repeat("b", 32)
	v := View{Shop: ramp.Shop{ID: "chrome"}, State: "listed", Receipt: receipt}
	c.project(&v, "aquila")
	if v.ChromeItem != "" || v.Receipt != nil || v.State != "none" || len(v.Parts) != 0 {
		t.Fatalf("another item's publication exposed an installation task: %+v", v)
	}
}

func TestLegacyListingDoesNotClaimLimitedRollout(t *testing.T) {
	for _, shop := range []string{"chrome", "vrooli"} {
		c := destinationConfig{Item: strings.Repeat("a", 32)}
		r := &ramp.ShopReceipt{State: "partly_open"}
		r.ApprovalID = c.approval()
		v := View{Shop: ramp.Shop{ID: shop}, State: r.State, Receipt: r}
		adapter := Destination{Profiles: profileFixture{}}
		if err := adapter.Project(t.Context(), &v, "aquila", "extension", "stable"); err != nil {
			t.Fatal(err)
		}
		if v.State != "listed" || r.State != "partly_open" {
			t.Fatalf("%s: %+v", shop, v)
		}
	}
}

func TestHistoricalStageWithoutSubmissionCannotOfferOpen(t *testing.T) {
	c := destinationConfig{SHA: strings.Repeat("a", 64), Version: "1.0", Publisher: "abc", Item: strings.Repeat("a", 32), Build: "build-1"}
	a, q := destinationFixture(t, c, "chrome", "extension")
	q.Key, q.Action = "old-observation", "observe"
	v := View{Shop: ramp.Shop{ID: "chrome"}, State: "ready", Receipt: &ramp.ShopReceipt{ShopRequest: q, State: "ready"}}
	if err := a.Project(t.Context(), &v, "tides", "extension", "stable"); err != nil {
		t.Fatal(err)
	}
	if v.State != "needs_you" || len(v.Actions) != 1 || v.Actions[0] != "observe" {
		t.Fatalf("old observation enabled publication: %+v", v)
	}
}
