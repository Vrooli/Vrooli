package driver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
)

func TestBuildInstructionPayloadRejectsMissingTypedAction(t *testing.T) {
	_, err := buildInstructionPayload(contracts.CompiledInstruction{NodeID: "missing-action"})
	require.EqualError(t, err, "instruction missing-action has no typed action")
}

func TestBuildInstructionPayloadUsesTypedActionOnly(t *testing.T) {
	payload, err := buildInstructionPayload(contracts.CompiledInstruction{
		Index:  3,
		NodeID: "click-save",
		Action: &basactions.ActionDefinition{
			Type: basactions.ActionType_ACTION_TYPE_CLICK,
			Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{
				Selector: "[data-testid=save]",
			}},
		},
	})
	require.NoError(t, err)

	instruction, ok := payload["instruction"].(map[string]any)
	require.True(t, ok)
	require.NotContains(t, instruction, "type")
	require.NotContains(t, instruction, "params")
	var action map[string]any
	require.NoError(t, json.Unmarshal(instruction["action"].(json.RawMessage), &action))
	require.Equal(t, float64(2), action["type"])
}

func TestBuildInstructionPayloadPreservesTypedActionVariants(t *testing.T) {
	for _, tc := range []struct {
		name       string
		action     *basactions.ActionDefinition
		payloadKey string
	}{
		{
			name: "navigate",
			action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{
				Navigate: &basactions.NavigateParams{Url: "https://example.test"},
			}},
			payloadKey: "navigate",
		},
		{
			name: "input",
			action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_INPUT, Params: &basactions.ActionDefinition_Input{
				Input: &basactions.InputParams{Selector: "#email", Value: "a@example.test"},
			}},
			payloadKey: "input",
		},
		{
			name: "subflow",
			action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_SUBFLOW, Params: &basactions.ActionDefinition_Subflow{
				Subflow: &basactions.SubflowParams{Target: &basactions.SubflowParams_WorkflowPath{WorkflowPath: "actions/login.json"}},
			}},
			payloadKey: "subflow",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := buildInstructionPayload(contracts.CompiledInstruction{NodeID: tc.name, Action: tc.action})
			require.NoError(t, err)
			instruction := payload["instruction"].(map[string]any)
			var action map[string]any
			require.NoError(t, json.Unmarshal(instruction["action"].(json.RawMessage), &action))
			require.Contains(t, action, tc.payloadKey)
			require.NotContains(t, instruction, "type")
			require.NotContains(t, instruction, "params")
		})
	}
}

func TestUpdateStreamSettingsPreservesFractionalCurrentFPS(t *testing.T) {
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/session/session/record/stream-settings", r.URL.Path)
		_, _ = w.Write([]byte(`{"session_id":"session","quality":65,"fps":30,"current_fps":22.28,"scale":"css","is_streaming":true}`))
	}))

	client, err := NewClientWithURL(server.URL)
	require.NoError(t, err)
	response, err := client.UpdateStreamSettings(context.Background(), "session", "owner", "lease", &UpdateStreamSettingsRequest{})
	require.NoError(t, err)
	assert.InDelta(t, 22.28, response.CurrentFPS, 0.001)
}

func TestRecordingPullTransportRequiresMatchingAcknowledgement(t *testing.T) {
	for _, response := range []string{`{}`, `{"entry_ids":["different"]}`, `{"entry_ids":["entry"]}`} {
		t.Run(response, func(t *testing.T) {
			server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "/session/session/record/actions/ack", r.URL.Path)
				var request struct {
					EntryIDs    []string `json:"entry_ids"`
					ExecutionID string   `json:"execution_id"`
					LeaseID     string   `json:"lease_id"`
				}
				require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
				require.Equal(t, []string{"entry"}, request.EntryIDs)
				assert.Equal(t, "owner", request.ExecutionID)
				assert.Equal(t, "lease", request.LeaseID)
				_, _ = w.Write([]byte(response))
			}))
			client, err := NewClientWithURL(server.URL)
			require.NoError(t, err)
			err = client.AcknowledgeRecordedActions(context.Background(), "session", "owner", "lease", []string{"entry"})
			if response == `{"entry_ids":["entry"]}` {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestRecordingPullRejectsMalformedTimelineWithoutDestructiveRead(t *testing.T) {
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Empty(t, r.URL.RawQuery)
		_, _ = w.Write([]byte(`{"session_id":"session","entries":[{"id":"entry","unknown_field":1}]}`))
	}))
	client, err := NewClientWithURL(server.URL)
	require.NoError(t, err)
	_, err = client.GetRecordedActions(context.Background(), "session", "execution", "lease")
	require.ErrorContains(t, err, "invalid typed driver response")
}

