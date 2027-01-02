package channelmanager

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	core "channel-manager/internal/channelmanager"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"
)

func TestProviderReleaseSnapshotRequiresVerifiedPrincipalAndReadCapability(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 4, 5, 0, time.UTC)
	service := &core.Service{
		Actions: map[string]*core.Action{
			"held-action": {ID: "held-action", Kind: "publish", Status: core.Scheduled},
			"done-action": {ID: "done-action", Kind: "publish", Status: core.Succeeded, IdentityID: "private-account"},
		},
		Releases: map[string]*core.ReleaseReceipt{
			"queued": {ID: "rel-queued", ActionID: "held-action", IdempotencyKey: "queued", DraftID: "draft-queued", DraftRevisionID: "approved-rev-queued", Status: "queued"},
			"done": {
				ID: "rel-done", ActionID: "done-action", IdempotencyKey: "done", DraftID: "draft-done", DraftRevisionID: "approved-rev-done",
				Status: "published", OutcomeSource: "verified_provider_receipt", CompletedAt: now,
				IdentityID: "private-account", PlatformPostID: "private-post", PublishedURL: "https://example.test/private",
				ProviderState: "provider_scheduled", ProviderScheduleID: "owner-only-provider-reference",
				ProviderScheduledFor: now.Add(time.Hour), ProviderObservedAt: now.Add(-time.Minute),
				ProviderStateHistory: []core.ProviderReleaseState{{State: "provider_scheduled", Reference: "history-only-provider-reference", ScheduledFor: now.Add(time.Hour), ObservedAt: now.Add(-time.Minute)}},
			},
		}}
	router := mux.NewRouter()
	moduleWithClock(service, core.Store{}, nil, nil, nil, scheduletest.New(now)).Mount(router)

	cases := []struct {
		name       string
		principal  *identity.Principal
		wantStatus int
	}{
		{name: "anonymous", wantStatus: http.StatusUnauthorized},
		{name: "unverified", principal: &identity.Principal{Kind: identity.ActorService, Subject: "reader", Scopes: []string{"channel-manager:read"}}, wantStatus: http.StatusUnauthorized},
		{name: "missing capability", principal: &identity.Principal{Kind: identity.ActorService, Subject: "reader", Verified: true}, wantStatus: http.StatusForbidden},
		{name: "expired", principal: &identity.Principal{Kind: identity.ActorService, Subject: "reader", Verified: true, Scopes: []string{"channel-manager:read"}, ExpiresAt: now.Add(-time.Second)}, wantStatus: http.StatusUnauthorized},
		{name: "authorized", principal: &identity.Principal{Kind: identity.ActorService, Subject: "reader", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"channel-manager:read"}, ExpiresAt: now.Add(time.Hour)}, wantStatus: http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/channel-manager/provider-releases", nil)
			if tc.principal != nil {
				req = req.WithContext(identity.WithPrincipal(req.Context(), *tc.principal))
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != tc.wantStatus {
				t.Fatalf("status=%d body=%s, want %d", response.Code, response.Body.String(), tc.wantStatus)
			}
			if tc.name == "authorized" {
				body := response.Body.String()
				if !strings.Contains(body, `"id":"rel-done"`) || !strings.Contains(body, "rel-queued") {
					t.Fatalf("snapshot should include admitted releases and completed receipts: %s", body)
				}
				for _, forbidden := range []string{"private-account", "private-post", "example.test/private", "owner-only-provider-reference", "history-only-provider-reference", "provider_reference", "provider_schedule_id", "provider_state_history"} {
					if strings.Contains(body, forbidden) {
						t.Fatalf("snapshot leaked provider detail %q: %s", forbidden, body)
					}
				}
				var snapshot map[string]json.RawMessage
				if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
					t.Fatalf("decode consumer snapshot: %v", err)
				}
				assertAllowedJSONKeys(t, snapshot, []string{"contract", "version", "source", "source_revision", "observed_at", "freshness", "provider_freshness", "completeness", "completeness_notes", "tombstones", "tombstones_supported", "releases"})
				var releases []map[string]json.RawMessage
				if err := json.Unmarshal(snapshot["releases"], &releases); err != nil || len(releases) != 2 {
					t.Fatalf("decode projected releases=%v err=%v", releases, err)
				}
				for _, release := range releases {
					assertAllowedJSONKeys(t, release, []string{"id", "revision", "draft_id", "draft_revision_id", "draft_binding", "status", "provider_state", "provider_scheduled_for", "provider_observed_at", "outcome_source", "completed_at", "evidence_reference"})
				}
				for _, allowed := range []string{"draft_revision_id", "provider_state", "provider_scheduled_for", "provider_observed_at", "outcome_source", "evidence_reference"} {
					if _, ok := releases[0][allowed]; !ok {
						t.Fatalf("approved field %q is missing from projected release: %s", allowed, body)
					}
				}
				if response.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatalf("cache policy=%q", response.Header().Get("Cache-Control"))
				}
			}
		})
	}
	if len(service.Releases) != 2 || service.Releases["queued"].Status != "queued" {
		t.Fatal("read route mutated source release state")
	}
}

func assertAllowedJSONKeys(t *testing.T, object map[string]json.RawMessage, allowed []string) {
	t.Helper()
	allowedSet := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		allowedSet[key] = true
	}
	for key := range object {
		if !allowedSet[key] {
			t.Errorf("unexpected consumer JSON field %q", key)
		}
	}
	if len(object) != len(allowed) {
		t.Errorf("consumer JSON keys=%d, want exactly %d approved keys", len(object), len(allowed))
	}
}
