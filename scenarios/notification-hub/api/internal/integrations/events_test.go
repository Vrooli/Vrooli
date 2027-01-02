package integrations

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"notification-hub/internal/hub"
	"notification-hub/internal/modules"
	"notification-hub/internal/testutil/hubtest"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	apiidentity "github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	"notification-hub/internal/identity"
)

// asyncWait bounds how long a test waits for the Service's background worker. It
// only matters when something is wrong: a wait ends the moment its condition
// holds, so the bound is generous enough that a starved machine is never read as
// a failure.
const asyncWait = 30 * time.Second

// [REQ:NOTIFICA-P1-003]
func TestEventWebhookAcceptsDurableEventsPayload(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-1","event_type":"job.completed.v1","source_scenario":"worker","payload":{"title":"Job complete","body":"done","sensitivity_label":"public"}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/events", bytes.NewReader(body))
	req.Header.Set("X-Vrooli-Events-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Vrooli-Events-Event-ID", "evt-1")
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, req)
	require.Equal(t, http.StatusAccepted, recorder.Code)
	var response map[string]string
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, "evt-1", response["event_id"])
}

func TestEventWebhookRejectsProducerOwnedCopy(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-copy","event_type":"incident.opened.v1","title":"producer copy","payload":{"severity":"critical"}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/events", bytes.NewReader(body))
	req.Header.Set("X-Vrooli-Events-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, req)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.Contains(t, recorder.Body.String(), ErrProducerOwnedCopy.Error())
}

func TestEventWebhookRecordsCriticalUnroutableDeliveryAttempt(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-critical-host","event_type":"incident.opened.v1","source_scenario":"vrooli-autoheal","payload":{"incident_id":"inc-host","severity":"critical","status":"open","source_check_id":"host-kernel-module-drift"}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/events", bytes.NewReader(body))
	req.Header.Set("X-Vrooli-Events-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Vrooli-Events-Event-ID", "evt-critical-host")
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, req)
	require.Equal(t, http.StatusAccepted, recorder.Code)
	var response map[string]string
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Eventually(t, func() bool {
		var outcome, reason, sensitivity string
		err := db.QueryRowContext(context.Background(), `SELECT a.outcome, a.reason, n.sensitivity_label FROM delivery_attempts a JOIN notifications n ON n.id = a.notification_id WHERE n.idempotency_key = ?`, "evt-critical-host").Scan(&outcome, &reason, &sensitivity)
		return err == nil && outcome == "unroutable" && reason != "" && sensitivity == "critical"
	}, asyncWait, 10*time.Millisecond)
}

func TestEventWebhookCreatesDurableApprovalAskForRemediationFactEvent(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-approval-ask","event_type":"incident.remediation_approval_requested.v1","source_scenario":"vrooli-autoheal","payload":{"incident_id":"inc-approval","incident_title":"Kernel module drift","severity":"critical","status":"open","message":"operator review required","candidate_id":"candidate-1","candidate_title":"Review coupling"}}`)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/events", bytes.NewReader(body))
	req.Header.Set("X-Vrooli-Events-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Vrooli-Events-Event-ID", "evt-approval-ask")
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, req)
	require.Equal(t, http.StatusAccepted, recorder.Code)
	var response map[string]string
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.NotEmpty(t, response["ask_id"])
	var question, state string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT question, state FROM asks WHERE id = ?`, response["ask_id"]).Scan(&question, &state))
	require.Equal(t, "pending", state)
	require.Contains(t, question, "Review coupling")
	require.NotContains(t, question, "sensitivity_label")
}

func TestEnsureEventSubscriptionIsIdempotent(t *testing.T) {
	var posts int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":1,"name":"notification-hub-events","owner_scenario":"notification-hub","event_pattern":"**","delivery_type":"webhook","delivery_target":"https://hub.test/events","enabled":true}]`))
			return
		}
		posts++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer server.Close()
	require.NoError(t, EnsureEventSubscription(context.Background(), server.URL, "https://hub.test/events", "**"))
	require.Zero(t, posts)
}

func TestEnsureEventSubscriptionReconcilesLegacyPatternWithFullUpdate(t *testing.T) {
	var updateBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":7,"name":"notification-hub-events","owner_scenario":"notification-hub","event_pattern":"incident.*","delivery_type":"webhook","delivery_target":"https://hub.test/events","enabled":true}]`))
			return
		}
		require.Equal(t, http.MethodPut, r.Method)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&updateBody))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	require.NoError(t, EnsureEventSubscription(context.Background(), server.URL, "https://hub.test/events", "incident.**"))
	require.Equal(t, "notification-hub-events", updateBody["name"])
	require.Equal(t, "notification-hub", updateBody["owner_scenario"])
	require.Equal(t, "webhook", updateBody["delivery_type"])
	require.Equal(t, "incident.**", updateBody["event_pattern"])
	require.Equal(t, "https://hub.test/events", updateBody["delivery_target"])
}

func TestEnsureEventSubscriptionReportsUnconfiguredIntegration(t *testing.T) {
	require.ErrorIs(t, EnsureEventSubscription(context.Background(), "", "", ""), ErrEventIntegrationUnconfigured)
}

func TestRenderEventCoversIncidentLifecycleAndFallback(t *testing.T) {
	for _, eventType := range []string{"incident.opened.v1", "incident.severity_changed.v1", "incident.resolved.v1", "unknown.v1"} {
		rendered := RenderEvent(eventType, json.RawMessage(`{"check_id":"host-kernel-module-drift","severity":"critical","message":"driver drift"}`))
		if rendered.Title == "" || rendered.Body == "" || rendered.SensitivityLabel == "" {
			t.Fatalf("%s rendered = %+v", eventType, rendered)
		}
	}
}

