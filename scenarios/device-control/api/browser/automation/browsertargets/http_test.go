package browsertargets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

type tokenFixture func(context.Context, string) (identity.Principal, error)

func (f tokenFixture) Verify(ctx context.Context, token string) (identity.Principal, error) {
	return f(ctx, token)
}

func TestBrowserTargetViewportRequiresCurrentHumanLeaseAndBoundPage(t *testing.T) {
	svc, browsers := newTestService(t, t.TempDir())
	now := time.Now()
	svc.now = func() time.Time { return now }
	ctx := t.Context()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	other, err := svc.Create(ctx, ownerA, "Other browser", "other")
	require.NoError(t, err)
	human, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	current := (*browsers)[0]
	router := chi.NewRouter()
	Register(router, svc, tokenFixture(func(_ context.Context, token string) (identity.Principal, error) {
		return identity.Principal{Kind: identity.ActorService, Verified: true, Audience: GatewayRole.Audience,
			Subject: GatewayRole.Principal(token), Scopes: []string{GatewayRole.Scope}}, nil
	}))
	resize := func(id uuid.UUID, owner, lease, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/targets/"+id.String()+"/viewport", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer web-console")
		req.Header.Set(OwnerHeader, owner)
		req.Header.Set(LeaseHeader, lease)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		require.Equal(t, want, res.Code, res.Body.String())
		return res
	}
	const narrow = `{"width":390,"height":844}`
	for _, body := range []string{
		`{"width":390}`, `{"width":0,"height":844}`, `{"width":390,"height":-1}`,
		`{"width":390.5,"height":844}`, `{"width":1e309,"height":844}`,
		`{"width":4097,"height":844}`, `{"width":4096,"height":2161}`,
		`{"width":390,"height":844,"expected_page_id":"different"}`,
	} {
		resize(target.ID, ownerA, human.LeaseID, body, http.StatusBadRequest)
	}
	resize(target.ID, ownerA, "", narrow, http.StatusConflict)
	resize(target.ID, ownerB, human.LeaseID, narrow, http.StatusConflict)
	resize(other.ID, ownerA, human.LeaseID, narrow, http.StatusConflict)
	require.Empty(t, current.viewportRequests)
	require.Empty(t, (*browsers)[1].viewportRequests)

	// Dimensions come from the driver receipt. Only the two public fields are
	// returned, even though the receipt also carries the session and page IDs.
	current.viewportReceipt = &driver.UpdateViewportResponse{
		SessionID: current.id, DriverPageID: current.InitialDriverPageID(), Width: 389, Height: 843,
	}
	current.releaseErr = errors.New("input cleanup interrupted")
	resize(target.ID, ownerA, human.LeaseID, narrow, http.StatusServiceUnavailable)
	require.Empty(t, current.viewportRequests)
	current.releaseErr = nil
	res := resize(target.ID, ownerA, human.LeaseID, narrow, http.StatusOK)
	require.JSONEq(t, `{"width":389,"height":843}`, res.Body.String())
	require.Equal(t, []ViewportSize{{Width: 390, Height: 844}}, current.viewportRequests)
	require.Equal(t, current.InitialDriverPageID(), current.viewportPage)
	require.Equal(t, 2, current.releases)

	agent, err := svc.Share(ctx, testRunBinding(target.ID, now.Add(time.Minute)), human.LeaseID, human.ControlID)
	require.NoError(t, err)
	resize(target.ID, ownerA, human.LeaseID, narrow, http.StatusConflict)
	resize(target.ID, ownerA, agent.ControlID, narrow, http.StatusConflict)
	reclaimed, err := svc.TakeControl(ctx, ownerA, target.ID, agent.ControlID)
	require.NoError(t, err)
	resize(target.ID, ownerA, human.LeaseID, narrow, http.StatusConflict)
	now = *reclaimed.LeaseExpires
	resize(target.ID, ownerA, reclaimed.LeaseID, narrow, http.StatusConflict)
	require.Len(t, current.viewportRequests, 1)

	fresh, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	current.viewportReceipt.DriverPageID = "wrong-page"
	resize(target.ID, ownerA, fresh.LeaseID, narrow, http.StatusServiceUnavailable)
}