func TestRecordingPullRetainsTypedCanonicalEntries(t *testing.T) {
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"session_id":"session","count":1,"entries":[{"timestamp":"2026-09-24T12:00:02Z","id":"00000000-0000-4000-8000-000000000001","sequenceNum":5,"action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#go"}},"telemetry":{}}]}`))
	}))
	client, err := NewClientWithURL(server.URL)
	require.NoError(t, err)
	response, err := client.GetRecordedActions(context.Background(), "session", "execution", "lease")
	require.NoError(t, err)
	require.Len(t, response.Entries, 1)
	assert.Equal(t, "00000000-0000-4000-8000-000000000001", response.Entries[0].GetId())
	assert.Equal(t, int32(5), response.Entries[0].GetSequenceNum())
	assert.Equal(t, "#go", response.Entries[0].GetAction().GetClick().GetSelector())
	require.EqualValues(t, 1, response.Count)
}

func TestRecordingCommandsRejectMissingOwnershipBeforeHTTP(t *testing.T) {
	calls := 0
	srv := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(http.StatusOK) }))
	client, err := NewClientWithURL(srv.URL, WithoutCircuitBreaker())
	require.NoError(t, err)
	for _, identity := range [][2]string{{"", "lease"}, {"owner", " "}} {
		_, err = client.StartRecording(context.Background(), "session", identity[0], identity[1], &StartRecordingRequest{})
		require.Error(t, err)
		_, err = client.StopRecording(context.Background(), "session", identity[0], identity[1])
		require.Error(t, err)
		err = client.AcknowledgeRecordedActions(context.Background(), "session", identity[0], identity[1], []string{"entry"})
		require.Error(t, err)
	}
	_, err = client.StartRecording(context.Background(), "session", "owner", "lease", nil)
	require.Error(t, err)
	require.Zero(t, calls)
}

func TestInputRejectsInvalidEnvelopesBeforeHTTP(t *testing.T) {
	calls := 0
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(http.StatusOK) }))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)
	for _, identity := range [][2]string{{"", "lease"}, {"owner", " "}} {
		_, err := client.ForwardInput(context.Background(), "s", identity[0], identity[1], []byte(`{"type":"pointer"}`))
		require.Error(t, err)
	}
	for _, body := range []string{"null", "[]", "invalid"} {
		_, err := client.ForwardInput(context.Background(), "s", "owner", "lease", []byte(body))
		require.Error(t, err)
	}
	require.Zero(t, calls)
}

func TestNavigationCommandsRejectUnownedOrUnsupportedRequestsBeforeHTTP(t *testing.T) {
	calls := make(chan struct{}, 8)
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls <- struct{}{}; w.WriteHeader(200) }))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)
	for _, identity := range [][2]string{{"", "lease"}, {"owner", " "}} {
		_, err = client.Navigate(context.Background(), "session", identity[0], identity[1], &NavigateRequest{URL: "https://fixture.test"})
		require.Error(t, err)
		_, err = client.NavigateHistory(context.Background(), "session", identity[0], identity[1], HistoryReload, &HistoryNavigationRequest{})
		require.Error(t, err)
	}
	_, err = client.Navigate(context.Background(), "session", "owner", "lease", nil)
	require.Error(t, err)
	_, err = client.NavigateHistory(context.Background(), "session", "owner", "lease", HistoryBack, nil)
	require.Error(t, err)
	_, err = client.NavigateHistory(context.Background(), "session", "owner", "lease", "../../close", &HistoryNavigationRequest{})
	require.ErrorContains(t, err, "unsupported history navigation")
	require.Empty(t, calls)
}

// [REQ:BAS-RH-J03] Successful navigation needs an explicit browser page receipt.
func TestNavigationCommandsRequirePageReceipt(t *testing.T) {
	for _, operation := range []HistoryNavigation{"navigate", HistoryReload, HistoryBack, HistoryForward} {
		for _, pageID := range []string{"", "  ", "registered-page"} {
			t.Run(string(operation)+"/"+pageID, func(t *testing.T) {
				server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					_ = json.NewEncoder(w).Encode(map[string]string{"url": "https://fixture.test", "driver_page_id": pageID})
				}))
				client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
				require.NoError(t, err)
				var received string
				if operation == "navigate" {
					var receipt *NavigateResponse
					receipt, err = client.Navigate(context.Background(), "session", "owner", "lease", &NavigateRequest{URL: "https://fixture.test"})
					if receipt != nil {
						received = receipt.DriverPageID
					}
				} else {
					var receipt *HistoryNavigationResponse
					receipt, err = client.NavigateHistory(context.Background(), "session", "owner", "lease", operation, &HistoryNavigationRequest{})
					if receipt != nil {
						received = receipt.DriverPageID
					}
				}
				if pageID == "registered-page" {
					require.NoError(t, err)
					require.Equal(t, pageID, received)
				} else {
					require.ErrorContains(t, err, "without a browser page identity")
				}
			})
		}
	}
}

func TestCreatePageRequiresCompletedIdentityReceipt(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		pageID  string
		success bool
	}{
		{"created", http.StatusCreated, "created-page", true},
		{"accepted is incomplete", http.StatusAccepted, "created-page", false},
		{"missing identity", http.StatusCreated, "", false},
		{"failed", http.StatusServiceUnavailable, "created-page", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]string{"driver_page_id": tc.pageID, "url": "https://fixture.test"})
			}))
			client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
			require.NoError(t, err)
			receipt, err := client.CreatePage(context.Background(), "session", "owner", "lease", "https://fixture.test")
			if tc.success {
				require.NoError(t, err)
				require.Equal(t, tc.pageID, receipt.DriverPageID)
			} else {
				require.Error(t, err)
				require.Nil(t, receipt)
			}
		})
	}
}

func TestCreatePopupPageCarriesExactOpenerIdentity(t *testing.T) {
	var payload map[string]string
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode popup create request: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"driver_page_id": "popup", "url": "https://popup.test"})
	}))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)
	receipt, err := client.CreatePopupPage(context.Background(), "session", "owner", "lease", "https://popup.test", "opener-page")
	require.NoError(t, err)
	require.Equal(t, "popup", receipt.DriverPageID)
	require.Equal(t, map[string]string{
		"url": "https://popup.test", "execution_id": "owner", "lease_id": "lease", "opener_driver_page_id": "opener-page",
	}, payload)
}

// [REQ:BAS-RH-J05] A successful HTTP status cannot admit an unusable preview.
func TestGetFrameRejectsInvalidReceipts(t *testing.T) {
	for _, tc := range []struct {
		field string
		value any
	}{
		{"image", ""},
		{"mime", ""},
		{"mime", "image/png"},
		{"width", 0},
		{"height", -1},
		{"captured_at", ""},
		{"session_id", "different"},
		{"content_hash", ""},
	} {
		t.Run(tc.field+"_"+fmt.Sprint(tc.value), func(t *testing.T) {
			frame := map[string]any{"session_id": "preview", "image": "data:image/jpeg;base64,/9j/2Q==", "mime": "image/jpeg", "width": 640, "height": 480, "captured_at": "2026-09-23T03:00:00Z", "content_hash": "fixture-hash"}
			frame[tc.field] = tc.value
			server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(frame) }))
			client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
			require.NoError(t, err)
			result, err := client.GetFrame(context.Background(), "preview", "execution", "lease", "")
			require.Error(t, err)
			assert.Nil(t, result)
		})
	}
}

func TestFrameAndScreenshotRoutesBindImmutableLease(t *testing.T) {
	var screenshotBody map[string]any
	var frameQuery url.Values
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session/owned/record/screenshot":
			require.NoError(t, json.NewDecoder(r.Body).Decode(&screenshotBody))
			_, _ = w.Write([]byte(`{"session_id":"owned","screenshot":"data:image/png;base64,aQ=="}`))
		case "/session/owned/record/frame":
			frameQuery = r.URL.Query()
			_, _ = w.Write([]byte(`{"session_id":"owned","image":"data:image/jpeg;base64,aQ==","mime":"image/jpeg","width":1,"height":1,"captured_at":"now","content_hash":"hash"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)
	_, err = client.CaptureScreenshot(context.Background(), "owned", "exec-owner", "lease-exact", &CaptureScreenshotRequest{Format: "png"})
	require.NoError(t, err)
	_, err = client.GetFrame(context.Background(), "owned", "exec-owner", "lease-exact", "page_id=page-1")
	require.NoError(t, err)
	assert.Equal(t, "exec-owner", screenshotBody["execution_id"])
	assert.Equal(t, "lease-exact", screenshotBody["lease_id"])
	assert.Equal(t, "exec-owner", frameQuery.Get("execution_id"))
	assert.Equal(t, "lease-exact", frameQuery.Get("lease_id"))
	assert.Equal(t, "page-1", frameQuery.Get("page_id"))
}