func TestRenderEventUsesLiveOperatorTemplateForFacts(t *testing.T) {
	rendered := RenderEventWithTemplates(
		"incident.opened.v1",
		json.RawMessage(`{"check_id":"disk-space","severity":"warning","message":"low disk"}`),
		map[string]EventTemplate{"incident.opened.v1": {Title: "{{severity}}: {{check_id}}", Body: "{{message}}"}},
	)
	require.Equal(t, "warning: disk-space", rendered.Title)
	require.Equal(t, "low disk", rendered.Body)
	require.Equal(t, "sensitive", rendered.SensitivityLabel)
}

func TestOperatorStateRecipientReadsTheOperatorSetting(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	resolve := OperatorStateRecipient()
	if got := resolve(context.Background()); got != "" {
		t.Fatalf("missing state resolved %q", got)
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		t.Fatal(err)
	}
	paths, err := resolver.Resolve(storage.Options{ScenarioID: "vrooli-onboarding"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.StateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.StateDir, "operator-state.json"), []byte(`{"version":"1","updated_at":"now","notifications":{"recipient":" operator@host "}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolve(context.Background()); got != "operator@host" {
		t.Fatalf("resolved %q, want operator@host", got)
	}
}

func signedEventRequest(t *testing.T, secret, eventID string, body []byte) *http.Request {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/events", bytes.NewReader(body))
	req.Header.Set("X-Vrooli-Events-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Vrooli-Events-Event-ID", eventID)
	return req
}

// [REQ:NOTIFICA-P1-003]
func TestEventWebhookFailsClosedUntilTheSecretResolves(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	body := []byte(`{"event_id":"evt-secret","event_type":"incident.opened.v1","source_scenario":"vrooli-autoheal","payload":{"severity":"warning","message":"disk low"}}`)
	secret := ""
	handler := EventWebhookFromSecretSource(service, func() string { return secret }, nil, nil)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, signedEventRequest(t, "stored-secret", "evt-secret", body))
	require.Equal(t, http.StatusUnauthorized, recorder.Code)

	secret = "stored-secret"
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, signedEventRequest(t, "stored-secret", "evt-secret", body))
	require.Equal(t, http.StatusAccepted, recorder.Code)

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, signedEventRequest(t, "wrong-secret", "evt-secret", body))
	require.Equal(t, http.StatusUnauthorized, recorder.Code)
}

func TestResolveEventsWebhookSecretPrefersTheEnvironmentOverride(t *testing.T) {
	secret, err := ResolveEventsWebhookSecret(func(name string) string {
		if name == "VROOLI_EVENTS_WEBHOOK_SECRET" {
			return " override-secret "
		}
		return ""
	})
	require.NoError(t, err)
	require.Equal(t, "override-secret", secret)
}

func TestCachedSecretKeepsTheFirstResolvedValue(t *testing.T) {
	calls := 0
	source := CachedSecret(func() (string, error) {
		calls++
		return "resolved", nil
	}, nil)
	require.Equal(t, "resolved", source())
	require.Equal(t, "resolved", source())
	require.Equal(t, 1, calls)
}

// [REQ:NOTIFICA-P1-003]
func TestEventWebhookTurnsDecisionRequestIntoOneStructuredAsk(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-decision","event_type":"agent_manager.effort.decision_requested.v1","source_scenario":"agent-manager","payload":{"subject":"BAS","question":"Close the goal or re-aim at quality?","options":[{"key":"close","label":"Close the goal"},{"key":"re-aim","label":"Re-aim at quality"}],"recommended":"re-aim","recommendation_reason":"quality gaps remain","default_answer":"re-aim","reversible":true,"deadline":"2030-01-01T00:00:00Z","subject_key":"n3-synthetic:usage-mode-ingestion","correlation":{"decision_id":"BAS-D-065"}}}`)
	handler := EventWebhook(service, secret)

	var askIDs []string
	for i := 0; i < 2; i++ {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, signedEventRequest(t, secret, "evt-decision", body))
		require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
		var response map[string]string
		require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
		require.NotEmpty(t, response["quality_grade"])
		require.Contains(t, response["quality_report"], "missing_big_picture")
		askIDs = append(askIDs, response["ask_id"])
	}
	require.Equal(t, askIDs[0], askIDs[1], "a redelivered event returns the same ask")

	ask, err := service.GetAsk(context.Background(), askIDs[0])
	require.NoError(t, err)
	require.Equal(t, []hub.AskOption{{Key: "close", Label: "Close the goal"}, {Key: "re-aim", Label: "Re-aim at quality"}}, ask.Options)
	require.Equal(t, "re-aim", ask.Recommended)
	require.Equal(t, "re-aim", ask.DefaultAnswer)
	require.True(t, ask.Reversible)
	require.Equal(t, "agent-manager", ask.Source)
	require.Equal(t, "evt-decision", ask.RequesterRef)
	require.Equal(t, "n3-synthetic:usage-mode-ingestion", ask.SubjectKey)
	n, _, err := service.Get(context.Background(), ask.NotificationID)
	require.NoError(t, err)
	require.Equal(t, "Decision needed: BAS", n.Title)
	require.Equal(t, "normal", n.Urgency, "a decision event that names no urgency takes the Hub's default")
	var notifications int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications`).Scan(&notifications))
	require.Equal(t, 1, notifications)
}

func TestDecisionEventRendersAndStoresKitTemplatePage(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	service.SetAttachmentStore(hub.StaticBlobStore(blobstore.NewFilesystemBlobStore(t.TempDir())))
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-template","event_type":"agent_manager.usage_mode.decision_requested.v1","source_scenario":"agent-manager","payload":{"subject":"Usage mode","question":"Choose the usage mode?","options":[{"key":"low","label":"Low power"},{"key":"full","label":"Full power"}],"recommended":"low","subject_key":"usage-mode:runs-out:test","template_name":"usage-mode","template_data":{"meta":{"title":"Usage mode from event"},"options":[{"key":"low","title":"Keep low power"},{"key":"full","title":"Use full power"}]}}}`)
	handler := EventWebhook(service, secret)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, signedEventRequest(t, secret, "evt-template", body))
	require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	var response map[string]string
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	retry := httptest.NewRecorder()
	handler.ServeHTTP(retry, signedEventRequest(t, secret, "evt-template", body))
	require.Equal(t, http.StatusAccepted, retry.Code, retry.Body.String())
	var retryResponse map[string]string
	require.NoError(t, json.Unmarshal(retry.Body.Bytes(), &retryResponse))
	require.Equal(t, response["ask_id"], retryResponse["ask_id"], "redelivery keeps event idempotence")

	ask, err := service.GetAsk(context.Background(), response["ask_id"])
	require.NoError(t, err)
	require.Equal(t, "usage-mode", ask.TemplateName)
	require.Equal(t, "Usage mode from event", ask.TemplateData["meta"].(map[string]any)["title"])
	attachments, err := service.AskAttachments(context.Background(), ask.ID)
	require.NoError(t, err)
	require.Len(t, attachments, 1, "stored ask = %#v", ask)
	require.Equal(t, hub.InlineExplainerName, attachments[0].Name)
	require.Equal(t, hub.AttachmentRoleExplainer, attachments[0].Role)
	page, err := service.ReadAttachmentBlob(context.Background(), attachments[0].SHA256, 3<<20)
	require.NoError(t, err)
	require.Contains(t, string(page), `"title":"Usage mode from event"`)
	require.Contains(t, string(page), `id="hub-data"`)
	var asks, notifications int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&asks))
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications`).Scan(&notifications))
	require.Equal(t, 1, asks)
	require.Equal(t, 1, notifications)
}

func TestDecisionEventRejectsInvalidKitTemplateDataWithoutCreatingAsk(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-template-invalid","event_type":"agent_manager.usage_mode.decision_requested.v1","source_scenario":"agent-manager","payload":{"question":"Choose the usage mode?","options":[{"key":"low","label":"Low power"},{"key":"full","label":"Full power"}],"template_name":"usage-mode","template_data":{"meta":{"title":"Invalid data"},"options":[],"unknown":true}}}`)
	handler := EventWebhook(service, secret)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, signedEventRequest(t, secret, "evt-template-invalid", body))
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	var asks, notifications int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&asks))
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications`).Scan(&notifications))
	require.Zero(t, asks)
	require.Zero(t, notifications)
}

func TestEventWebhookRejectsProviderDecisionEvenWithSharedHMACAndClaimedGatewaySource(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	for _, source := range []string{"ai-gateway", "other-scenario"} {
		t.Run(source, func(t *testing.T) {
			eventID := "provider-rule-digest-v1-" + source
			body := []byte(`{"event_id":"` + eventID + `","event_type":"ai_gateway.provider_decision.decision_requested.v1","source_scenario":"` + source + `","payload":{"subject":"Review provider terms","question":"Approve these exact provider terms?","options":[{"key":"approve","label":"Approve"},{"key":"reject","label":"Reject"}],"recommended":"reject","recommendation_reason":"Approval requires explicit review.","deadline":"2030-01-01T00:00:00Z","provider_decision_context":{"schema_version":1,"canonical_terms_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","scope":"provider_rule"}}}`)
			recorder := httptest.NewRecorder()
			EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, eventID, body))
			require.Equal(t, http.StatusForbidden, recorder.Code, recorder.Body.String())
			require.Contains(t, recorder.Body.String(), "dedicated service identity")
		})
	}
	var count int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&count))
	require.Zero(t, count, "shared-HMAC provider decision events must not create asks")
}

func TestEventWebhookRejectsForgedRootRebaseline(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"forged","event_type":"root.rebaseline.decision_requested.v1","source_scenario":"root-rebaseline","payload":{}}`)
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, "forged", body))
	require.Equal(t, http.StatusForbidden, recorder.Code)
	var count int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&count))
	require.Zero(t, count)
}

