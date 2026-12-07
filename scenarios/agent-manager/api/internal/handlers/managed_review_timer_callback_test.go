package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"agent-manager/internal/domain"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

type reviewTimerIntentRegistrarFake struct {
	intent   *domain.ManagedReviewTimerIntent
	err      error
	calls    int
	got      [5]string
	settled  domain.ManagedReviewTurnSettlement
	consumed bool
	action   *domain.ManagedReviewTimerActionOutcome
	goal     string
}

func (f *reviewTimerIntentRegistrarFake) ArmManagedReviewTimerCall(_ context.Context, session, generation, thread, turn, callID, goal string) (*domain.ManagedReviewTimerActionOutcome, error) {
	f.calls++
	f.got = [5]string{session, generation, thread, turn, callID}
	f.goal = goal
	if f.action != nil {
		return f.action, f.err
	}
	return &domain.ManagedReviewTimerActionOutcome{State: "unknown", IntentKey: "intent-key", Reason: "schedule unavailable"}, f.err
}

func (f *reviewTimerIntentRegistrarFake) RegisterManagedReviewTimerIntent(_ context.Context, session, generation, thread, turn, callID string) (*domain.ManagedReviewTimerIntent, bool, error) {
	f.calls++
	f.got = [5]string{session, generation, thread, turn, callID}
	return f.intent, true, f.err
}

func (f *reviewTimerIntentRegistrarFake) ConsumeManagedReviewTimerIntent(_ context.Context, key string, settlement domain.ManagedReviewTurnSettlement) (*domain.ManagedReviewTimerIntent, bool, error) {
	f.calls++
	f.settled = settlement
	f.got[0] = key
	return f.intent, f.consumed, f.err
}

func TestManagedReviewTimerCallbackRequiresDedicatedVerifiedWebConsolePrincipal(t *testing.T) {
	valid := identity.Principal{Kind: identity.ActorService, Verified: true,
		Subject:  ManagedReviewTimerCallbackRole.Principal("web-console"),
		Audience: ManagedReviewTimerCallbackRole.Audience, Scopes: []string{managedReviewTimerCallbackScope}}
	wrongSubject := valid
	wrongSubject.Subject = "web-console-browser-pane-delegator"
	wrongScope := valid
	wrongScope.Scopes = []string{"agent-manager:browser-pane.delegate"}
	unverified := valid
	unverified.Verified = false
	human := valid
	human.Kind = identity.ActorHuman
	cases := []struct {
		name       string
		principal  identity.Principal
		agentToken bool
		want       int
	}{
		{name: "dedicated Web Console service", principal: valid, want: http.StatusOK},
		{name: "wrong service subject", principal: wrongSubject, want: http.StatusForbidden},
		{name: "wrong capability", principal: wrongScope, want: http.StatusForbidden},
		{name: "unverified principal", principal: unverified, want: http.StatusUnauthorized},
		{name: "human caller", principal: human, want: http.StatusForbidden},
		{name: "child bearer mixed into callback", principal: valid, agentToken: true, want: http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &reviewTimerIntentRegistrarFake{intent: &domain.ManagedReviewTimerIntent{Key: "intent-key", State: domain.ManagedReviewTimerIntentAwaitingSettlement}}
			router := mux.NewRouter()
			RegisterManagedReviewTimerCallback(router, fake)
			req := httptest.NewRequest(http.MethodPost, managedReviewTimerCallbackPath,
				bytes.NewBufferString(`{"web_console_session_id":"session","owner_generation":"generation","thread_id":"thread","turn_id":"turn","call_id":"call","goal_objective":"commission review"}`))
			req = req.WithContext(identity.WithPrincipal(req.Context(), tc.principal))
			if tc.agentToken {
				req.Header.Set(cliutil.HeaderAgentIdentityToken, "child-token")
			}
			w := httptest.NewRecorder()
			AgentOperationMiddleware(router).ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tc.want, w.Body.String())
			}
			if tc.want == http.StatusOK && (fake.calls != 1 || fake.got != [5]string{"session", "generation", "thread", "turn", "call"} || fake.goal != "commission review") {
				t.Fatalf("callback coordinates = calls %d, got %#v", fake.calls, fake.got)
			}
			if tc.want != http.StatusOK && fake.calls != 0 {
				t.Fatalf("refused principal reached the owner %d times", fake.calls)
			}
		})
	}
}

