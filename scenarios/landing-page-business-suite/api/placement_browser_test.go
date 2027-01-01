package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/encoding/protojson"

	billinghttp "landing-page-business-suite-api/handlers/commerce"
	landinghttp "landing-page-business-suite-api/handlers/config"
	metricshttp "landing-page-business-suite-api/handlers/metrics"
	"landing-page-business-suite-api/internal/delivery"
	"landing-page-business-suite-api/internal/landing"
	"landing-page-business-suite-api/internal/metrics"
	"landing-page-business-suite-api/internal/presentation"
)

// TestPlacementBrowser exercises the actual published source and the built
// app. Every browser request is intercepted. Nothing is dispatched to a site.
func TestPlacementBrowser(t *testing.T) {
	out := os.Getenv("LPBS_PLACEMENT_BROWSER")
	if out == "" {
		t.Skip("set LPBS_PLACEMENT_BROWSER to an isolated capture directory")
	}
	require.NoError(t, os.MkdirAll(out, 0700))
	tmp := t.TempDir()
	root := filepath.Join("..", "config", "presentations", "control")
	var head struct {
		Revision string `json:"active_revision"`
	}
	b, err := os.ReadFile(filepath.Join(root, "head.json"))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(b, &head))
	b, err = os.ReadFile(filepath.Join(root, "revisions", head.Revision+".json"))
	require.NoError(t, err)
	doc, err := presentation.DecodeDocument(b)
	require.NoError(t, err)
	t.Setenv("TEST_DATABASE_URL", "")
	h := isolatedBrowserShop(t)
	catalog, err := h.stripeService.planService.GetPricingOverview()
	require.NoError(t, err)
	app := delivery.App{ID: 1, Name: "Aquila", AppKey: "web-console", BundleKey: doc.Bundle.Key}
	for i, system := range []string{"windows", "mac", "linux"} {
		app.Platforms = append(app.Platforms, delivery.Asset{ID: int64(i + 1), BundleKey: doc.Bundle.Key, AppKey: app.AppKey, Platform: system, RequiresEntitlement: true, ReleaseVersion: "1.0"})
	}
	for name, path := range map[string]string{"detail": "/apps/aquila", "home": "/"} {
		result, err := presentation.Resolve(doc, presentation.ResolveRequest{Route: path, Locale: "en", ResolvedVariant: "control", ResolvedRevision: head.Revision})
		require.NoError(t, err)
		result.Diagnostics.AssignmentSource = "weighted_visitor"
		result.Diagnostics.WeightFingerprint = strings.Repeat("d", 64)
		wire, err := landinghttp.LandingConfigProto(&landing.LandingConfigResponse{Presentation: &result, Pricing: catalog, Downloads: []delivery.App{app}})
		require.NoError(t, err)
		raw, err := protojson.Marshal(wire)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(tmp, name+".json"), raw, 0600))
	}
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Minute)
	defer stop()
	command := exec.CommandContext(ctx, "python3", "../scripts/check_aquila_handoff.py", tmp, out, fixturePlacement, otherFixturePlacement, undoFixturePlacement)
	log, err := command.CombinedOutput()
	t.Log(string(log))
	require.NoError(t, err)
	// Replay browser wire payloads through the real owner in a disposable
	// database. No browser-controlled count or conversion is trusted.
	raw, err := os.ReadFile(filepath.Join(tmp, "captures.json"))
	require.NoError(t, err)
	var captures []struct {
		Internal bool
		Exposure json.RawMessage
		Events   []json.RawMessage
		Checkout json.RawMessage
	}
	require.NoError(t, json.Unmarshal(raw, &captures))
	var checkout *lpbs.CreateCheckoutSessionRequest
	tx, err := h.db.Begin()
	require.NoError(t, err)
	defer tx.Rollback()
	writer := metrics.NewService(tx)
	handler := metricshttp.NewConnectHandler(metricshttp.ConnectDependencies{Tracker: writer})
	for _, capture := range captures {
		if len(capture.Checkout) != 0 {
			require.Nil(t, checkout)
			checkout = &lpbs.CreateCheckoutSessionRequest{}
			require.NoError(t, protojson.Unmarshal(capture.Checkout, checkout))
		}
		if capture.Exposure != nil {
			e := &lpbs.RecordPresentationExposureRequest{}
			require.NoError(t, protojson.Unmarshal(capture.Exposure, e))
			require.Equal(t, head.Revision, e.GetRevision())
			_, err := writer.RecordPresentationExposure(ctx, e.VisitorId, e.VariantSlug, e.Revision, e.Route, e.Locale, e.BlockDigest, e.WeightFingerprint)
			require.NoError(t, err)
		}
		for _, payload := range capture.Events {
			e := &lpbs.TrackEventRequest{}
			require.NoError(t, protojson.Unmarshal(payload, e))
			req := connect.NewRequest(e)
			req.Header().Set("User-Agent", "Mozilla/5.0 Chrome/132")
			if capture.Internal {
				req.Header().Set("X-LPBS-Internal", "1")
			}
			_, err := handler.TrackEvent(ctx, req)
			require.NoError(t, err)
		}
	}
	now := time.Now().UTC().Add(time.Second)
	selection := testSelection(t, now.Add(-time.Hour))
	for i := range selection.Links {
		selection.Links[i].Revision = head.Revision
	}
	r, err := metrics.PlacementResults(ctx, tx, "business_suite", selection, now)
	require.NoError(t, err)
	for _, row := range r.Releases {
		require.EqualValues(t, 2, row.Week.Sessions)
		require.EqualValues(t, 2, row.Week.Samples)
		require.Zero(t, row.Week.Orders)
		require.Equal(t, []string{head.Revision}, row.Revisions)
	}
	var internal int
	require.NoError(t, tx.QueryRow("SELECT COUNT(*) FROM metrics_events WHERE traffic_class='internal' AND event_type='page_view' AND utm_content IS NOT NULL").Scan(&internal))
	require.GreaterOrEqual(t, internal, 1)
	summary, err := json.MarshalIndent(struct {
		Scope     string           `json:"scope"`
		Excluded  int              `json:"excludedInternalViews"`
		Selection placement.Query  `json:"selection"`
		Report    placement.Report `json:"report"`
	}{"isolated browser replay", internal, selection, r}, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(out, "report.json"), summary, 0600))
	require.NotNil(t, checkout)
	// The database is disposable. The independent webhook transactions
	// must see the captured visit before proving the resulting entitlement.
	require.NoError(t, tx.Commit())
	confirmBrowserPurchase(t, h, checkout, selection, out)
}

