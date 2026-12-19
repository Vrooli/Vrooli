package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/machineactivity"
	"github.com/vrooli/api-core/operatordecision"
	calv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar"
	calconnect "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/calendar/calendar_v1connect"
	"google.golang.org/protobuf/proto"

	sourceintakeH "personal-planner/handlers/sourceintake"
	"personal-planner/internal/sourceintake"
)

const activityWebhookSecret = "fixture-activity-secret"

// The installation owner signs in as activity-owner; the OS owner binding and
// that sign-in share one canonical owner, so both open the same workspace.
const activityOwnerBindings = `[` +
	`{"source":"personal_local","subject":"personal-planner:local-owner","canonical_subject":"activity-fixture-owner","resources":["personal-planner"]},` +
	`{"source":"scenario_authenticator","subject":"activity-owner","canonical_subject":"activity-fixture-owner","resources":["personal-planner"]}]`

// [REQ:PLAN-P1-007]
func TestMachineActivityIsLiveFYIThatNeverCounts(t *testing.T) {
	t.Setenv("VROOLI_EVENTS_WEBHOOK_SECRET", activityWebhookSecret)
	t.Setenv("VROOLI_AUTH_OWNER_BINDINGS", activityOwnerBindings)
	t.Setenv("VROOLI_SCENARIO", "personal-planner")
	t.Setenv("API_PORT", "")
	key, keysURL := workspaceSigningFixture(t)
	config, err := plannerAuthentication(func(k string) string {
		switch k {
		case "VROOLI_AUTH_SCENARIO_JWKS_URL":
			return keysURL
		case "VROOLI_AUTH_OWNER_BINDINGS":
			return activityOwnerBindings
		case "VROOLI_SCENARIO":
			return "personal-planner"
		}
		return ""
	})
	require.NoError(t, err)
	now := time.Now().UTC()
	owner := workspaceJWT(t, key, "activity-owner", testAudience, now.Add(time.Hour))
	guest := workspaceJWT(t, key, "activity-guest", testAudience, now.Add(time.Hour))
	server, stop := openWorkspaceRuntime(t, t.TempDir(), config)
	t.Cleanup(stop)
	root := sourceintakeH.Root
	calendar := calconnect.NewCalendarServiceClient(server.Client(), server.URL)

	// Capabilities list the live activity sources from the registry.
	var capabilities []sourceintake.Capability
	sourceCall(t, server, http.MethodGet, root+"/capabilities", owner, nil, http.StatusOK, &capabilities)
	live := map[string]string{}
	for _, capability := range capabilities {
		if capability.Activity != nil {
			require.True(t, capability.Live)
			live[capability.ID] = capability.Activity.EventType
		}
	}
	require.Equal(t, "image_tools.activity.v1", live[sourceintake.ImageToolsSource])
	require.Contains(t, live, sourceintake.StorageManagerSource)
	require.Equal(t, "agent_manager.activity.v1", live[sourceintake.AgentManagerSource])
	sourceCall(t, server, http.MethodGet, root+"/capabilities", guest, nil, http.StatusOK, nil)

	date := now.Format("2006-01-02")
	day := func(token string) *calv1.ListTodayAllocationsResponse {
		t.Helper()
		response, err := calendar.ListTodayAllocations(t.Context(), workspaceRequest(&calv1.ListTodayAllocationsRequest{LocalDate: date}, token))
		require.NoError(t, err)
		return response.Msg
	}
	before := day(owner)

	plannedStart := now.Add(-30 * time.Minute).Truncate(time.Second)
	plannedEnd := plannedStart.Add(3 * time.Hour)
	job := func(state machineactivity.State, sequence int64) machineactivity.Activity {
		a := machineactivity.Activity{SchemaVersion: 1, JobID: "job-41", ObjectType: "image_job", Title: "Upscale 40 photos",
			Facts:      machineactivity.Facts{Category: machineactivity.CategoryGeneration, State: state, PlannedStart: &plannedStart, PlannedEnd: &plannedEnd},
			OwnerRoute: "/jobs/job-41", Sequence: sequence, ObservedAt: now.Add(-time.Minute)}
		if state != machineactivity.StateQueued {
			started := plannedStart.Add(time.Minute)
			a.ActualStart = &started
		}
		if state.Finished() {
			ended := now.Add(-time.Minute)
			a.ActualEnd = &ended
		}
		return a
	}

	// Unsigned or wrongly signed deliveries never reach a workspace.
	envelope := activityEnvelope(t, "evt-1", sourceintake.ImageToolsSource, job(machineactivity.StateQueued, 1))
	require.Equal(t, http.StatusUnauthorized, postActivityEvent(t, server.URL, envelope, "sha256=00"))
	// A registered source's signed event is applied in the owner's workspace.
	var handled map[string]any
	require.Equal(t, http.StatusOK, postActivityEvent(t, server.URL, envelope, sign(envelope), &handled))
	require.Equal(t, true, handled["handled"], handled)
	// A source Vrooli Events did not prove settles without being applied.
	unproven := activityEnvelope(t, "evt-u", sourceintake.AgentManagerSource, machineactivity.Activity{SchemaVersion: 1, JobID: "run-9",
		ObjectType: "agent_run", Title: "Forged batch", Facts: machineactivity.Facts{Category: machineactivity.CategoryAgentBatch,
			State: machineactivity.StateQueued, PlannedStart: &plannedStart}, Sequence: 1, ObservedAt: now.Add(-time.Minute)})
	unproven = bytes.Replace(unproven, []byte(`"publisher_verified":true`), []byte(`"publisher_verified":false`), 1)
	var dropped map[string]any
	require.Equal(t, http.StatusOK, postActivityEvent(t, server.URL, unproven, sign(unproven), &dropped))
	require.Equal(t, true, dropped["ignored"], dropped)
	// An unregistered source settles without retry.
	foreign := activityEnvelope(t, "evt-x", "cadence", job(machineactivity.StateQueued, 1))
	var ignored map[string]any
	require.Equal(t, http.StatusOK, postActivityEvent(t, server.URL, foreign, sign(foreign), &ignored))
	require.Equal(t, true, ignored["ignored"], ignored)

	from, to := now.Add(-12*time.Hour), now.Add(12*time.Hour)
	list := func(token string) []sourceintake.Activity {
		t.Helper()
		var items []sourceintake.Activity
		query := url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
		sourceCall(t, server, http.MethodGet, root+"/activity?"+query.Encode(), token, nil, http.StatusOK, &items)
		return items
	}
	items := list(owner)
	require.Len(t, items, 1)
	require.Equal(t, "Upscale 40 photos", items[0].Title)
	require.Equal(t, "Image Tools", items[0].SourceName)
	require.Equal(t, machineactivity.StateQueued, items[0].State)
	require.Empty(t, list(guest), "machine activity belongs only to the installation owner")

	// The state follows the source; an older delivery never rewinds it.
	running := activityEnvelope(t, "evt-2", sourceintake.ImageToolsSource, job(machineactivity.StateRunning, 2))
	require.Equal(t, http.StatusOK, postActivityEvent(t, server.URL, running, sign(running)))
	require.Equal(t, http.StatusOK, postActivityEvent(t, server.URL, envelope, sign(envelope)))
	items = list(owner)
	require.Len(t, items, 1)
	require.Equal(t, machineactivity.StateRunning, items[0].State)

	// The owner can also record activity through the shared intake contract.
	backupStart := now.Add(-2 * time.Hour).Truncate(time.Second)
	backupEnd := backupStart.Add(25 * time.Minute)
	observed := now.Add(-time.Minute)
	backup := sourceintake.Delivery{CommandKey: "backup-fixture", Intent: sourceintake.Intent{SchemaVersion: 1,
		Source: sourceintake.Reference{AppID: sourceintake.StorageManagerSource, ObjectType: "storage_job", ObjectID: "nightly", SourceRevision: "r1", Sequence: 1},
		Title:  "Nightly backup", Kind: sourceintake.KindActivity, Attention: "none", ObservedAt: &observed,
		Activity: &machineactivity.Facts{Category: machineactivity.CategoryBackup, State: machineactivity.StateDone, Detail: "1.4 GB",
			PlannedStart: &backupStart, ActualStart: &backupStart, ActualEnd: &backupEnd}}}
	var recorded sourceintake.Entry
	sourceCall(t, server, http.MethodPost, root+"/intents", owner, backup, http.StatusOK, &recorded)
	require.Equal(t, sourceintake.ActivityState, recorded.State)
	require.Empty(t, recorded.WorkItemID)
	// Activity cannot be previewed or reserved.
	sourceCall(t, server, http.MethodPost, root+"/intents/"+recorded.ID+"/preview", owner,
		sourceintake.Placement{Date: date, Start: 600}, http.StatusNotFound, nil)
	require.Len(t, list(owner), 2)
	var reviews []sourceintake.Entry
	sourceCall(t, server, http.MethodGet, root+"/intents?source="+sourceintake.StorageManagerSource, owner, nil, http.StatusOK, &reviews)
	require.Empty(t, reviews, "activity never appears as schedulable source work")

	// "Tell me when it ends" is the owner's choice and survives source updates.
	var watched sourceintake.Activity
	require.Equal(t, http.StatusOK, putJSON(t, server.URL+root+"/activity/"+items[0].ID+"/watch", owner,
		sourceintake.ActivityWatch{NotifyWhenDone: true}, &watched))
	require.True(t, watched.NotifyWhenDone)
	require.Equal(t, http.StatusNotFound, putJSON(t, server.URL+root+"/activity/"+items[0].ID+"/watch", guest,
		sourceintake.ActivityWatch{NotifyWhenDone: true}, nil))
	done := activityEnvelope(t, "evt-3", sourceintake.ImageToolsSource, job(machineactivity.StateDone, 3))
	require.Equal(t, http.StatusOK, postActivityEvent(t, server.URL, done, sign(done)))
	var finished sourceintake.Activity
	sourceCall(t, server, http.MethodGet, root+"/activity/"+items[0].ID, owner, nil, http.StatusOK, &finished)
	require.Equal(t, machineactivity.StateDone, finished.State)
	require.True(t, finished.NotifyWhenDone)
	// The owner route opens in Image Tools when this host can resolve it.
	if finished.OpenURL != "" {
		require.Regexp(t, `^https?://[^/]+/jobs/job-41$`, finished.OpenURL)
	}

	// FYI never counts: the day's capacity and plan are unchanged.
	after := day(owner)
	require.True(t, proto.Equal(before, after), "capacity changed:\nbefore %v\nafter  %v", before, after)
}