func TestRecordingReadRoutesBindImmutableLease(t *testing.T) {
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "execution-owner", r.Header.Get(SessionExecutionHeader))
		assert.Equal(t, "lease-exact", r.Header.Get(SessionLeaseHeader))
		switch r.URL.Path {
		case "/session/owned/record/status":
			_, _ = w.Write([]byte(`{"session_id":"owned","is_recording":false,"action_count":0}`))
		case "/session/owned/record/actions":
			_, _ = w.Write([]byte(`{"session_id":"owned","entries":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)
	_, err = client.GetRecordingStatus(context.Background(), "owned", "execution-owner", "lease-exact")
	require.NoError(t, err)
	_, err = client.GetRecordedActions(context.Background(), "owned", "execution-owner", "lease-exact")
	require.NoError(t, err)
}

func TestRecordingPullRejectsDuplicateObservationIDs(t *testing.T) {
	const entry = `{"id":"59287979-d95f-4b34-9056-d48d77a91c1a","timestamp":"2099-11-17T15:00:00Z","sequenceNum":1,"action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#save"}}}`
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		_, _ = w.Write([]byte(`{"session_id":"session","count":2,"entries":[` + entry + `,` + entry + `]}`))
	}))
	client, err := NewClientWithURL(server.URL)
	require.NoError(t, err)
	_, err = client.GetRecordedActions(t.Context(), "session", "execution", "lease")
	require.ErrorContains(t, err, "duplicate entry")
}

func TestNavigationHistoryOrdersVisitsAndReportsUnavailableDestinations(t *testing.T) {
	stack := NavigationStackResponse{
		BackStack:    []NavigationStackEntry{{EntryID: "2"}, {EntryID: "1"}},
		Current:      &NavigationStackEntry{EntryID: "3"},
		ForwardStack: []NavigationStackEntry{{EntryID: "4"}, {EntryID: "5"}},
	}
	history, err := stack.NavigationHistory()
	require.NoError(t, err)
	require.Equal(t, 2, history.CurrentIndex)
	for i, entry := range history.Entries {
		require.Equal(t, fmt.Sprint(i+1), entry.ID)
	}
	require.Len(t, history.Entries, 5)
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session/session/record/traverse":
			var req HistoryNavigationRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&req))
			assert.Equal(t, "5", req.EntryID)
			http.Error(w, `{"error":"NAVIGATION_UNAVAILABLE"}`, 409)
		case "/session/session/record/go-back":
			http.Error(w, `{"error":"CANNOT_GO_BACK"}`, 400)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	client, err := NewClientWithURL(server.URL, WithoutCircuitBreaker())
	require.NoError(t, err)
	_, err = client.NavigateHistory(context.Background(), "session", "owner", "lease", HistoryTraverse, &HistoryNavigationRequest{EntryID: "5"})
	require.ErrorIs(t, err, ErrNavigationUnavailable)
	_, err = client.NavigateHistory(context.Background(), "session", "owner", "lease", HistoryBack, &HistoryNavigationRequest{})
	require.ErrorIs(t, err, ErrNavigationUnavailable)
}