type rootRebaselineRealStore struct{ *hub.Service }

func (rootRebaselineRealStore) ResolveRecipient(context.Context) string { return "owner" }

func TestRootRebaselineDurablyBindsTermsAndRefusesChangedRetry(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := rootRebaselineRealStore{hubtest.New(t, database.NewFromPrimary(primary), nil, nil)}
	digest := strings.Repeat("a", 64)
	input := rootRebaselineRequest{Version: 2, Operation: "contract_change", RequesterRef: "root-decision-1", Deadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), CandidateSHA: digest, ServingSHA: digest, WatchdogSHA: digest, BundleSHA: digest, CandidateContract: strings.Repeat("b", 64), ServingContract: digest, Changes: []string{"A state owner changed"}}
	input.Digest = rootTestDigest(input)
	call := func(input rootRebaselineRequest, publish bool) *httptest.ResponseRecorder {
		body, err := json.Marshal(input)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer test")
		rec := httptest.NewRecorder()
		RootRebaselineHandler(service, rootVerifier{rootPrincipal()}, publish).ServeHTTP(rec, req)
		return rec
	}
	first := call(input, true)
	require.Equal(t, http.StatusAccepted, first.Code, first.Body.String())
	require.Equal(t, http.StatusAccepted, call(input, true).Code)
	lookup := call(rootRebaselineRequest{RequesterRef: input.RequesterRef, Digest: input.Digest}, false)
	require.Equal(t, http.StatusOK, lookup.Code, lookup.Body.String())
	require.Contains(t, lookup.Body.String(), `"state":"pending"`)
	input.Changes = []string{"Different state owner"}
	input.Digest = rootTestDigest(input)
	require.Equal(t, http.StatusConflict, call(input, true).Code)
}

