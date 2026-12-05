package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	capabilityregistry "github.com/vrooli/vrooli/packages/capability-registry-go"
)

func TestBroadcastCommerceFunnelsKeepTestLabelsAndStaleCounts(t *testing.T) {
	t.Setenv("COMMAND_CENTER_LPBS_ORIGIN", "local")
	reg, err := LoadRegistry("../config/outcome-registry.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := LoadSplitSignalCatalog(reg); err != nil {
		t.Fatal(err)
	}
	if err := LoadSplitRoomCatalog(reg); err != nil {
		t.Fatal(err)
	}
	ids := []string{"bundle_checkout_live", "bundle_checkout_test", "market_scan_test"}
	room := roomByID(reg, "broadcast")
	for _, id := range ids {
		if !contains(room.MetricIDs, id) {
			t.Fatalf("Broadcast omits %s", id)
		}
	}
	// Keep other Broadcast sources out of this local producer contract test.
	room.MetricIDs = ids
	reg.Rooms = []Room{room}
	client := &recoveringUpstream{}
	server := isolatedLedgerPostureServer(t, reg, client)
	server.lpbs = client
	server.integrationRegistry = capabilityregistry.New(nil, nil, 5*time.Second)
	now := time.Now().UTC()
	body := []byte(`{"contractVersion":"business-digest.v1","commerceFunnels":[
		{"key":"business-suite","mode":"live","steps":[{"key":"started","label":"Checkouts started","value":"1"},{"key":"completed","label":"Checkout completed","value":"1","denominatorKey":"started"}]},
		{"key":"business-suite","mode":"test","steps":[{"key":"started","label":"Checkouts started","value":"2"},{"key":"completed","label":"Checkout completed","value":"1","denominatorKey":"started"},{"key":"paid","label":"Paid with signed test receipt","value":"1","denominatorKey":"completed"},{"key":"reconciled","label":"Reconciled in test ledger","value":"1","denominatorKey":"paid"}]},
		{"key":"company-market-scan","mode":"test","steps":[{"key":"started","label":"Service orders started","value":"3"},{"key":"verified","label":"Result verified","value":"2","denominatorKey":"started"},{"key":"paid","label":"Captured in test mode","value":"2","denominatorKey":"verified"},{"key":"reconciled","label":"Reconciled in test ledger","value":"1","denominatorKey":"paid"}]}
	]}`)
	if path := os.Getenv("LPBS_COMMERCE_DIGEST_EVIDENCE"); path != "" {
		body, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["observedAt"] == nil {
		payload["observedAt"] = now
	}
	client.body, err = json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) RoomReadings {
		t.Helper()
		response := httptest.NewRecorder()
		server.router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/rooms/broadcast", nil))
		var data RoomReadings
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &data) != nil || len(data.Readings) != len(ids) {
			t.Fatalf("Broadcast %s returned %d %s", name, response.Code, response.Body.String())
		}
		if path := os.Getenv("COMMAND_CENTER_COMMERCE_EVIDENCE_DIR"); path != "" {
			if err := os.WriteFile(filepath.Join(path, "broadcast-"+name+".json"), response.Body.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return data
	}
	fresh := read("fresh")
	for i, reading := range fresh.Readings {
		if (i == 0 && !strings.Contains(reading.Label, "Live")) || (i > 0 && !strings.Contains(reading.Label, "Test")) ||
			reading.Trust != TrustValid || len(reading.Rows) < 2 || reading.Rows[0].Value != float64(i+1) {
			t.Fatalf("fresh cohort %s returned %s %s %+v", ids[i], reading.Label, reading.Trust, reading.Rows)
		}
	}
	client.err = errors.New("fixture source outage")
	server.cache.mu.Lock()
	for _, reading := range fresh.Readings {
		key := observationCacheKey(SourceLPBS, reading.Source.Read, reading.ID)
		entry := server.cache.entries[key]
		entry.env.CachedAt = now.Add(-10 * time.Minute)
		server.cache.entries[key] = entry
	}
	server.cache.mu.Unlock()
	stale := read("stale")
	if origin := stale.Sources[string(SourceLPBS)]; !origin.FromCache || origin.StalenessTS == nil {
		t.Fatalf("stale source did not expose last-good metadata: %+v", origin)
	}
	for i, reading := range stale.Readings {
		if reading.Trust != TrustCached || len(reading.Rows) == 0 || reading.Rows[0].Value != float64(i+1) || reading.Label != fresh.Readings[i].Label {
			t.Fatalf("stale cohort %s lost its label or last-good count: %+v", ids[i], reading)
		}
	}
}

func TestRevenueDashboardRequiresModeQualifiedProducer(t *testing.T) {
	reg, err := LoadRegistry("../config/outcome-registry.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := LoadSplitSignalCatalog(reg); err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"revenue_mrr": 29, "revenue_today": 12.34, "subscriber_counts": 1, "unclassified_checkouts": 1}
	var entries []MetricEntry
	for _, metric := range reg.Metrics {
		if _, ok := want[metric.ID]; ok {
			entries = append(entries, metric)
		}
	}
	if len(entries) != len(want) {
		t.Fatalf("dashboard does not bind all live figures and exclusion counts: %+v", entries)
	}
	client := &recoveringUpstream{}
	server := isolatedLedgerPostureServer(t, reg, client)
	server.lpbs = client
	server.integrationRegistry = capabilityregistry.New(nil, nil, 5*time.Second)
	now := time.Now().UTC()
	client.body = []byte(`{"mrr_minor":999999,"revenue_today_minor":999999,"observed_at":"` + now.Add(-time.Hour).Format(time.RFC3339Nano) + `"}`)
	downgraded, _ := server.readings(t.Context(), entries)
	for _, reading := range downgraded {
		if reading.Value != nil || !strings.Contains(reading.TrustReason, "required contract version") {
			t.Fatalf("unqualified money made it to the dashboard: %+v", reading)
		}
	}
	client.body = []byte(`{"contractVersion":"revenue-summary.v2","mrrMinor":"2900","revenueTodayMinor":"1234",
		"activeSubscriptions":"1","unclassifiedCheckoutsWindow":"1","observedAt":"` + now.Format(time.RFC3339Nano) + `"}`)
	if path := os.Getenv("LPBS_REVENUE_EVIDENCE"); path != "" {
		client.body, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	qualified, _ := server.readings(t.Context(), entries)
	for _, reading := range qualified {
		if reading.Trust != TrustValid || reading.Value != want[reading.ID] {
			t.Fatalf("mode-qualified revenue reading %s = %v (%s), want %v", reading.ID, reading.Value, reading.TrustReason, want[reading.ID])
		}
	}
}

func TestBroadcastJourneySeparatesMissingCachedAndRecoveredOffers(t *testing.T) {
	reg, err := LoadRegistry("../config/outcome-registry.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := LoadSplitSignalCatalog(reg); err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"bundle_checkout_test": 1, "market_scan_test": 4}
	var entries []MetricEntry
	for _, entry := range reg.Metrics {
		if entry.ID == "bundle_checkout_live" || want[entry.ID] > 0 {
			entries = append(entries, entry)
		}
	}
	now := time.Now().UTC()
	payload := json.RawMessage(`{"contractVersion":"business-digest.v1","observedAt":"` + now.Add(-time.Second).Format(time.RFC3339Nano) + `","commerceFunnels":[
		{"key":"business-suite","mode":"test","steps":[{"key":"started","label":"Checkouts started","value":"1"},{"key":"delivered","label":"Subscription provisioned","value":"1","denominatorKey":"started"}]},
		{"key":"company-market-scan","mode":"test","steps":[{"key":"started","label":"Service orders started","value":"4"},{"key":"delivered","label":"Verified result issued","value":"4","denominatorKey":"started"}]}
	]}`)
	if path := os.Getenv("LPBS_JOINED_DIGEST_EVIDENCE"); path != "" {
		payload, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	client := &recoveringUpstream{body: payload}
	server := isolatedLedgerPostureServer(t, reg, client)
	server.lpbs = client
	server.integrationRegistry = capabilityregistry.New(nil, nil, time.Second)
	room := roomByID(reg, "broadcast")
	room.MetricIDs = []string{"bundle_checkout_live", "bundle_checkout_test", "market_scan_test"}
	reg.Rooms = []Room{room}
	read := func(state string, wantTrust Trust) {
		t.Helper()
		response := httptest.NewRecorder()
		server.router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/rooms/broadcast", nil))
		var data RoomReadings
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &data) != nil || len(data.Readings) != len(entries) {
			t.Fatalf("%s Broadcast status=%d, body=%s", state, response.Code, response.Body.String())
		}
		if data.Sources[string(SourceLPBS)].FromCache != (wantTrust == TrustCached) {
			t.Fatalf("%s Broadcast source trust=%+v", state, data.Sources[string(SourceLPBS)])
		}
		for _, row := range data.Readings {
			if row.ID == "bundle_checkout_live" {
				if row.Trust != TrustUnavailable || len(row.Rows) > 0 {
					t.Fatalf("%s missing live cohort looked measured: %+v", state, row)
				}
				continue
			}
			if len(row.Rows) == 0 {
				t.Fatalf("%s has no measured rows for %s", state, row.ID)
			}
			issued := row.Rows[len(row.Rows)-1]
			if row.Trust != wantTrust || row.Value != want[row.ID] || issued.Key != "delivered" || issued.Value != want[row.ID] || !strings.Contains(row.Label, "Test") {
				t.Fatalf("%s trust or delivered results for %s = %s %+v", state, row.ID, row.Trust, row.Rows)
			}
		}
		if dir := os.Getenv("COMMAND_CENTER_COMMERCE_EVIDENCE_DIR"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, "journey-broadcast-"+state+".json"), response.Body.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	read("fresh", TrustValid)
	client.err = errors.New("fixture producer outage")
	server.cache.mu.Lock()
	for _, metric := range entries {
		key := observationCacheKey(SourceLPBS, metric.Source.Read, metric.ID)
		if previous, ok := server.cache.entries[key]; ok {
			previous.env.CachedAt = now.Add(-10 * time.Minute)
			server.cache.entries[key] = previous
		}
	}
	server.cache.mu.Unlock()
	read("stale", TrustCached)
	client.err = nil
	var refreshed map[string]any
	if err := json.Unmarshal(payload, &refreshed); err != nil {
		t.Fatal(err)
	}
	refreshed["observedAt"] = time.Now().UTC()
	client.body, err = json.Marshal(refreshed)
	if err != nil {
		t.Fatal(err)
	}
	read("recovered", TrustValid)
}

func TestCommerceSelectorReadsNewOffersWithoutConsumerCode(t *testing.T) {
	body := json.RawMessage(`{"contractVersion":"business-digest.v1","commerceFunnels":[
		{"key":"filing-brief","mode":"test","steps":[{"key":"started","label":"Service orders started","value":"1"},{"key":"delivered","label":"Verified result issued","denominatorKey":"started","value":"1"}]}
	]}`)
	if path := os.Getenv("LPBS_SECOND_OFFER_DIGEST_EVIDENCE"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		body = raw
	}
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	selector, ok := lookupPanelSelector("commerce_funnel/test/filing-brief")
	if !ok {
		t.Fatal("registry cannot bind a new producer offer")
	}
	rows, found := selector(payload)
	if !found || rows[0].Value != 1 || rows[len(rows)-1].Key != "delivered" || rows[len(rows)-1].Value != 1 {
		t.Fatalf("registry selector returned a different cohort: %+v", rows)
	}
	live, ok := lookupPanelSelector("commerce_funnel/live/filing-brief")
	if !ok {
		t.Fatal("valid live selector could not be constructed")
	}
	if rows, found := live(payload); found || len(rows) > 0 {
		t.Fatalf("test result leaked into an unavailable live cohort: %+v", rows)
	}
}

func TestBroadcastAcquisitionUsesSameSiteOfferModeAndVisit(t *testing.T) {
	reg, err := LoadRegistry("../config/outcome-registry.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := LoadSplitSignalCatalog(reg); err != nil {
		t.Fatal(err)
	}
	var metric MetricEntry
	for _, entry := range reg.Metrics {
		if entry.ID == "market_scan_test_acquisition" {
			metric = entry
		}
	}
	if metric.ID == "" {
		t.Fatal("Broadcast acquisition is not registered")
	}
	now := time.Now().UTC()
	data := json.RawMessage(`{"contractVersion":"business-digest.v1","observedAt":"` + now.Add(-time.Second).Format(time.RFC3339Nano) + `","commerceFunnels":[
		{"key":"acquisition:business-suite:company-market-scan:1","mode":"test","referrerCounts":{"direct":"1","referral":"1"},
		"steps":[{"key":"started","label":"Offer visits","value":"2"},{"key":"cta","label":"Clicked checkout","denominatorKey":"started","value":"1"},{"key":"order","label":"Started a test order","denominatorKey":"cta","value":"1"},{"key":"paid","label":"Test payment captured","denominatorKey":"order","value":"1"},{"key":"reconciled","label":"Reconciled in test ledger","denominatorKey":"paid","value":"1"},{"key":"delivered","label":"Verified result issued","denominatorKey":"reconciled","value":"1"}]}
	]}`)
	if path := os.Getenv("LPBS_PHONE_ACQUISITION_DIGEST"); path != "" {
		data, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	client := &recoveringUpstream{body: data}
	server := isolatedLedgerPostureServer(t, reg, client)
	server.lpbs = client
	server.integrationRegistry = capabilityregistry.New(nil, nil, time.Second)
	room := roomByID(reg, "broadcast")
	room.MetricIDs = []string{metric.ID}
	reg.Rooms = []Room{room}
	read := func(state string) MetricEntry {
		t.Helper()
		response := httptest.NewRecorder()
		server.router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/rooms/broadcast", nil))
		var room RoomReadings
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &room) != nil || len(room.Readings) != 1 {
			t.Fatalf("acquisition room returned %d %s", response.Code, response.Body.String())
		}
		if dir := os.Getenv("COMMAND_CENTER_COMMERCE_EVIDENCE_DIR"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, "acquisition-broadcast-"+state+".json"), response.Body.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return room.Readings[0]
	}
	fresh := read("fresh")
	if fresh.Trust != TrustValid || fresh.Value != float64(2) || len(fresh.Rows) != 6 ||
		!strings.Contains(fresh.Rows[0].Detail, "referral 1") {
		t.Fatalf("acquisition must show two sources and all six stages: %+v", fresh)
	}
	for i, key := range []string{"cta", "order", "paid", "reconciled", "delivered"} {
		row := fresh.Rows[i+1]
		if row.Key != key || row.Value != 1 || row.DenominatorKey != fresh.Rows[i].Key {
			t.Fatalf("unexpected acquisition stage %s: %+v", key, row)
		}
	}
	client.err = errors.New("fixture acquisition service outage")
	key := observationCacheKey(SourceLPBS, metric.Source.Read, metric.ID)
	server.cache.mu.Lock()
	last := server.cache.entries[key]
	last.env.CachedAt = now.Add(-10 * time.Minute)
	server.cache.entries[key] = last
	server.cache.mu.Unlock()
	stale := read("stale")
	if stale.Trust != TrustCached || stale.Value != fresh.Value {
		t.Fatalf("acquisition outage changed the retained counts: %+v", stale)
	}
	missingVersion := metric
	missingVersion.Source.Selector = "commerce_funnel/test/acquisition:business-suite:company-market-scan:2"
	unavailable, _ := qualifyMetricObservation(missingVersion, Envelope{Data: data, ObservationAt: &now}, nil)
	if unavailable.Trust != TrustUnavailable || unavailable.Value != nil {
		t.Fatalf("unobserved offer version became a measured zero: %+v", unavailable)
	}
}

func TestCommerceShowsMeasuredRefundsAndKeepsAmbiguousPaymentsOut(t *testing.T) {
	refundFixture := `{"contractVersion":"business-digest.v1","commerceFunnels":[
		{"key":"credit-top-up","mode":"test","refundedOrders":"1","steps":[{"key":"started","label":"Credit checkouts started","value":"1"},{"key":"paid","label":"Paid with signed receipt","denominatorKey":"started","value":"1"}]}
	]}`
	conflictFixture := `{"contractVersion":"business-digest.v1","commerceFunnels":[
		{"key":"business-suite","mode":"test","steps":[{"key":"started","label":"Checkouts started","value":"1"},{"key":"paid","label":"Paid with signed receipt","denominatorKey":"started"}]}
	]}`
	for _, tc := range []struct {
		name, key, env, fallback, detail string
		paid                             float64
	}{
		{"credit", "credit-top-up", "LPBS_REFUND_EVIDENCE", refundFixture, "Refunded 1 of 1 paid orders", 1},
		{"bundle", "business-suite", "LPBS_CONFLICTING_CHECKOUT_EVIDENCE", conflictFixture, "Refund reporting unavailable for this offer", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.fallback)
			if path := os.Getenv(tc.env); path != "" {
				var err error
				body, err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
			}
			var data any
			if err := json.Unmarshal(body, &data); err != nil {
				t.Fatal(err)
			}
			selector, _ := lookupPanelSelector("commerce_funnel/test/" + tc.key)
			rows, found := selector(data)
			if !found || rows[0].Value != 1 {
				t.Fatalf("signed mode cohort had unexpected started count: %+v", rows)
			}
			for _, row := range rows {
				if row.Key == "paid" {
					if row.Value != tc.paid || row.Detail != tc.detail {
						t.Fatalf("unexpected paid/refund observation: %+v", row)
					}
					if dir := os.Getenv("COMMAND_CENTER_COMMERCE_EVIDENCE_DIR"); dir != "" {
						payload, err := json.MarshalIndent(rows, "", "  ")
						if err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filepath.Join(dir, "qualified-"+tc.name+"-checkout-rows.json"), payload, 0o600); err != nil {
							t.Fatal(err)
						}
					}
					return
				}
			}
			t.Fatal("qualified paid row unavailable")
		})
	}
}
