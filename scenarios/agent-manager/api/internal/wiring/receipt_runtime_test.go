package wiring

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-manager/internal/runreport"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/eventbus"
)

func TestDeclaredReceiptTargetsUsesAgentManagerDeclaration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "receipt-capture.json")
	if err := os.WriteFile(path, []byte(`{"policies":[{"targetScenario":"test-genie"},{"targetScenario":"test-genie"},{"targetScenario":"workspace-sandbox"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	targets, err := declaredReceiptTargets(path)
	if err != nil || len(targets) != 2 || targets[0] != "test-genie" || targets[1] != "workspace-sandbox" {
		t.Fatalf("targets=%v err=%v", targets, err)
	}
}

func TestReceiptSummaryReaderDistinguishesRuntimeEmptyStates(t *testing.T) {
	events := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(events.Close)
	for _, tc := range []struct {
		name       string
		runtime    eventbus.RuntimeState
		wantState  runreport.AvailabilityState
		wantDetail string
	}{
		{name: "never connected", runtime: eventbus.RuntimeState{State: "never_connected"}, wantState: runreport.AvailabilityUnavailable, wantDetail: "never connected"},
		{name: "connected empty", runtime: eventbus.RuntimeState{State: "connected_empty", Armed: true}, wantState: runreport.AvailabilityPolicyAbsent, wantDetail: "connected but has no capture policies"},
		{name: "armed", runtime: eventbus.RuntimeState{State: "armed", Armed: true, PolicyCount: 1}, wantState: runreport.AvailabilityUnobserved, wantDetail: "no verified receipts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := newReceiptSummaryReader(eventbus.Client{BaseURL: events.URL, HTTPClient: events.Client()}, []string{"test-genie"}, func(context.Context, string) (eventbus.RuntimeState, error) {
				return tc.runtime, nil
			}, nil)
			summary, err := reader.ReadReceiptSummary(context.Background(), uuid.New())
			if err != nil || summary.State != tc.wantState || !strings.Contains(summary.Reason, tc.wantDetail) {
				t.Fatalf("summary=%+v err=%v", summary, err)
			}
		})
	}
}

func TestReceiptSummaryReaderMarksFullUnpagedQueryAsDegraded(t *testing.T) {
	runID := uuid.New()
	rows := make([]string, receiptSummaryQueryLimit)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"eventId":"receipt-%d","eventType":"vrooli.events.receipt.v1","correlation":{"agentRunId":%q}}`, i, runID.String())
	}
	var query string
	events := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query().Encode()
		_, _ = w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
	}))
	t.Cleanup(events.Close)
	reader := newReceiptSummaryReader(eventbus.Client{BaseURL: events.URL, HTTPClient: events.Client()}, []string{"test-genie"}, func(context.Context, string) (eventbus.RuntimeState, error) {
		return eventbus.RuntimeState{State: "armed", Armed: true, PolicyCount: 1}, nil
	}, nil)

	summary, err := reader.ReadReceiptSummary(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != runreport.AvailabilityDegraded || !strings.Contains(summary.Reason, "additional receipts may be unobserved") {
		t.Fatalf("full unpaged receipt response was presented as %q: %+v", runreport.AvailabilityAvailable, summary)
	}
	if summary.UnmatchedCount != receiptSummaryQueryLimit || len(summary.Calls) != receiptSummaryQueryLimit {
		t.Fatalf("observed receipt rows were discarded: unmatched=%d calls=%d", summary.UnmatchedCount, len(summary.Calls))
	}
	if !strings.Contains(query, "limit=100") || !strings.Contains(query, "agent_run_id="+runID.String()) {
		t.Fatalf("unexpected receipt query %q", query)
	}
}

func TestReceiptSummaryReaderMarksMalformedOrStaleRowsAsDegraded(t *testing.T) {
	runID := uuid.New()
	otherRunID := uuid.New()
	rows := []string{
		fmt.Sprintf(`{"eventType":"%s","correlation":{"agentRunId":%q}}`, eventbus.ReceiptEventType, runID.String()),
		fmt.Sprintf(`{"eventId":"stale","eventType":"%s","correlation":{"agentRunId":%q}}`, eventbus.ReceiptEventType, otherRunID.String()),
	}
	var response string
	events := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(events.Close)
	reader := newReceiptSummaryReader(eventbus.Client{BaseURL: events.URL, HTTPClient: events.Client()}, []string{"test-genie"}, func(context.Context, string) (eventbus.RuntimeState, error) {
		return eventbus.RuntimeState{State: "armed", Armed: true, PolicyCount: 1}, nil
	}, nil)

	response = "[" + strings.Join(rows, ",") + "]"
	summary, err := reader.ReadReceiptSummary(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != runreport.AvailabilityDegraded || !strings.Contains(summary.Reason, "2 of 2 receipt rows") {
		t.Fatalf("malformed/stale rows were presented as an empty receipt set: %+v", summary)
	}

	// A later clean empty query remains a valid unobserved state; the degraded
	// result belongs to the bad read and is not sticky.
	response = `[]`
	summary, err = reader.ReadReceiptSummary(context.Background(), runID)
	if err != nil || summary.State != runreport.AvailabilityUnobserved {
		t.Fatalf("clean empty recovery = %+v, err=%v", summary, err)
	}
}

func TestReceiptSummaryReaderDoesNotCountVerifiedAttributionWithoutValidReceiptData(t *testing.T) {
	runID := uuid.New()
	rows := []string{
		fmt.Sprintf(`{"eventId":"missing-data","eventType":%q,"correlation":{"agentRunId":%q},"attribution":{"verified":true}}`, eventbus.ReceiptEventType, runID.String()),
		fmt.Sprintf(`{"eventId":"wrong-data-type","eventType":%q,"correlation":{"agentRunId":%q},"attribution":{"verified":true},"data":{"@type":"type.googleapis.com/google.protobuf.Empty"}}`, eventbus.ReceiptEventType, runID.String()),
	}
	events := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[" + strings.Join(rows, ",") + "]"))
	}))
	t.Cleanup(events.Close)
	reader := newReceiptSummaryReader(eventbus.Client{BaseURL: events.URL, HTTPClient: events.Client()}, []string{"test-genie"}, nil, nil)

	summary, err := reader.ReadReceiptSummary(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.State != runreport.AvailabilityDegraded || summary.Count != 0 || len(summary.EventIDs) != 0 || summary.UnmatchedCount != 2 {
		t.Fatalf("invalid payload rows were counted as verified receipts: %+v", summary)
	}
	if len(summary.Calls) != 2 {
		t.Fatalf("malformed partial evidence was discarded: %+v", summary.Calls)
	}
	for _, call := range summary.Calls {
		if call.Verified || call.MatchConfidence != "unmatched" || call.MatchReason != "receipt payload is missing or invalid" {
			t.Errorf("malformed receipt call = %+v, want retained as unverified partial evidence", call)
		}
	}
}

func TestBoundProjectionDropsOversizedEntries(t *testing.T) {
	bounded, dropped := boundProjection(map[string]any{"too_large": string(make([]byte, 4096)), "small": "ok"})
	if len(bounded) != 1 || bounded["small"] != "ok" || dropped != 1 {
		t.Fatalf("bounded projection = %#v, dropped = %d", bounded, dropped)
	}
}