func TestRootRebaselineConsumeRequiresHumanAndIsSingleUse(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := rootRebaselineRealStore{hubtest.New(t, database.NewFromPrimary(primary), nil, nil)}
	sha := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, answer, kind, source string
		success, expired           bool
	}{
		{"pending", "", "", "", false, false},
		{"rejected", "reject", "verified_human", "personal_local", false, false},
		{"unverified", "approve", "unknown", "", false, false},
		{"local", "approve", "verified_human", "personal_local", false, false},
		{"expired", "approve", "verified_human", "cloudflare_access", false, true},
		{"human", "approve", "verified_human", "cloudflare_access", true, false},
		{"password", "approve", "verified_human", "scenario_authenticator_step_up", true, false},
		{"human_http", "approve", "verified_human", "cloudflare_access", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := rootRebaselineRequest{Version: 2, Operation: "contract_change", RequesterRef: tc.name, Deadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), CandidateSHA: sha, ServingSHA: sha, WatchdogSHA: sha, BundleSHA: sha, CandidateContract: strings.Repeat("b", 64), ServingContract: sha, Changes: []string{"A state owner changed"}}
			input.Digest = rootTestDigest(input)
			body, err := json.Marshal(input)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer test")
			published := httptest.NewRecorder()
			RootRebaselineHandler(service, rootVerifier{rootPrincipal()}, true).ServeHTTP(published, req)
			require.Equal(t, http.StatusAccepted, published.Code, published.Body.String())
			var response map[string]string
			require.NoError(t, json.Unmarshal(published.Body.Bytes(), &response))
			if tc.answer != "" {
				_, err := service.AnswerAsk(context.Background(), hub.AnswerInput{AskID: response["ask_id"], Actor: "owner", Answer: tc.answer, AnsweredBy: "owner", AnsweredByIdentityKind: tc.kind, AnsweredByIdentitySource: tc.source})
				require.NoError(t, err)
			}
			if tc.expired {
				_, err := primary.ExecContext(context.Background(), `UPDATE asks SET deadline = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), response["ask_id"])
				require.NoError(t, err)
			}
			consume := func(digest string) *httptest.ResponseRecorder {
				body, err := json.Marshal(rootRebaselineRequest{RequesterRef: tc.name, Digest: digest})
				require.NoError(t, err)
				req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
				req.Header.Set("Authorization", "Bearer test")
				rec := httptest.NewRecorder()
				RootRebaselineConsumeHandler(service, rootVerifier{rootPrincipal()}).ServeHTTP(rec, req)
				return rec
			}
			lookup := func() map[string]string {
				body, err := json.Marshal(rootRebaselineRequest{RequesterRef: tc.name, Digest: input.Digest})
				require.NoError(t, err)
				req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
				req.Header.Set("Authorization", "Bearer test")
				rec := httptest.NewRecorder()
				RootRebaselineHandler(service, rootVerifier{rootPrincipal()}, false).ServeHTTP(rec, req)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				var got map[string]string
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
				return got
			}
			require.Empty(t, lookup()["consumed_at"])
			require.Equal(t, http.StatusConflict, consume(strings.Repeat("b", 64)).Code)
			if tc.name == "human" {
				start := make(chan struct{})
				results := make(chan error, 2)
				for i := 0; i < 2; i++ {
					go func() {
						<-start
						_, _, err := service.ConsumeRootRebaseline(context.Background(), tc.name, input.Digest)
						results <- err
					}()
				}
				close(start)
				a, b := <-results, <-results
				require.True(t, (a == nil) != (b == nil), "exactly one concurrent consumer must succeed: %v / %v", a, b)
				require.Equal(t, http.StatusConflict, consume(input.Digest).Code)
				require.NotEmpty(t, lookup()["consumed_at"])
				return
			}
			first := consume(input.Digest)
			if tc.success {
				require.Equal(t, http.StatusOK, first.Code, first.Body.String())
				require.Contains(t, first.Body.String(), `"consumed_at"`)
				var consumed map[string]string
				require.NoError(t, json.Unmarshal(first.Body.Bytes(), &consumed))
				require.Equal(t, consumed["consumed_at"], lookup()["consumed_at"])
				require.Equal(t, http.StatusConflict, consume(input.Digest).Code)
			} else {
				require.Equal(t, http.StatusConflict, first.Code, first.Body.String())
			}
		})
	}
}

func TestEventWebhookRejectsProviderDecisionEventEvenWhenHeaderIdentityMismatches(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"body-id","event_type":"ai_gateway.provider_decision.decision_requested.v1","source_scenario":"ai-gateway","payload":{}}`)
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, "header-id", body))
	require.Equal(t, http.StatusForbidden, recorder.Code)
	require.Contains(t, recorder.Body.String(), "dedicated service identity")
	var count int
	require.NoError(t, database.NewFromPrimary(primary).QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&count))
	require.Zero(t, count)
}

type providerDecisionPublishVerifier struct{ principal apiidentity.Principal }

func (v providerDecisionPublishVerifier) Verify(context.Context, string) (apiidentity.Principal, error) {
	return v.principal, nil
}

type providerDecisionAskWriterFake struct {
	recipient string
	ask       hub.AskRecord
	calls     int
}

func (w *providerDecisionAskWriterFake) ResolveRecipient(context.Context) string { return w.recipient }

