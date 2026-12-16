package agentaccess

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/vrooli/browser-automation-studio/automation/driver"
	"github.com/vrooli/browser-automation-studio/internal/sessionpermission"
)

func TestManagedQualificationLive(t *testing.T) {
	endpoint := os.Getenv("BAS_QUALIFICATION_DRIVER_URL")
	if endpoint == "" {
		t.Skip("set BAS_QUALIFICATION_DRIVER_URL to a running local Playwright driver")
	}
	client, err := driver.NewClientWithURL(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	q := NewManagedCapabilityReporter(client, DriverTransferBudget{Client: client})
	reports, err := q.BackendReports(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].EvidenceID == "" || !sessionpermission.NegotiateCapabilities(reports, []sessionpermission.Capability{sessionpermission.CapabilityObserve, sessionpermission.CapabilityControl, sessionpermission.CapabilityAccessibilityTree, sessionpermission.CapabilityByteBudget})[0].Accepted {
		t.Fatalf("unqualified: %+v", reports)
	}
	again, err := q.BackendReports(context.Background())
	if err != nil || len(again) != 1 || again[0].EvidenceID != reports[0].EvidenceID {
		t.Fatalf("receipt not retained: %+v %v", again, err)
	}
	t.Logf("qualified managed session %s", reports[0].EvidenceID)
}

func TestManagedQualificationRequiresPositiveMeasurementAndCleanup(t *testing.T) {
	for _, tc := range []struct {
		name         string
		measured     int
		closed, pass bool
	}{
		{"no measurement", 0, true, false}, {"close failed", 64, false, false}, {"qualified", 64, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var starts, closes atomic.Int32
			var execution, target string
			mux := http.NewServeMux()
			mux.HandleFunc("POST /session/start", func(w http.ResponseWriter, r *http.Request) {
				starts.Add(1)
				var body driver.CreateSessionRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Options.ReuseMode != "fresh" {
					t.Errorf("expected fresh probe: %v", err)
				}
				execution = body.ExecutionID
				fmt.Fprint(w, `{"session_id":"session","lease_id":"lease","active_page_id":"page"}`)
			})
			mux.HandleFunc("POST /session/session/record/navigate", func(w http.ResponseWriter, r *http.Request) {
				var body driver.NavigateRequest
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				target = body.URL
				json.NewEncoder(w).Encode(driver.NavigateResponse{DriverPageID: "page", URL: body.URL, Title: execution, Screenshot: "image"})
			})
			mux.HandleFunc("GET /session/session/record/navigation-state", func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(driver.NavigationStateResponse{URL: target, Title: execution})
			})
			mux.HandleFunc("GET /session/session/status", func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("execution_id") != execution || r.URL.Query().Get("lease_id") != "lease" {
					t.Error("wrong lease")
				}
				fmt.Fprintf(w, `{"transfer_bytes":%d,"transfer_errors":0}`, tc.measured)
			})
			mux.HandleFunc("POST /session/session/close", func(w http.ResponseWriter, r *http.Request) {
				closes.Add(1)
				fmt.Fprintf(w, `{"success":%t}`, tc.closed)
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			client, err := driver.NewClientWithURL(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			q := NewManagedCapabilityReporter(client, DriverTransferBudget{Client: client})
			for range 2 {
				reports, err := q.BackendReports(context.Background())
				if (err == nil) != tc.pass || (len(reports) == 1) != tc.pass {
					t.Fatalf("reports=%v err=%v", reports, err)
				}
			}
			if starts.Load() != 1 || closes.Load() != 1 {
				t.Fatalf("started %d, closed %d", starts.Load(), closes.Load())
			}
		})
	}
}
