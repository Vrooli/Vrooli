package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

type researchDispatchFixture struct {
	request  orchestration.ResearchDispatchRequest
	callback uuid.UUID
	receipt  ManagedResearchDispatchReceipt
	down     bool
	calls    int
}

func (f *researchDispatchFixture) ReadyFor(_ context.Context, runner, handoff string) error {
	if handoff != "" && (runner != "opencode" || handoff != "research-handoffs:v1") {
		return errors.New("unexpected route")
	}
	if f.down {
		return errors.Join(&orchestration.DispatchReadinessError{Reason: "goal_loop_disabled", Err: errors.New("private detail")},
			&orchestration.DispatchReadinessError{Reason: "callback_unavailable", Err: errors.New("private detail")},
			&orchestration.DispatchReadinessError{Reason: "private detail", Err: errors.New("private detail")}, errors.New("private detail"))
	}
	return nil
}

func (f *researchDispatchFixture) Dispatch(_ context.Context, request orchestration.ResearchDispatchRequest, callback uuid.UUID) (ManagedResearchDispatchReceipt, error) {
	f.request, f.callback = request, callback
	f.calls++
	return f.receipt, nil
}

func TestManagedResearchDispatchRequiresExactLiveServiceAndNativeReceipt(t *testing.T) {
	now := time.Now()
	callback := uuid.New()
	req := orchestration.ResearchDispatchRequest{CommissionID: "commission", Revision: strings.Repeat("a", 64)}
	valid := `{"commission_id":"commission","packet_revision":"` + req.Revision + `","callback_id":"` + callback.String() + `"}`
	approved := identity.Principal{Subject: "research-desk-agent-manager", Kind: identity.ActorService,
		Source: identity.SourceScenarioAuthenticator, Audience: "scenario-authenticator:agent-manager",
		Scopes: []string{"agent-manager:write"}, Verified: true, ExpiresAt: now.Add(time.Minute)}
	for _, name := range []string{"unavailable readiness", "ready", "handoff ready", "anonymous", "generic run grant", "expired service", "caller-authored approval", "foreign receipt", "missing original acceptance", "verified"} {
		t.Run(name, func(t *testing.T) {
			method, body, principal := http.MethodPost, valid, approved
			wantStatus, wantCalls := http.StatusOK, 1
			f := &researchDispatchFixture{receipt: ManagedResearchDispatchReceipt{ResearchDispatchRequest: req, RunID: uuid.New(),
				SessionID: "native-session", ThreadID: "exact-thread", AcceptedAt: now.Add(-time.Minute), GoalVerifiedAt: now.Add(-time.Second)}}
			switch name {
			case "unavailable readiness":
				method, f.down, wantStatus, wantCalls = http.MethodGet, true, http.StatusServiceUnavailable, 0
			case "ready", "handoff ready":
				method, wantCalls = http.MethodGet, 0
			case "anonymous":
				principal, wantStatus, wantCalls = identity.Principal{}, http.StatusUnauthorized, 0
			case "generic run grant":
				principal.Subject, wantStatus, wantCalls = "another-service", http.StatusForbidden, 0
				principal.Grant = &identity.OperationGrant{ID: "generic", Operations: []string{"run.create"}, Targets: []string{"agent-manager:*"}}
			case "expired service":
				principal.ExpiresAt, wantStatus, wantCalls = now, http.StatusForbidden, 0
			case "caller-authored approval":
				body = strings.TrimSuffix(valid, "}") + `,"owner_subject":"forged"}`
				wantStatus, wantCalls = http.StatusBadRequest, 0
			case "foreign receipt":
				f.receipt.CommissionID, wantStatus = "other", http.StatusServiceUnavailable
			case "missing original acceptance":
				f.receipt.AcceptedAt, wantStatus = time.Time{}, http.StatusServiceUnavailable
			}
			router := mux.NewRouter()
			router.Use(AgentOperationMiddleware)
			RegisterManagedResearchDispatch(router, f)
			r := httptest.NewRequest(method, managedResearchDispatchPath, strings.NewReader(body))
			if name == "handoff ready" {
				r.URL.RawQuery = "manager_runner=opencode&handoff_contract=research-handoffs:v1"
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
			if name == "handoff ready" && !strings.Contains(w.Body.String(), `"handoff_contract":"research-handoffs:v1"`) {
				t.Fatalf("missing worker handoff confirmation: %s", w.Body)
			}
			if f.down && (!strings.Contains(w.Body.String(), `"reason":"goal_loop_disabled"`) || !strings.Contains(w.Body.String(), `"reasons":["goal_loop_disabled","callback_unavailable","runtime_unavailable"]`) || strings.Contains(w.Body.String(), "private detail")) {
				t.Fatalf("unsafe or missing readiness reason: %s", w.Body)
			}
			if w.Code != wantStatus || f.calls != wantCalls {
				t.Fatalf("status=%d calls=%d body=%s", w.Code, f.calls, w.Body)
			}
			if wantCalls == 1 && (f.request != req || f.callback != callback) {
				t.Fatalf("dispatcher received unbound input: request=%+v callback=%s", f.request, f.callback)
			}
		})
	}
}