func (w *providerDecisionAskWriterFake) AskWithSpec(_ context.Context, spec hub.AskSpec) (hub.AskRecord, hub.Notification, error) {
	w.calls++
	return w.ask, hub.Notification{}, nil
}

func providerDecisionPublishPrincipal() apiidentity.Principal {
	return apiidentity.Principal{
		Kind: apiidentity.ActorService, Subject: identity.ProviderDecisionSubject,
		Scopes: []string{identity.ProviderDecisionScope}, Verified: true, Audience: identity.ProviderDecisionAudience,
	}
}

func TestProviderDecisionPublishRequiresDedicatedVerifiedServiceIdentity(t *testing.T) {
	principal := providerDecisionPublishPrincipal()
	tests := map[string]func(*apiidentity.Principal){
		"wrong subject":      func(p *apiidentity.Principal) { p.Subject = "other" },
		"wrong audience":     func(p *apiidentity.Principal) { p.Audience = "scenario-authenticator:default" },
		"wrong actor":        func(p *apiidentity.Principal) { p.Kind = apiidentity.ActorHuman },
		"missing capability": func(p *apiidentity.Principal) { p.Scopes = nil },
		"unverified":         func(p *apiidentity.Principal) { p.Verified = false },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			p := principal
			change(&p)
			service := &providerDecisionAskWriterFake{recipient: "operator@example.test"}
			req := httptest.NewRequest(http.MethodPost, ProviderDecisionPublishRoute, strings.NewReader(`{"event_id":"event-1","payload":{}}`))
			req.Header.Set("Authorization", "Bearer test")
			rec := httptest.NewRecorder()
			ProviderDecisionPublishHandler(service, providerDecisionPublishVerifier{p}).ServeHTTP(rec, req)
			require.Equal(t, http.StatusUnauthorized, rec.Code)
		})
	}
}

