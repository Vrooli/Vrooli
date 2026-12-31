package channelmanager

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	core "channel-manager/internal/channelmanager"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"
	offers "github.com/vrooli/vrooli/packages/proto/gen/go/offer-desk/v1/offers"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/offer-desk/v1/offers/offers_v1connect"
)

func TestReportsRequireOperatorAndEnabledService(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	h := api{store: core.NewStore(db), clock: scheduletest.New(time.Now())}
	if _, err := h.store.SaveWorkspace(t.Context(), core.Workspace{State: json.RawMessage(`{"prefs":{"apps":{}}}`)}); err != nil {
		t.Fatal(err)
	}
	check := func(ctx context.Context, source string, status int) {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, "GET", "/api/v1/results?source="+source, nil)
		w := httptest.NewRecorder()
		h.results(w, req)
		if w.Code != status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Source: identity.SourceScenarioAuthenticator})
	check(t.Context(), "site", 403)
	check(database.WithTestMode(ctx), "site", 403)
	check(ctx, "unknown", 400)
	check(ctx, "offers", 409)
	check(ctx, "site", 409)
}

func TestSiteReadOnlyMatchesPublishedPlacements(t *testing.T) {
	now := time.Date(2027, 1, 7, 0, 0, 0, 0, time.UTC)
	valid := `{"campaign":"spring-launch","through":"2027-01-07T00:00:00Z","days":[{"day":"2027-01-06","medium":"cm-17","source":"x","path":"/apps/launch","visits":9,"orders":2,"user":"private"}]}`
	test := func(body string) (siteReport, error) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.RequestURI() != "/api/v1/metrics/channel-results?campaign=spring-launch" || r.Header.Get("Authorization") != "Bearer reader" {
				t.Errorf("unexpected %s %s", r.Method, r.URL.RequestURI())
			}
			fmt.Fprint(w, body)
		}))
		defer server.Close()
		return fetchSiteReport(t.Context(), server.Client(), server.URL, "reader", "Spring launch", now)
	}
	for _, invalid := range []string{"{}", strings.Replace(valid, "spring-launch", "wrong", 1), strings.Replace(valid, "2027-01-07", "2027-01-06", 1), strings.Replace(valid, "2027-01-06", "2026-12-30", 1), strings.Replace(valid, "9", "-9", 1)} {
		if _, err := test(invalid); err == nil {
			t.Fatal("accepted", invalid)
		}
	}
	report, err := test(valid)
	if err != nil {
		t.Fatal(err)
	}
	checkMatchedPlacements(t, report)
}
func checkMatchedPlacements(t *testing.T, report siteReport) {
	t.Helper()
	p := workspacePost{ID: 17, A: 0, D: "2027-01-05", St: "Published", Link: "https://vrooli.com/apps/launch"}
	read := func(p workspacePost) []verifiedDay {
		return report.matched([]workspacePost{p}, []workspaceAccount{{P: "X"}}, "Spring launch")
	}
	data, err := json.Marshal(read(p))
	if err != nil || string(data) != `[{"day":"2027-01-06","postId":17,"visits":9,"orders":2}]` {
		t.Fatal(string(data), err)
	}
	for _, modify := range []func(*workspacePost){
		func(p *workspacePost) { p.St = "Draft" }, func(p *workspacePost) { p.Campaign = "Other" },
		func(p *workspacePost) { p.Link = "https://elsewhere.example/apps/launch" }, func(p *workspacePost) { p.ID++ },
		func(p *workspacePost) { p.Link = "https://vrooli.com/other" }, func(p *workspacePost) { p.A = 1 },
	} {
		copy := p
		modify(&copy)
		if len(read(copy)) != 0 {
			t.Fatal(copy)
		}
	}
}
func TestSiteReportOrigins(t *testing.T) {
	for _, bad := range []string{"https://external.example", "http://vrooli.com", "http://localhost:1/path", "http://malicious@localhost", "http://localhost:1?token=example"} {
		if reportOrigin(bad) {
			t.Fatal(bad)
		}
	}
	if !reportOrigin("http://127.0.0.1:1234") || !reportOrigin("https://vrooli.com") {
		t.Fatal("owner origin rejected")
	}
}

type catalogReport struct {
	catalog.UnimplementedCatalogServiceHandler
}

func (catalogReport) ListNodes(ctx context.Context, r *connect.Request[offers.ListNodesRequest]) (*connect.Response[offers.ListNodesResponse], error) {
	if r.Msg.Kind != offers.NodeKind_OFFER || r.Msg.Status != offers.Status_ACTIVE {
		return nil, fmt.Errorf("missing catalog filter")
	}
	return connect.NewResponse(&offers.ListNodesResponse{Nodes: []*offers.Node{
		{Name: "Starter", Kind: offers.NodeKind_OFFER, Status: offers.Status_ACTIVE, ActualAccountId: "private"},
		{Name: "Old", Kind: offers.NodeKind_OFFER, Status: offers.Status_RETIRED},
		{Name: "Channel", Kind: offers.NodeKind_CHANNEL, Status: offers.Status_ACTIVE},
	}}), nil
}
func TestOfferDeskReadFiltersCatalog(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(catalog.NewCatalogServiceHandler(catalogReport{}))
	server := httptest.NewServer(mux)
	defer server.Close()
	names, err := activeOffers(t.Context(), server.Client(), server.URL)
	if err != nil || len(names) != 1 || names[0] != "Starter" {
		t.Fatal(names, err)
	}
}