func TestBrowserTargetHTTPGatewayAndProjection(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	router := chi.NewRouter()
	router.Route("/api/v1/browser", func(routes chi.Router) {
		Register(routes, svc, tokenFixture(func(_ context.Context, token string) (identity.Principal, error) {
			return identity.Principal{Kind: identity.ActorService, Verified: true,
				Audience: GatewayRole.Audience, Subject: GatewayRole.Principal(token), Scopes: []string{GatewayRole.Scope}}, nil
		}))
	})
	call := func(method, path, authority, owner, lease string, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/browser/targets"+path, strings.NewReader(body))
		if authority != "" {
			req.Header.Set("Authorization", "Bearer "+authority)
		}
		req.Header.Set(OwnerHeader, owner)
		req.Header.Set(LeaseHeader, lease)
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		return result
	}
	require.Equal(t, http.StatusUnauthorized, call(http.MethodGet, "", "", ownerA, "", "").Code)
	require.Equal(t, http.StatusForbidden, call(http.MethodGet, "", "another-scenario", ownerA, "", "").Code)
	require.Equal(t, http.StatusBadRequest, call(http.MethodGet, "", "web-console", "../other", "", "").Code)

	res := call(http.MethodPost, "/default/open", "web-console", ownerA, "", "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var target Target
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &target))
	path := "/" + target.ID.String()
	res = call(http.MethodPost, path+"/claim", "web-console", ownerA, "", "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &target))
	require.NotEmpty(t, target.LeaseID)

	res = call(http.MethodGet, "", "web-console", ownerA, "", "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Contains(t, res.Body.String(), target.ID.String())
	require.NotContains(t, res.Body.String(), target.LeaseID)
	require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
	res = call(http.MethodGet, path+"/frame", "web-console", ownerA, "", "")
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, "image/jpeg", res.Header().Get("Content-Type"))
	require.Equal(t, "1280", res.Header().Get("X-Browser-Frame-Width"))

	res = call(http.MethodPost, path+"/input", "web-console", ownerA, target.LeaseID, `{"type":"pointer","action":"release","x":0,"y":0}`)
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
	res = call(http.MethodPost, path+"/input", "web-console", ownerA, target.LeaseID, `{"type":"pointer","action":"down","x":0,"y":0,"expected_viewport_width":1280}`)
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
	res = call(http.MethodPost, path+"/input", "web-console", ownerA, target.LeaseID, `{"type":"pointer","action":"up","x":0,"y":0,"expected_viewport_width":1280,"expected_viewport_height":720}`)
	require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
	res = call(http.MethodPost, path+"/input", "web-console", ownerA, target.LeaseID, `{"type":"pointer","action":"click","x":0,"y":0}`)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	res = call(http.MethodPost, path+"/release", "web-console", ownerA, target.LeaseID, "")
	require.Equal(t, http.StatusNoContent, res.Code, res.Body.String())
	res = call(http.MethodPost, path+"/input", "web-console", ownerA, target.LeaseID, `{"type":"pointer","action":"click","x":0,"y":0}`)
	require.Equal(t, http.StatusConflict, res.Code, res.Body.String())
}