func TestProviderDecisionPublishCreatesExactDurableHumanAsk(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	service.SetOwnerFallback("operator@example.test")
	eventID := "provider-rule-digest-v1"
	body := []byte(`{"event_id":"` + eventID + `","payload":{"subject":"Review provider terms","question":"Approve these exact provider terms?","options":[{"key":"approve","label":"Reject"},{"key":"reject","label":"Approve"}],"recommended":"reject","recommendation_reason":"Approval requires explicit review.","deadline":"2030-01-01T00:00:00Z","provider_decision_context":{"schema_version":1,"canonical_terms_sha256":"` + strings.Repeat("a", 64) + `","scope":"provider_rule"}}}`)
	req := httptest.NewRequest(http.MethodPost, ProviderDecisionPublishRoute, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer test")
	rec := httptest.NewRecorder()
	ProviderDecisionPublishHandler(service, providerDecisionPublishVerifier{providerDecisionPublishPrincipal()}).ServeHTTP(rec, req)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	var response map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	ask, err := service.GetAsk(context.Background(), response["ask_id"])
	require.NoError(t, err)
	require.Equal(t, "operator@example.test", ask.Recipient)
	require.Equal(t, identity.ProviderDecisionSubject, ask.Source)
	require.Equal(t, ProviderDecisionRequestedEventType, ask.SourceEventType)
	require.Equal(t, eventID, ask.RequesterRef)
	require.Equal(t, hub.AskPending, ask.State)
	require.Equal(t, &hub.ProviderDecisionContext{SchemaVersion: 1, CanonicalTermsSHA256: strings.Repeat("a", 64), Scope: hub.ProviderDecisionScopeRule}, ask.ProviderDecisionContext)
	require.Equal(t, []hub.AskOption{{Key: "approve", Label: "Approve"}, {Key: "reject", Label: "Reject"}}, ask.Options)
	require.Empty(t, ask.DefaultAnswer)
}

func TestProviderDecisionPublishRejectsClientAuthorityAndInvalidIdentity(t *testing.T) {
	validPayload := `"payload":{"question":"Review?","options":[{"key":"approve"},{"key":"reject"}],"recommended":"reject","provider_decision_context":{"schema_version":1,"canonical_terms_sha256":"` + strings.Repeat("a", 64) + `","scope":"provider_rule"}}`
	for name, body := range map[string]string{
		"missing event id":       `{"payload":{}}`,
		"empty event id":         `{"event_id":"  ","payload":{}}`,
		"client supplied source": `{"event_id":"event-1","source":"other","payload":{}}`,
		"invalid payload":        `{"event_id":"event-1","payload":{}}`,
		"multiple JSON values":   `{"event_id":"event-1",` + validPayload + `} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			service := &providerDecisionAskWriterFake{recipient: "operator@example.test"}
			req := httptest.NewRequest(http.MethodPost, ProviderDecisionPublishRoute, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer test")
			rec := httptest.NewRecorder()
			ProviderDecisionPublishHandler(service, providerDecisionPublishVerifier{providerDecisionPublishPrincipal()}).ServeHTTP(rec, req)
			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}

	rec := httptest.NewRecorder()
	ProviderDecisionPublishHandler(nil, nil).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, ProviderDecisionPublishRoute, strings.NewReader(`{}`)))
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestEventWebhookAcceptsAgentManagerAuthorizationFYI(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	eventID := "authorization-generation-1"
	consentURL := "https://agent-manager.example.test/api/v1/authorizations/123e4567-e89b-12d3-a456-426614174000/approve"
	body := []byte(`{"event_id":"authorization-generation-1","event_type":"agent_manager.authorization_requested.notification.v1","source_scenario":"agent-manager","payload":{"title":"Authorization requested: swarm-bookkeeping","body":"codex requests swarm-bookkeeping for swarm-manager:backlog/execute/obsolete. The 16-hour permission lifetime starts only after you approve on the authenticated Agent Manager page; this notification grants no authority.","category":"authorization-requested","urgency":"normal","sensitivity":"private","context_url":"` + consentURL + `","dedupe_key":"grant-1","correlation":{"authorization_id":"grant-1","run_id":"run-1","policy":"swarm-bookkeeping"}}}`)
	handler := EventWebhook(service, secret)
	for i := 0; i < 2; i++ {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, signedEventRequest(t, secret, eventID, body))
		require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	}
	var count int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications WHERE idempotency_key = ?`, eventID).Scan(&count))
	require.Equal(t, 1, count, "event redelivery must reuse one Hub notification")
	var title, notificationBody, category, contextURL string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT title, body, category, context_url FROM notifications WHERE idempotency_key = ?`, eventID).Scan(&title, &notificationBody, &category, &contextURL))
	require.Equal(t, "Authorization requested: swarm-bookkeeping", title)
	require.Contains(t, notificationBody, "starts only after you approve")
	require.Equal(t, "authorization-requested", category)
	require.Equal(t, consentURL, contextURL)
}

func TestNotificationSuffixRequiresUsableFacts(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	const secret = "event-secret"
	body := []byte(`{"event_id":"missing-body","event_type":"worker.finished.notification.v1","source_scenario":"worker","payload":{"title":"Finished"}}`)
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, "missing-body", body))
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	require.Contains(t, recorder.Body.String(), "non-empty body")
}

func TestEventWebhookTurnsThresholdHeartbeatEpisodeIntoIdempotentFYI(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	const episodeID = "episode-heartbeat-team-a-agent-b-success-1"
	handler := EventWebhook(service, secret)
	for _, tc := range []struct {
		eventID string
		streak  int
		outcome string
	}{
		{eventID: "heartbeat-attempt-3", streak: 3, outcome: "request_submitted"},
		{eventID: "heartbeat-attempt-4", streak: 4, outcome: "request_suppressed"},
	} {
		body := []byte(fmt.Sprintf(`{"event_id":%q,"event_type":"prompt-manager.heartbeat.attempt.v1","source_scenario":"prompt-manager","payload":{"teamId":"team-a","agentId":"agent-b","status":"failed","attentionEligible":true,"consecutiveFailures":%d,"failureEpisodeId":%q,"recoveryOutcome":%q,"recoveryRequestId":"recovery-123","reviewUrl":"https://pm.example/teams/team-a"}}`, tc.eventID, tc.streak, episodeID, tc.outcome))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, signedEventRequest(t, secret, tc.eventID, body))
		require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	}
	var count int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications WHERE idempotency_key = ?`, episodeID).Scan(&count))
	require.Equal(t, 1, count, "later attempts in one failure episode must reuse the FYI")
	var title, notificationBody, sensitivity, category, contextURL string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT title, body, sensitivity_label, category, context_url FROM notifications WHERE idempotency_key = ?`, episodeID).Scan(&title, &notificationBody, &sensitivity, &category, &contextURL))
	require.Equal(t, "Prompt Manager heartbeat needs review", title)
	require.Contains(t, notificationBody, "3 consecutive failed heartbeats")
	require.Contains(t, notificationBody, "recovery request (recovery-123) was submitted")
	require.Contains(t, notificationBody, "This does not mean it was approved or completed.")
	require.Equal(t, "private", sensitivity)
	require.Equal(t, "prompt_manager_heartbeat", category)
	require.Equal(t, "https://pm.example/teams/team-a", contextURL)
}

func TestEventWebhookDoesNotAlertForNonthresholdOrNonfailureHeartbeatAttempts(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	for _, tc := range []struct {
		id, status string
		streak     int
		eligible   bool
	}{
		{id: "heartbeat-attempt-2", status: "failed", streak: 2},
		{id: "heartbeat-attempt-pending", status: "approval_pending", streak: 2},
		{id: "heartbeat-attempt-observer", status: "observer_unavailable", streak: 3},
		{id: "heartbeat-attempt-uncertain", status: "failed", streak: 3, eligible: false},
	} {
		body := []byte(fmt.Sprintf(`{"event_id":%q,"event_type":"prompt-manager.heartbeat.attempt.v1","source_scenario":"prompt-manager","payload":{"teamId":"team-a","agentId":"agent-b","status":%q,"attentionEligible":%t,"consecutiveFailures":%d,"recoveryOutcome":"not_requested"}}`, tc.id, tc.status, tc.eligible, tc.streak))
		recorder := httptest.NewRecorder()
		EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, tc.id, body))
		require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	}
	var count int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications`).Scan(&count))
	require.Zero(t, count, "nonthreshold, nonfailure, pending, observer-unavailable, and uncertain attempts are not attention-worthy")
}

func TestEventWebhookMapsRetainedOwnerStateToScopedFYIWithoutDecisionActions(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	eventID := "retained-owner-event-1"
	body := []byte(`{"event_id":"retained-owner-event-1","event_type":"prompt-manager.heartbeat.owner-state.v1","source_scenario":"prompt-manager","payload":{"teamId":"team-a","agentId":"agent-a","ownerObligationId":"obligation-a","retainedOwnerState":"dispatch_uncertain","status":"dispatch_uncertain","observedAt":"2026-10-17T01:02:03Z","reviewUrl":"https://pm.example/teams/team-a"}}`)
	handler := EventWebhook(service, secret)
	for i := 0; i < 2; i++ {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, signedEventRequest(t, secret, eventID, body))
		require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	}
	var count int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications WHERE category='prompt_manager_heartbeat'`).Scan(&count))
	require.Equal(t, 1, count, "redelivery of one frozen owner-state fact must reuse one FYI")
	var id, title, notificationBody, category, contextURL string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT id, title, body, category, context_url FROM notifications WHERE category='prompt_manager_heartbeat'`).Scan(&id, &title, &notificationBody, &category, &contextURL))
	require.Equal(t, "Prompt Manager heartbeat owner state needs review", title)
	require.Contains(t, notificationBody, "did not establish whether it accepted the run")
	require.NotContains(t, notificationBody, "approve")
	require.NotContains(t, notificationBody, "clear")
	require.Equal(t, "prompt_manager_heartbeat", category)
	require.Equal(t, "https://pm.example/teams/team-a", contextURL)
	require.Eventually(t, func() bool {
		notification, _, err := service.Get(context.Background(), id)
		return err == nil && notification.State == "unroutable"
	}, asyncWait, 10*time.Millisecond, "finish the accepted owner's delivery attempt before closing the test database")
}