func activityEnvelope(t *testing.T, eventID, source string, a machineactivity.Activity) []byte {
	t.Helper()
	payload, err := a.Payload()
	require.NoError(t, err)
	raw, err := json.Marshal(map[string]any{"event_id": eventID, "event_type": machineactivity.EventType(source),
		"source_scenario": source, "payload": payload, "delivered_at": time.Now().UTC().Format(time.RFC3339), "publisher_verified": true})
	require.NoError(t, err)
	return raw
}

func sign(body []byte) string {
	mac := hmac.New(sha256.New, []byte(activityWebhookSecret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func postActivityEvent(t *testing.T, base string, body []byte, signature string, target ...any) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+sourceintakeH.ActivityEventsPath, bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(operatordecision.SignatureHeader, signature)
	return doJSON(t, req, target...)
}

func putJSON(t *testing.T, endpoint, token string, input any, target any) int {
	t.Helper()
	raw, err := json.Marshal(input)
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, endpoint, bytes.NewReader(raw))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if target == nil {
		return doJSON(t, req)
	}
	return doJSON(t, req, target)
}

func doJSON(t *testing.T, req *http.Request, target ...any) int {
	t.Helper()
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	if len(target) == 1 && target[0] != nil && resp.StatusCode == http.StatusOK {
		require.NoError(t, json.Unmarshal(body, target[0]), fmt.Sprintf("%s", body))
	}
	return resp.StatusCode
}
