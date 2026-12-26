package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/phases"
	"agent-manager/internal/orchestration/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
)

func TestDeviceTargetAuthorityUsesCurrentWorkspaceRunAndExactReceipt(t *testing.T) {
	repos, _, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	key := []byte("disposable-device-target-authority-test-key")
	newRun := func(thread string) (*domain.Run, string) {
		task := &domain.Task{ID: uuid.New(), Title: "Fixture workspace run", ScopePath: "src/", Status: domain.TaskStatusQueued}
		require.NoError(t, repos.Tasks.Create(ctx, task))
		run := &domain.Run{
			ID: uuid.New(), TaskID: task.ID, Tag: uuid.NewString(), OwnerSubject: "device-owner",
			WebConsoleSessionID: "workspace-session", SessionID: thread, RunMode: domain.RunModeInPlace,
			ExecutionMode: domain.ExecutionModeInteractive, Status: domain.RunStatusPending,
			Phase: domain.RunPhaseExecuting, ApprovalState: domain.ApprovalStateNone,
			StartedAt: &now, InteractiveInvocationStartedAt: &now,
		}
		token := phases.GenerateIdentityToken(ctx, phases.GenerateIdentityTokenInput{
			Run: run, Task: task, Secret: key, Meta: map[string]string{"web_console_session_id": run.WebConsoleSessionID},
			Deps: phases.Deps{Clock: func() time.Time { return now }},
		})
		require.NotEmpty(t, token)
		require.NoError(t, repos.Runs.CreateTaskAttempt(ctx, task, task, run, nil))
		admitted, err := repos.Runs.AdmitCurrentRun(ctx, run, domain.RunStatusPending, now)
		require.NoError(t, err)
		require.True(t, admitted)
		stored, err := repos.Runs.Get(ctx, run.ID)
		require.NoError(t, err)
		require.NotNil(t, stored)
		return stored, token
	}
	run, token := newRun("native-thread")
	other, otherToken := newRun("other-thread")
	owner := orchestration.New(nil, nil, repos.Runs, orchestration.WithIdentitySecret(key))
	h := &Handler{svc: orchestration.NewHandlerServices(owner)}
	gateway := identity.Principal{
		Kind: identity.ActorService, Subject: BrowserPaneDelegatorRole.Principal("web-console"),
		Audience: BrowserPaneDelegatorRole.Audience, Scopes: []string{browserPaneDelegatorScope}, Verified: true,
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: run.ID.String(), Verified: true}
	otherAgent := identity.Principal{Kind: identity.ActorAgent, Subject: other.ID.String(), Verified: true}
	authorizeMux := http.NewServeMux()
	authorizeMux.HandleFunc("POST "+deviceTargetAuthorizePath, h.AuthorizeDeviceTarget)
	statusMux := http.NewServeMux()
	h.RegisterDeviceTargetStatus(statusMux)
	call := func(path string, p identity.Principal, body any, identityToken, receipt string) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
		if p.Verified {
			req = req.WithContext(identity.WithPrincipal(req.Context(), p))
		}
		if identityToken != "" {
			req.Header.Set(cliutil.HeaderAgentIdentityToken, identityToken)
		}
		if receipt != "" {
			req.Header.Set(deviceTargetGrantHeader, receipt)
		}
		response := httptest.NewRecorder()
		if path == deviceTargetStatusPath {
			statusMux.ServeHTTP(response, req)
		} else {
			AgentOperationMiddleware(authorizeMux).ServeHTTP(response, req)
		}
		return response
	}
	selection := orchestration.DeviceTargetSelection{
		TargetID: "android-device-1", OwnerSubject: run.OwnerSubject,
		WebConsoleSessionID: run.WebConsoleSessionID, ThreadID: run.SessionID,
	}
	offer := map[string]any{"target_id": "host-desktop", "request_turn": true}
	pending := call(deviceTargetAuthorizePath, agent, offer, token, "")
	require.Equal(t, http.StatusOK, pending.Code, pending.Body.String())
	var candidate orchestration.DeviceTargetAuthorization
	require.NoError(t, json.Unmarshal(pending.Body.Bytes(), &candidate))
	require.Equal(t, run.ID, candidate.RunID)
	require.Equal(t, "host-desktop", candidate.TargetID)
	require.NotEmpty(t, candidate.GrantReceipt)
	proof := map[string]string{"target_id": candidate.TargetID}
	require.Equal(t, 200, call(deviceTargetAuthorizePath, agent, proof, token, candidate.GrantReceipt).Code)
	for _, negative := range []struct {
		principal      identity.Principal
		body           any
		token, receipt string
	}{
		{otherAgent, offer, token, ""}, {agent, offer, otherToken, ""}, {gateway, offer, token, ""},
		{agent, proof, token, ""}, {agent, offer, token, candidate.GrantReceipt},
		{agent, map[string]any{"target_id": selection.TargetID, "request_turn": true}, token, ""},
		{agent, map[string]any{"target_id": "host-desktop", "request_turn": true, "run_id": run.ID.String()}, token, ""},
		{agent, map[string]any{"target_id": "host-desktop", "request_turn": true, "native": true}, token, ""},
	} {
		require.Equal(t, 403, call(deviceTargetAuthorizePath, negative.principal, negative.body, negative.token, negative.receipt).Code)
	}
	issued := call(deviceTargetAuthorizePath, gateway, selection, "", "")
	require.Equal(t, http.StatusOK, issued.Code, issued.Body.String())
	require.Equal(t, "no-store", issued.Header().Get("Cache-Control"))
	var decision orchestration.DeviceTargetAuthorization
	require.NoError(t, json.Unmarshal(issued.Body.Bytes(), &decision))
	require.Equal(t, run.ID, decision.RunID)
	require.Equal(t, selection.TargetID, decision.TargetID)
	require.NotEmpty(t, decision.GrantReceipt)
	require.True(t, decision.ExpiresAt.After(now))
	selection.RunID = run.ID
	require.Equal(t, issued.Body.String(), call(deviceTargetAuthorizePath, gateway, selection, "", "").Body.String())
	targetOnly := orchestration.DeviceTargetSelection{TargetID: selection.TargetID}
	agentCheck := call(deviceTargetAuthorizePath, agent, targetOnly, token, decision.GrantReceipt)
	require.Equal(t, http.StatusOK, agentCheck.Code, agentCheck.Body.String())
	require.Equal(t, issued.Body.String(), agentCheck.Body.String())
	check := call(deviceTargetStatusPath, identity.Principal{}, decision, "", "")
	require.Equal(t, http.StatusOK, check.Code, check.Body.String())
	require.JSONEq(t, `{"active":true}`, check.Body.String())

	wrongThread := selection
	wrongThread.ThreadID = other.SessionID
	wrongOwner := selection
	wrongOwner.OwnerSubject = "other-owner"
	wrongSession := selection
	wrongSession.WebConsoleSessionID = "another-workspace-session"
	wrongStatus := decision
	wrongStatus.TargetID = "android-device-2"
	wrongReceipt := decision
	wrongReceipt.GrantReceipt += "x"
	for _, refused := range []*httptest.ResponseRecorder{
		call(deviceTargetAuthorizePath, gateway, wrongThread, "", ""),
		call(deviceTargetAuthorizePath, gateway, wrongOwner, "", ""),
		call(deviceTargetAuthorizePath, gateway, wrongSession, "", ""),
		call(deviceTargetAuthorizePath, gateway, selection, token, decision.GrantReceipt),
		call(deviceTargetAuthorizePath, agent, selection, token, decision.GrantReceipt),
		call(deviceTargetAuthorizePath, agent, orchestration.DeviceTargetSelection{TargetID: wrongStatus.TargetID}, token, decision.GrantReceipt),
		call(deviceTargetAuthorizePath, otherAgent, targetOnly, otherToken, decision.GrantReceipt),
		call(deviceTargetAuthorizePath, agent, targetOnly, token, "wrong-receipt"),
		call(deviceTargetStatusPath, identity.Principal{}, wrongStatus, "", ""),
		call(deviceTargetStatusPath, identity.Principal{}, wrongReceipt, "", ""),
	} {
		require.Equal(t, http.StatusForbidden, refused.Code, refused.Body.String())
	}

	newInvocation := now.Add(time.Second)
	advanced, err := repos.Runs.BeginInteractiveInvocation(ctx, run, domain.RunStatusRunning, run.InteractiveInvocationStartedAt, newInvocation)
	require.NoError(t, err)
	require.True(t, advanced)
	stale := call(deviceTargetStatusPath, identity.Principal{}, decision, "", "")
	require.Equal(t, http.StatusOK, stale.Code, stale.Body.String())
	require.JSONEq(t, `{"active":false}`, stale.Body.String())
	require.Equal(t, http.StatusForbidden, call(deviceTargetAuthorizePath, agent, targetOnly, token, decision.GrantReceipt).Code)

	reissued := call(deviceTargetAuthorizePath, gateway, selection, "", "")
	require.Equal(t, http.StatusOK, reissued.Code, reissued.Body.String())
	require.NoError(t, json.Unmarshal(reissued.Body.Bytes(), &decision))
	run, err = repos.Runs.Get(ctx, run.ID)
	require.NoError(t, err)
	run.Status = domain.RunStatusComplete
	run.IdentityTokenRevokedAt = &newInvocation
	require.NoError(t, repos.Runs.Update(ctx, run))
	terminal := call(deviceTargetStatusPath, identity.Principal{}, decision, "", "")
	require.Equal(t, http.StatusOK, terminal.Code, terminal.Body.String())
	require.JSONEq(t, `{"active":false}`, terminal.Body.String())
	require.Equal(t, http.StatusForbidden, call(deviceTargetAuthorizePath, agent, targetOnly, token, decision.GrantReceipt).Code)
}