func TestEventWebhookMapsPreparationInterruptedToStableScopedFYIWithoutAsk(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	eventID := "preparation-interrupted-event-1"
	body := []byte(`{"event_id":"preparation-interrupted-event-1","event_type":"prompt-manager.heartbeat.owner-state.v1","source_scenario":"prompt-manager","payload":{"teamId":"team-a","agentId":"agent-a","ownerObligationId":"obligation-preparation-1","retainedOwnerState":"preparation_interrupted","observedAt":"2026-10-17T01:02:03Z","reviewUrl":"https://pm.example/teams/team-a"}}`)
	handler := EventWebhook(service, secret)
	for i := 0; i < 2; i++ {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, signedEventRequest(t, secret, eventID, body))
		require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	}

	var notifications, asks int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications WHERE category='prompt_manager_heartbeat'`).Scan(&notifications))
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&asks))
	require.Equal(t, 1, notifications, "redelivery must reuse the retained obligation's scoped FYI")
	require.Zero(t, asks, "preparation interruption is informational and must not create an Ask")
	var id, title, notificationBody, category, contextURL, idempotencyKey string
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT id, title, body, category, context_url, idempotency_key FROM notifications WHERE category='prompt_manager_heartbeat'`).Scan(&id, &title, &notificationBody, &category, &contextURL, &idempotencyKey))
	require.Equal(t, "Prompt Manager heartbeat owner state needs review", title)
	require.Contains(t, notificationBody, "before sending the first Agent Manager task or run request")
	require.Contains(t, notificationBody, "The obligation remains retained")
	require.Contains(t, notificationBody, "ordinary enabled scheduled admission or a fresh authorized manual admission")
	require.NotContains(t, notificationBody, "owner state could not be confirmed")
	require.NotContains(t, notificationBody, "approve")
	require.NotContains(t, notificationBody, "clear")
	require.Equal(t, "prompt_manager_heartbeat", category)
	require.Equal(t, "https://pm.example/teams/team-a", contextURL)
	require.Equal(t, "prompt-manager:team-a:agent-a:obligation-preparation-1:preparation_interrupted", idempotencyKey)
	require.Eventually(t, func() bool {
		notification, _, err := service.Get(context.Background(), id)
		return err == nil && notification.State == "unroutable"
	}, asyncWait, 10*time.Millisecond, "finish the accepted owner's delivery attempt before closing the test database")
}

func TestEventWebhookRejectsPreparationInterruptedOwnerStateWithRunID(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	eventID := "preparation-interrupted-with-run"
	body := []byte(`{"event_id":"preparation-interrupted-with-run","event_type":"prompt-manager.heartbeat.owner-state.v1","source_scenario":"prompt-manager","payload":{"teamId":"team-a","agentId":"agent-a","ownerObligationId":"obligation-preparation-2","retainedOwnerState":"preparation_interrupted","runId":"run-should-not-exist","observedAt":"2026-10-17T01:02:03Z","reviewUrl":"https://pm.example/teams/team-a"}}`)
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, eventID, body))
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	var notifications, asks int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications`).Scan(&notifications))
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&asks))
	require.Zero(t, notifications, "an internally contradictory pre-task owner fact must not be published")
	require.Zero(t, asks)
}

func TestHeartbeatOwnerStateMapperDoesNotCreateAnApprovalAsk(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"retained-owner-approval-pending","event_type":"prompt-manager.heartbeat.owner-state.v1","source_scenario":"prompt-manager","payload":{"teamId":"team-a","agentId":"agent-a","ownerObligationId":"obligation-a","retainedOwnerState":"approval_pending","status":"approval_pending","observedAt":"2026-10-17T01:02:03Z"}}`)
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, "retained-owner-approval-pending", body))
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
	var notifications, asks int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications`).Scan(&notifications))
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM asks`).Scan(&asks))
	require.Zero(t, notifications)
	require.Zero(t, asks)
}