// Private live-shaped events exercise the same reporting rules as a deployed
// seller. Every provider response comes from this ephemeral loopback server.
func isolatedBrowserShop(t *testing.T) *monetizationTestHarness {
	t.Helper()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" && r.URL.Path == "/v1/customers/cus_browser" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "cus_browser"})
			return
		}
		if r.Method != "POST" || r.URL.Path != "/v1/checkout/sessions" || r.FormValue("line_items[0][price]") != "price_aquila_fixture" || r.FormValue("mode") != "subscription" {
			http.NotFound(w, r)
			return
		}
		for key, values := range r.PostForm {
			if strings.Contains(key, "utm_") || strings.Contains(strings.Join(values, " "), fixturePlacement) {
				http.Error(w, "attribution sent to provider", 400)
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "cs_browser", "livemode": true, "status": "open", "currency": "usd", "amount_total": 5000, "mode": "subscription", "url": "https://checkout.example.invalid/fixture"})
	}))
	t.Cleanup(provider.Close)
	h := setupMonetizationHarness(t, provider)
	h.seedGatedAsset(t, "web-console", "linux")
	insertBundlePrice(t, h.db, 0, "price_aquila_fixture", "Aquila plan", "pro", "month", "usd", 5000, false, "", 0, 0, "", 0, 0, 2, 2, "none", sessionTypeSubscription,
		map[string]any{"app_entitlements": map[string]any{"web-console": map[string]any{"features": []string{"agents"}}}})
	return h
}