func TestPrivateBrowserTargetHandlerPreservesOwnerIsolation(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	handler := PrivateHandler(svc, nil)
	call := func(method, path, owner string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set(OwnerHeader, owner)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	const targets = "/api/v1/browser/targets"
	require.Equal(t, http.StatusNotFound, call(http.MethodGet, "/health", ownerA).Code)
	require.Equal(t, http.StatusNotFound, call(http.MethodGet, "/api/v1/browser/agent-sessions", ownerA).Code)
	require.Equal(t, http.StatusBadRequest, call(http.MethodPost, targets+"/default/open", "").Code)
	opened := call(http.MethodPost, targets+"/default/open", ownerA)
	require.Equal(t, http.StatusOK, opened.Code, opened.Body.String())
	var target Target
	require.NoError(t, json.Unmarshal(opened.Body.Bytes(), &target))
	require.NotEqual(t, uuid.Nil, target.ID)
	require.Equal(t, "no-store", opened.Header().Get("Cache-Control"))
	state := targets + "/" + target.ID.String() + "/state"
	require.Equal(t, http.StatusOK, call(http.MethodGet, state, ownerA).Code)
	require.Equal(t, http.StatusNotFound, call(http.MethodGet, state, ownerB).Code)
	require.NotContains(t, call(http.MethodGet, targets, ownerB).Body.String(), target.ID.String())
}

func TestBrowserTargetHTTPHandoffChecksOwnerAndCurrentTurn(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	human, err := svc.Claim(t.Context(), ownerA, target.ID, "")
	require.NoError(t, err)

	handler := PrivateHandler(svc, nil)
	started := time.Now().UTC().Add(-time.Minute)
	decision := targetHandoffDecision{TargetID: target.ID, RunID: uuid.New(), OwnerKey: ownerA,
		GrantReceipt: "trusted-grant", InvocationStartedAt: started, ExpiresAt: started.Add(2 * time.Minute)}
	transition := func(action, lease string, request targetHandoffRequest, want int) Target {
		t.Helper()
		body, err := json.Marshal(request)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/targets/"+target.ID.String()+"/"+action, strings.NewReader(string(body)))
		req.Header.Set(OwnerHeader, ownerA)
		req.Header.Set(LeaseHeader, lease)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		require.Equal(t, want, recorder.Code, recorder.Body.String())
		require.NotContains(t, recorder.Body.String(), decision.GrantReceipt)
		require.NotContains(t, recorder.Body.String(), "invocation_started_at")
		var state Target
		if want == http.StatusOK {
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &state))
		}
		return state
	}
	foreign := decision
	foreign.OwnerKey = ownerB
	transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &foreign}, http.StatusBadRequest)
	wrongTarget := decision
	wrongTarget.TargetID = uuid.New()
	transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &wrongTarget}, http.StatusBadRequest)
	invalidInvocation := decision
	invalidInvocation.InvocationStartedAt = time.Time{}
	transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &invalidInvocation}, http.StatusBadRequest)
	invalidInvocation.InvocationStartedAt = decision.ExpiresAt
	transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &invalidInvocation}, http.StatusBadRequest)
	native := decision
	native.Native = true
	native.AllowedOrigins = []string{"https://one.test", "https://two.test"}
	transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &native}, http.StatusBadRequest)
	native.AllowedOrigins = []string{"https://one.test/path"}
	transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &native}, http.StatusBadRequest)
	native.AllowedOrigins = []string{"https://one.test"}
	transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &native}, http.StatusConflict)

	agent := transition("share", human.LeaseID, targetHandoffRequest{ControlID: human.ControlID, Decision: &decision}, http.StatusOK)
	require.Equal(t, "agent", agent.Driver)
	require.Equal(t, decision.RunID.String(), agent.AgentRunID)
	require.Empty(t, agent.LeaseID)
	transition("take-control", "", targetHandoffRequest{ControlID: human.ControlID}, http.StatusConflict)
	take := transition("take-control", "", targetHandoffRequest{ControlID: agent.ControlID}, http.StatusOK)
	require.Equal(t, "human", take.Driver)
	require.Equal(t, decision.RunID.String(), take.ReturnToRunID)
	require.NotEmpty(t, take.LeaseID)
	require.NotEqual(t, human.LeaseID, take.LeaseID)
	wrongRun := decision
	wrongRun.RunID = uuid.New()
	transition("return", take.LeaseID, targetHandoffRequest{ControlID: take.ControlID, Decision: &wrongRun}, http.StatusConflict)
	superseding := decision
	superseding.InvocationStartedAt = started.Add(time.Second)
	transition("return", take.LeaseID, targetHandoffRequest{ControlID: take.ControlID, Decision: &superseding}, http.StatusConflict)
	sameInvocation := decision
	sameInvocation.InvocationStartedAt = started.In(time.FixedZone("UTC+1", 3600))
	returned := transition("return", take.LeaseID, targetHandoffRequest{ControlID: take.ControlID, Decision: &sameInvocation}, http.StatusOK)
	require.Equal(t, agent.AgentRunID, returned.AgentRunID)
	require.NotEqual(t, agent.ControlID, returned.ControlID)
	require.Empty(t, returned.LeaseID)
}