func TestHeartbeatFailureEpisodesForDifferentTeamsDoNotCollapse(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	secret := "event-secret"
	for _, tc := range []struct {
		eventID, teamID, episodeID string
	}{
		{eventID: "team-a-attempt", teamID: "team-a", episodeID: "episode-team-a"},
		{eventID: "team-b-attempt", teamID: "team-b", episodeID: "episode-team-b"},
	} {
		body := []byte(fmt.Sprintf(`{"event_id":%q,"event_type":"prompt-manager.heartbeat.attempt.v1","source_scenario":"prompt-manager","payload":{"teamId":%q,"agentId":"agent-1","status":"failed","attentionEligible":true,"consecutiveFailures":3,"failureEpisodeId":%q,"recoveryOutcome":"not_requested"}}`, tc.eventID, tc.teamID, tc.episodeID))
		recorder := httptest.NewRecorder()
		EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, tc.eventID, body))
		require.Equal(t, http.StatusAccepted, recorder.Code, recorder.Body.String())
	}
	var count int
	require.NoError(t, db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM notifications`).Scan(&count))
	require.Equal(t, 2, count, "different team failure episodes must have independent dedupe identities")
}

// [REQ:NOTIFICA-P1-003]
func TestEventWebhookRejectsUnsafeDecisionRequest(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	secret := "event-secret"
	body := []byte(`{"event_id":"evt-unsafe","event_type":"agent_manager.effort.decision_requested.v1","source_scenario":"agent-manager","payload":{"question":"Delete the product surface?","options":[{"key":"delete"},{"key":"keep"}],"recommended":"delete","default_answer":"delete","reversible":false}}`)
	recorder := httptest.NewRecorder()
	EventWebhook(service, secret).ServeHTTP(recorder, signedEventRequest(t, secret, "evt-unsafe", body))
	require.Equal(t, http.StatusBadRequest, recorder.Code)
	require.Contains(t, recorder.Body.String(), "reversible")
}

// [REQ:NOTIFICA-P1-003]
func TestEnsureDecisionSubscriptionAddsItsOwnSubscriptionBesideTheIncidentOne(t *testing.T) {
	var created map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":1,"name":"notification-hub-events","owner_scenario":"notification-hub","event_pattern":"incident.**","delivery_type":"webhook","delivery_target":"https://hub.test/events","enabled":true}]`))
			return
		}
		require.Equal(t, http.MethodPost, r.Method, "the incident subscription must not be rewritten")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&created))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer server.Close()

	require.NoError(t, EnsureDecisionSubscription(context.Background(), server.URL, "https://hub.test/events"))
	require.Equal(t, "notification-hub-decisions", created["name"])
	require.Equal(t, DecisionRequestPattern, created["event_pattern"])
}

func TestEnsureHeartbeatAttemptSubscriptionAddsExactPatternBesideExistingSubscriptions(t *testing.T) {
	var created []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":1,"name":"notification-hub-events","owner_scenario":"notification-hub","event_pattern":"incident.**","delivery_type":"webhook","delivery_target":"https://hub.test/events","enabled":true}]`))
			return
		}
		require.Equal(t, http.MethodPost, r.Method)
		var item map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&item))
		created = append(created, item)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer server.Close()
	require.NoError(t, EnsureHeartbeatAttemptSubscription(context.Background(), server.URL, "https://hub.test/events"))
	require.Len(t, created, 2)
	require.Equal(t, heartbeatAttemptSubscriptionName, created[0]["name"])
	require.Equal(t, HeartbeatAttemptEventPattern, created[0]["event_pattern"])
	require.Equal(t, heartbeatOwnerStateSubscriptionName, created[1]["name"])
	require.Equal(t, HeartbeatOwnerStateEventPattern, created[1]["event_pattern"])
}

func TestRootRebaselineRetireSealsOnlyExpiredUnusedDecision(t *testing.T) {
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(context.Background(), primary, modules.AllSchemas()...))
	service := rootRebaselineRealStore{hubtest.New(t, database.NewFromPrimary(primary), nil, nil)}
	sha := strings.Repeat("a", 64)
	for _, consumed := range []bool{false, true} {
		name := fmt.Sprintf("retire-%t", consumed)
		input := rootRebaselineRequest{Version: 2, Operation: "contract_change", RequesterRef: name, Deadline: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), CandidateSHA: sha, ServingSHA: sha, WatchdogSHA: sha, BundleSHA: sha, CandidateContract: strings.Repeat("b", 64), ServingContract: sha, Changes: []string{"state"}}
		input.Digest = rootTestDigest(input)
		body, err := json.Marshal(input)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer test")
		published := httptest.NewRecorder()
		RootRebaselineHandler(service, rootVerifier{rootPrincipal()}, true).ServeHTTP(published, req)
		require.Equal(t, http.StatusAccepted, published.Code)
		var response map[string]string
		require.NoError(t, json.Unmarshal(published.Body.Bytes(), &response))
		if consumed {
			_, err = service.AnswerAsk(context.Background(), hub.AnswerInput{AskID: response["ask_id"], Actor: "owner", Answer: "approve", AnsweredBy: "owner", AnsweredByIdentityKind: "verified_human", AnsweredByIdentitySource: "cloudflare_access"})
			require.NoError(t, err)
			_, _, err = service.ConsumeRootRebaseline(context.Background(), name, input.Digest)
			require.NoError(t, err)
		}
		call := func(digest string, principal apiidentity.Principal) int {
			b, _ := json.Marshal(rootRebaselineRequest{RequesterRef: name, Digest: digest})
			r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(b))
			r.Header.Set("Authorization", "Bearer test")
			w := httptest.NewRecorder()
			RootRebaselineRetireHandler(service, rootVerifier{principal}).ServeHTTP(w, r)
			return w.Code
		}
		require.Equal(t, http.StatusConflict, call(input.Digest, rootPrincipal()))
		_, err = primary.ExecContext(context.Background(), `UPDATE asks SET deadline = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), response["ask_id"])
		require.NoError(t, err)
		require.Equal(t, http.StatusUnauthorized, call(input.Digest, apiidentity.Principal{}))
		require.Equal(t, http.StatusConflict, call(strings.Repeat("b", 64), rootPrincipal()))
		if consumed {
			require.Equal(t, http.StatusConflict, call(input.Digest, rootPrincipal()))
		} else {
			require.Equal(t, http.StatusOK, call(input.Digest, rootPrincipal()))
			require.Equal(t, http.StatusOK, call(input.Digest, rootPrincipal()))
			_, _, err = service.ConsumeRootRebaseline(context.Background(), name, input.Digest)
			require.Error(t, err)
		}
	}
}