func confirmBrowserPurchase(t *testing.T, h *monetizationTestHarness, checkout *lpbs.CreateCheckoutSessionRequest, selection placement.Query, out string) {
	t.Helper()
	ctx := t.Context()
	require.Equal(t, fixturePlacement, checkout.GetUtmContent())
	require.Empty(t, checkout.GetCustomerEmail())
	require.Empty(t, checkout.GetBusinessAccountId())
	var emitted bytes.Buffer
	restore := log.Writer()
	log.SetOutput(&emitted)
	defer log.SetOutput(restore)
	api := billinghttp.NewConnectHandler(billinghttp.ConnectDependencies{PublicBaseURL: "https://vrooli.com", Payments: h.stripeService})
	session, err := api.CreateCheckoutSession(ctx, connect.NewRequest(checkout))
	require.NoError(t, err)
	require.Equal(t, "cs_browser", session.Msg.Session.GetSessionId())
	const buyer = "private-order@example.invalid"
	reader := &Server{routedDB: database.NewFromPrimary(h.db), planService: h.stripeService.planService,
		servicePrincipalVerifier: staticServicePrincipalVerifier{principal: placementReaderPrincipal()}}
	query, err := json.Marshal(selection)
	require.NoError(t, err)
	read := func() placement.Report {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/metrics/channel-results", bytes.NewReader(query))
		req.Header.Set("Authorization", "Bearer synthetic-token")
		response := httptest.NewRecorder()
		reader.requireMetricsReader(reader.placementResults)(response, req)
		require.Equal(t, http.StatusOK, response.Code)
		var r placement.Report
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &r))
		require.NoError(t, r.Check(selection, time.Now().UTC()))
		return r
	}
	open := read()
	require.EqualValues(t, 1, open.Releases[0].Week.Starters)
	require.Empty(t, open.Bundle)
	_, err = h.authorizer.Authorize(ctx, "web-console", "linux", buyer)
	require.Error(t, err)
	require.Error(t, h.stripeService.HandleWebhook([]byte(`{"id":"evt_browser"}`), "invalid"))
	require.Empty(t, read().Bundle)
	for _, kind := range []string{"checkout.session.completed", "checkout.session.completed", "checkout.session.async_payment_succeeded"} {
		h.fireWebhook(t, map[string]any{"id": "evt_browser_" + kind, "type": kind, "livemode": true, "data": map[string]any{"object": map[string]any{
			"id": "cs_browser", "customer_email": buyer, "customer": "cus_browser", "subscription": "sub_browser",
			"payment_intent": "pi_browser", "payment_status": "paid", "amount_total": 5000, "currency": "usd",
		}}})
	}
	asset, err := h.authorizer.Authorize(ctx, "web-console", "linux", buyer)
	require.NoError(t, err)
	require.Equal(t, "linux", asset.Platform)
	r := read()
	require.Len(t, r.Bundle, 1)
	require.Empty(t, r.Unlinked)
	require.EqualValues(t, 1, r.Bundle[0].Orders)
	require.EqualValues(t, 5000, r.Bundle[0].Gross)
	require.Nil(t, r.Bundle[0].Settlement)
	require.Nil(t, r.Releases[0].Week.MatchedOffer)
	require.EqualValues(t, 1, r.Releases[0].Week.Buyers)
	for _, other := range r.Releases[1:] {
		require.Zero(t, other.Week.Buyers)
	}
	data, err := json.MarshalIndent(map[string]any{"scope": "isolated browser replay", "selection": selection, "report": r}, "", "  ")
	require.NoError(t, err)
	for _, private := range []string{buyer, checkout.GetVisitorId(), checkout.GetSessionId(), "cs_browser", "sub_browser", "pi_browser", "cus_browser"} {
		if strings.Contains(string(data), private) || strings.Contains(emitted.String(), private) {
			t.Fatal("the aggregate or application log exposed private checkout data")
		}
	}
	require.NoError(t, os.WriteFile(filepath.Join(out, "conversion.json"), data, 0600))
	t.Log("actual checkout request, anonymous plan, forged receipt denied, two agreeing signed payment types and a duplicate, one linked order, gated Linux download authorized only after payment")
}