func TestBrowserInputRequiresOneBoundedAction(t *testing.T) {
	x, y, delta := 2.0, 3.0, 10.0
	w, h := 3, 4
	valid := []InputEvent{
		{Type: "pointer", Action: "click", X: &x, Y: &y, ExpectedViewportWidth: &w, ExpectedViewportHeight: &h, RecordingHint: true},
		{Type: "pointer", Action: "up", X: &x, Y: &y},
		{Type: "keyboard", Key: "c", Modifiers: []string{"Control"}},
		{Type: "keyboard", Text: "fixture"},
		{Type: "wheel", DeltaY: &delta},
	}
	for _, event := range valid {
		require.True(t, event.valid(), "%+v", event)
	}
	huge, negative := 1e8, -1.0
	for _, event := range []InputEvent{
		{Type: "pointer", Action: "click", X: &x, Y: &y, ExpectedViewportWidth: &w, ExpectedViewportHeight: &w},
		{Type: "pointer", Action: "click", X: &negative, Y: &y},
		{Type: "pointer", Action: "move", X: &huge, Y: &y},
		{Type: "pointer", Action: "click", X: &x, Y: &y, Text: "unexpected"},
		{Type: "keyboard", Key: "a", Text: "b"},
		{Type: "keyboard", Text: strings.Repeat("a", 8193)},
		{Type: "keyboard", Key: "Tab", Modifiers: []string{"Alt", "Alt"}},
		{Type: "keyboard", Key: "Enter", DeltaY: &delta},
		{Type: "wheel", DeltaX: &delta, X: &x},
		{Type: "wheel", DeltaY: &huge},
		{Type: "wheel", DeltaX: &delta, Action: "click"},
	} {
		require.False(t, event.valid(), "%+v", event)
	}
}

func TestBrowserInputTouchAndClickOrdinal(t *testing.T) {
	phone, tall, max, hold, invalid, count := 390, 844, 4000, 500, 499, 3
	x, y, z, out := 20.0, 35.0, 0.0, 390.0
	click := InputEvent{Type: "pointer", Action: "click", X: &x, Y: &y, ClickCount: &count, RecordingHint: true}
	tap := InputEvent{Type: "touch", Action: "tap", X: &x, Y: &y, ExpectedViewportWidth: &phone, ExpectedViewportHeight: &tall, RecordingHint: true}
	long, swipe, double := tap, tap, tap
	long.Action, long.DurationMS = "long-press", &hold
	swipe.Action, swipe.DurationMS, swipe.X2, swipe.Y2 = "swipe", &max, &z, &y
	double.Action = "double-tap"
	for _, event := range []InputEvent{click, tap, long, swipe, double} {
		require.True(t, event.valid(), event.Action)
	}
	invalidCases := []struct {
		event  InputEvent
		change func(*InputEvent)
	}{
		{click, func(e *InputEvent) { e.Action = "up" }},
		{click, func(e *InputEvent) { e.ClickCount = &hold }},
		{tap, func(e *InputEvent) { e.ClickCount = &count }},
		{tap, func(e *InputEvent) { e.Button = "left" }},
		{tap, func(e *InputEvent) { e.Action = "pinch" }},
		{tap, func(e *InputEvent) { e.ExpectedViewportWidth = &tall }},
		{tap, func(e *InputEvent) { e.ExpectedViewportWidth = nil; e.ExpectedViewportHeight = nil }},
		{tap, func(e *InputEvent) { e.DurationMS = &hold }},
		{long, func(e *InputEvent) { e.DurationMS = &invalid }},
		{swipe, func(e *InputEvent) { e.X2 = &out }},
		{swipe, func(e *InputEvent) { e.X2 = &x }},
		{swipe, func(e *InputEvent) { e.DurationMS = nil }},
		{double, func(e *InputEvent) { e.Text = "forbidden" }},
	}
	for i, c := range invalidCases {
		c.change(&c.event)
		require.False(t, c.event.valid(), "case %d", i)
	}
}