func TestManagedReviewTimerSettlementRequiresExactNativeReceiptFromWebConsole(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorService, Verified: true,
		Subject: ManagedReviewTimerCallbackRole.Principal("web-console"), Audience: ManagedReviewTimerCallbackRole.Audience,
		Scopes: []string{managedReviewTimerCallbackScope}}
	receipt := `{"owner_generation":"generation","thread_id":"thread","turn_id":"turn","turn_status":"completed","thread_status":"idle","goal_objective":"commission review","goal_status":"paused","observed_at":"2026-12-07T12:00:00Z"}`
	for _, tc := range []struct {
		name string
		body string
		p    identity.Principal
		want int
	}{
		{name: "exact settlement", body: `{"intent_key":"intent-key","settlement":` + receipt + `}`, p: principal, want: http.StatusAccepted},
		{name: "foreign principal", body: `{"intent_key":"intent-key","settlement":` + receipt + `}`, p: identity.Principal{Kind: identity.ActorService, Verified: true, Subject: "other-service"}, want: http.StatusForbidden},
		{name: "caller supplied run", body: `{"intent_key":"intent-key","run_id":"run","settlement":` + receipt + `}`, p: principal, want: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &reviewTimerIntentRegistrarFake{intent: &domain.ManagedReviewTimerIntent{Key: "intent-key", State: domain.ManagedReviewTimerIntentSettled,
				Settlement: &domain.ManagedReviewTurnSettlement{OwnerGeneration: "generation", ThreadID: "thread", TurnID: "turn", TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: "commission review", GoalStatus: "paused", ObservedAt: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}}, consumed: true}
			router := mux.NewRouter()
			RegisterManagedReviewTimerCallback(router, fake)
			req := httptest.NewRequest(http.MethodPost, managedReviewTimerSettlementPath, bytes.NewBufferString(tc.body))
			req = req.WithContext(identity.WithPrincipal(req.Context(), tc.p))
			w := httptest.NewRecorder()
			AgentOperationMiddleware(router).ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.want, w.Body.String())
			}
			if tc.want == http.StatusAccepted && (fake.calls != 1 || fake.got[0] != "intent-key" || fake.settled.OwnerGeneration != "generation" || fake.settled.TurnStatus != "completed") {
				t.Fatalf("settlement call = calls=%d key=%q receipt=%+v", fake.calls, fake.got[0], fake.settled)
			}
			if tc.want != http.StatusAccepted && fake.calls != 0 {
				t.Fatalf("refused request reached consumer %d times", fake.calls)
			}
		})
	}
}

