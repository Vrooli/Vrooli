package sourceintake

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/api-core/schedule"

	d "personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

const testSecret = "receiver-secret"

type fakeWorkspaces struct {
	calls int
	key   string
	err   error
}

func (f *fakeWorkspaces) WithBackgroundWorkspace(_ context.Context, key string, _ func(*database.RoutedDB) error) error {
	f.calls++
	f.key = key
	return f.err
}

// envelope is a delivery whose source Vrooli Events proved.
func envelope(t *testing.T, source, eventType string, payload any) []byte {
	t.Helper()
	return deliveryBody(t, source, eventType, payload, true)
}

// deliveryBody builds a delivery; an unproven one omits publisher_verified,
// exactly as Vrooli Events sends it.
func deliveryBody(t *testing.T, source, eventType string, payload any, verified bool) []byte {
	t.Helper()
	body := map[string]any{"event_id": "evt-1", "event_type": eventType, "source_scenario": source, "payload": payload}
	if verified {
		body["publisher_verified"] = true
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func signed(body []byte) string {
	mac := hmac.New(sha256.New, []byte(testSecret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func validPayload(t *testing.T) map[string]any {
	t.Helper()
	start := time.Now().UTC().Add(-time.Hour)
	a := machineactivity.Activity{SchemaVersion: 1, JobID: "job-1", ObjectType: "image_job", Title: "Upscale",
		Facts:    machineactivity.Facts{Category: machineactivity.CategoryGeneration, State: machineactivity.StateRunning, PlannedStart: &start, ActualStart: &start},
		Sequence: 1, ObservedAt: time.Now().UTC().Add(-time.Minute)}
	payload, err := a.Payload()
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

// validAgentRun is a scheduled agent batch as Agent Manager reports it.
func validAgentRun(t *testing.T) map[string]any {
	t.Helper()
	start := time.Now().UTC().Add(-10 * time.Minute)
	a := machineactivity.Activity{SchemaVersion: 1, JobID: "run-1", ObjectType: "agent_run", Title: "Agent batch nightly",
		Facts:      machineactivity.Facts{Category: machineactivity.CategoryAgentBatch, State: machineactivity.StateRunning, ActualStart: &start},
		OwnerRoute: "/runs/run-1", Sequence: 1, ObservedAt: time.Now().UTC().Add(-time.Minute)}
	payload, err := a.Payload()
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func serve(r *ActivityReceiver, body []byte, signature string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodPost, ActivityEventsPath, bytes.NewReader(body))
	req.Header.Set(operatordecision.SignatureHeader, signature)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestActivityReceiverSettlesOrRetriesEachOutcome(t *testing.T) {
	image := machineactivity.EventType(d.ImageToolsSource)
	cases := []struct {
		name      string
		body      func(*testing.T) []byte
		signature func([]byte) string
		storeErr  error
		status    int
		ignored   bool
		stored    bool
	}{
		{"bad signature", func(t *testing.T) []byte { return envelope(t, d.ImageToolsSource, image, validPayload(t)) }, func([]byte) string { return "sha256=00" }, nil, http.StatusUnauthorized, false, false},
		{"unregistered source", func(t *testing.T) []byte { return envelope(t, "cadence", "cadence.activity.v1", validPayload(t)) }, signed, nil, http.StatusOK, true, false},
		{"wrong event type", func(t *testing.T) []byte {
			return envelope(t, d.ImageToolsSource, "image_tools.notification.v1", validPayload(t))
		}, signed, nil, http.StatusOK, true, false},
		{"invalid observation", func(t *testing.T) []byte {
			return envelope(t, d.ImageToolsSource, image, map[string]any{"schemaVersion": 1, "jobId": "x"})
		}, signed, nil, http.StatusOK, true, false},
		{"unproven agent-manager event is dropped", func(t *testing.T) []byte {
			return deliveryBody(t, d.AgentManagerSource, machineactivity.EventType(d.AgentManagerSource), validAgentRun(t), false)
		}, signed, nil, http.StatusOK, true, false},
		{"unproven image-tools event is dropped", func(t *testing.T) []byte { return deliveryBody(t, d.ImageToolsSource, image, validPayload(t), false) }, signed, nil, http.StatusOK, true, false},
		{"proven agent-manager event is stored", func(t *testing.T) []byte {
			return envelope(t, d.AgentManagerSource, machineactivity.EventType(d.AgentManagerSource), validAgentRun(t))
		}, signed, nil, http.StatusOK, false, true},
		{"owner never opened Planner", func(t *testing.T) []byte { return envelope(t, d.ImageToolsSource, image, validPayload(t)) }, signed, workspaceaccess.ErrWorkspaceMissing, http.StatusOK, true, true},
		{"conflicting sequence", func(t *testing.T) []byte { return envelope(t, d.ImageToolsSource, image, validPayload(t)) }, signed, d.ErrConflict, http.StatusOK, true, true},
		{"storage failure is retried", func(t *testing.T) []byte { return envelope(t, d.ImageToolsSource, image, validPayload(t)) }, signed, errors.New("disk full"), http.StatusInternalServerError, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workspaces := &fakeWorkspaces{err: tc.storeErr}
			r := &ActivityReceiver{Secret: func() string { return testSecret }, Workspaces: workspaces, OwnerKey: "owner-key", Clock: schedule.System()}
			body := tc.body(t)
			status, out := serve(r, body, tc.signature(body))
			if status != tc.status || (out["ignored"] == true) != tc.ignored || (workspaces.calls > 0) != tc.stored {
				t.Fatalf("status=%d out=%v calls=%d", status, out, workspaces.calls)
			}
			if tc.stored && workspaces.key != "owner-key" {
				t.Fatalf("delivered to workspace %q", workspaces.key)
			}
		})
	}
}

func TestActivitySubscriptionCoversEverySource(t *testing.T) {
	sub := ActivitySubscription(" http://127.0.0.1:1" + ActivityEventsPath + " ")
	if sub.EventPattern != machineactivity.EventPattern || sub.DeliveryType != "webhook" || !sub.Enabled ||
		sub.DeliveryTarget != "http://127.0.0.1:1"+ActivityEventsPath || sub.OwnerScenario != "personal-planner" {
		t.Fatalf("subscription = %+v", sub)
	}
}