func TestManagedReviewTimerSettlementResponseDistinguishesUnknownEmptyAndArmed(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorService, Verified: true,
		Subject: ManagedReviewTimerCallbackRole.Principal("web-console"), Audience: ManagedReviewTimerCallbackRole.Audience,
		Scopes: []string{managedReviewTimerCallbackScope}}
	for _, tc := range []struct {
		name, state, expectedState string
		confirmed                  bool
	}{
		{name: "unknown remains visibly unknown", state: "unknown", expectedState: "unknown"},
		{name: "known empty is terminal for timer intent", state: "no_pending_review", expectedState: "no_pending_review"},
		{name: "ready reports armed only after park confirmation", state: "ready", expectedState: domain.ManagedReviewTimerIntentParkConfirmed, confirmed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			intent := &domain.ManagedReviewTimerIntent{Key: "intent-key", State: domain.ManagedReviewTimerIntentScheduleRetained, TimerState: tc.state,
				Settlement: &domain.ManagedReviewTurnSettlement{OwnerGeneration: "generation", ThreadID: "thread", TurnID: "turn", TurnStatus: "completed", ThreadStatus: "idle", GoalObjective: "commission review", GoalStatus: "paused", ObservedAt: time.Now().UTC()}}
			if tc.confirmed {
				intent.State = domain.ManagedReviewTimerIntentParkConfirmed
				intent.ParkReceipt = &domain.ManagedReviewTimerParkReceipt{Producer: "review-timer", Key: "2030-01-01T00:00:00Z", Deadline: time.Date(2030, 1, 1, 0, 30, 0, 0, time.UTC), RegisteredAt: time.Date(2029, 12, 31, 23, 59, 0, 0, time.UTC)}
			}
			fake := &reviewTimerIntentRegistrarFake{intent: intent, consumed: true}
			router := mux.NewRouter()
			RegisterManagedReviewTimerCallback(router, fake)
			req := httptest.NewRequest(http.MethodPost, managedReviewTimerSettlementPath, bytes.NewBufferString(`{"intent_key":"intent-key","settlement":{"owner_generation":"generation","thread_id":"thread","turn_id":"turn","turn_status":"completed","thread_status":"idle","goal_objective":"commission review","goal_status":"paused","observed_at":"2026-12-07T12:00:00Z"}}`))
			req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
			w := httptest.NewRecorder()
			AgentOperationMiddleware(router).ServeHTTP(w, req)
			var wire struct {
				Status     string                              `json:"status"`
				State      string                              `json:"state"`
				Key        string                              `json:"intent_key"`
				Consumed   *bool                               `json:"consumed,omitempty"`
				Settlement *domain.ManagedReviewTurnSettlement `json:"settlement,omitempty"`
			}
			decoder := json.NewDecoder(w.Body)
			decoder.DisallowUnknownFields()
			if w.Code != http.StatusAccepted || decoder.Decode(&wire) != nil || wire.Status != "settled" || wire.State != tc.expectedState || wire.Key != "intent-key" || wire.Settlement == nil {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestManagedReviewTimerCallbackRejectsCallerRunIDAndMissingCoordinates(t *testing.T) {
	fake := &reviewTimerIntentRegistrarFake{intent: &domain.ManagedReviewTimerIntent{Key: "intent-key", State: domain.ManagedReviewTimerIntentAwaitingSettlement}}
	good := identity.Principal{Kind: identity.ActorService, Verified: true,
		Subject:  ManagedReviewTimerCallbackRole.Principal("web-console"),
		Audience: ManagedReviewTimerCallbackRole.Audience, Scopes: []string{managedReviewTimerCallbackScope}}
	cases := []struct {
		name string
		body string
	}{
		{name: "caller supplied run ID", body: `{"web_console_session_id":"session","owner_generation":"generation","thread_id":"thread","turn_id":"turn","call_id":"call","goal_objective":"review","run_id":"caller-choice"}`},
		{name: "missing generation", body: `{"web_console_session_id":"session","owner_generation":"","thread_id":"thread","turn_id":"turn","call_id":"call","goal_objective":"review"}`},
		{name: "missing turn", body: `{"web_console_session_id":"session","owner_generation":"generation","thread_id":"thread","turn_id":"","call_id":"call","goal_objective":"review"}`},
		{name: "missing call ID", body: `{"web_console_session_id":"session","owner_generation":"generation","thread_id":"thread","turn_id":"turn","call_id":"","goal_objective":"review"}`},
		{name: "missing native objective", body: `{"web_console_session_id":"session","owner_generation":"generation","thread_id":"thread","turn_id":"turn","call_id":"call","goal_objective":""}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := mux.NewRouter()
			RegisterManagedReviewTimerCallback(router, fake)
			req := httptest.NewRequest(http.MethodPost, managedReviewTimerCallbackPath, bytes.NewBufferString(tc.body))
			req = req.WithContext(identity.WithPrincipal(req.Context(), good))
			w := httptest.NewRecorder()
			AgentOperationMiddleware(router).ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest || fake.calls != 0 {
				t.Fatalf("status=%d calls=%d body=%s", w.Code, fake.calls, w.Body.String())
			}
		})
	}
}

func TestManagedReviewTimerCallbackReturnsConflictWhenOwnerRejects(t *testing.T) {
	fake := &reviewTimerIntentRegistrarFake{err: errors.New("stale callback")}
	router := mux.NewRouter()
	RegisterManagedReviewTimerCallback(router, fake)
	principal := identity.Principal{Kind: identity.ActorService, Verified: true,
		Subject:  ManagedReviewTimerCallbackRole.Principal("web-console"),
		Audience: ManagedReviewTimerCallbackRole.Audience, Scopes: []string{managedReviewTimerCallbackScope}}
	req := httptest.NewRequest(http.MethodPost, managedReviewTimerCallbackPath,
		bytes.NewBufferString(`{"web_console_session_id":"session","owner_generation":"generation","thread_id":"thread","turn_id":"turn","call_id":"call","goal_objective":"review"}`))
	req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
	w := httptest.NewRecorder()
	AgentOperationMiddleware(router).ServeHTTP(w, req)
	if w.Code != http.StatusConflict || fake.calls != 1 {
		t.Fatalf("status=%d calls=%d body=%s", w.Code, fake.calls, w.Body.String())
	}
}
