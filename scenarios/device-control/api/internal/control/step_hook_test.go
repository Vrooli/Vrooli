package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStepHookBindingValidation(t *testing.T) {
	valid := &StepHookBinding{URL: "https://control.example/api", Token: "token-1234"}
	require.NoError(t, validateStepHookBinding(valid))
	for _, binding := range []*StepHookBinding{
		nil,
		{URL: "", Token: "token-1234"},
		{URL: "ftp://control.example/api", Token: "token-1234"},
		{URL: "https://user:pass@control.example/api", Token: "token-1234"},
		{URL: "https://control.example/api?token=1", Token: "token-1234"},
		{URL: "https://control.example/api#frag", Token: "token-1234"},
		{URL: "https://control.example/api", Token: "short"},
		{URL: "https://control.example/api", Token: "token with space"},
		{URL: "https://control.example/api", Token: "token\r\ninjected"},
	} {
		require.Error(t, validateStepHookBinding(binding), "%+v", binding)
	}
}

func TestNodeFlowStepHookContinuesAndHaltsBeforeEffects(t *testing.T) {
	svc, fixture := sessionTestService(t)
	ctx := context.Background()
	lease, err := svc.Acquire("session-device", "owner", time.Minute)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = svc.ReleaseContext(context.Background(), lease.ID) })

	var mu sync.Mutex
	var calls []RemoteBatchStepRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "hook-token-1234", r.Header.Get(AgentSessionBatchHookHeader))
		var request RemoteBatchStepRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		mu.Lock()
		calls = append(calls, request)
		callNumber := len(calls)
		mu.Unlock()
		if callNumber == 2 {
			_ = json.NewEncoder(w).Encode(RemoteBatchStepDecision{Halt: true, Disposition: "not_executed", Message: "steering arrived"})
			return
		}
		_ = json.NewEncoder(w).Encode(RemoteBatchStepDecision{Halt: false})
	}))
	defer server.Close()

	flow := Flow{Steps: []Step{
		{ID: "session-1", Kind: "key", Target: "KEYCODE_BACK"},
		{ID: "session-2", Kind: "key", Target: "KEYCODE_BACK"},
		{ID: "session-3", Kind: "key", Target: "KEYCODE_BACK"},
	}}
	result, err := svc.RunWithRouteCaptureAndStepHook(ctx, flow, "session-device", "owner", lease.LeaseToken, false, nil, &StepHookBinding{
		URL: server.URL, Token: "hook-token-1234",
	})
	require.NoError(t, err)
	require.Equal(t, "stopped", result.Disposition)
	require.Len(t, result.Chapters, 2)
	require.Equal(t, "passed", result.Chapters[0].Disposition)
	require.Equal(t, "not_executed", result.Chapters[1].Disposition)
	require.Equal(t, "steering arrived", result.Chapters[1].Message)
	require.Len(t, calls, 2)
	require.Equal(t, "session-1", calls[0].StepID)
	require.Equal(t, "key", calls[0].Kind)
	require.Equal(t, "session-2", calls[1].StepID)
	require.Len(t, fixture.Calls(), 1, "only the first admitted key may reach the device")
}

func TestNodeFlowStepHookFailsClosedWhenUnavailableOrInvalid(t *testing.T) {
	svc, fixture := sessionTestService(t)
	ctx := context.Background()
	lease, err := svc.Acquire("session-device", "owner", time.Minute)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = svc.ReleaseContext(context.Background(), lease.ID) })
	flow := Flow{Steps: []Step{{ID: "session-1", Kind: "key", Target: "KEYCODE_BACK"}}}

	_, err = svc.RunWithRouteCaptureAndStepHook(ctx, flow, "session-device", "owner", lease.LeaseToken, false, nil, &StepHookBinding{
		URL: "ftp://invalid", Token: "hook-token-1234",
	})
	require.ErrorContains(t, err, "step hook url")
	require.Empty(t, fixture.Calls(), "an invalid hook must fail before any device effect")

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	result, err := svc.RunWithRouteCaptureAndStepHook(ctx, flow, "session-device", "owner", lease.LeaseToken, false, nil, &StepHookBinding{
		URL: failing.URL, Token: "hook-token-1234",
	})
	require.NoError(t, err)
	require.Equal(t, "stopped", result.Disposition)
	require.Len(t, result.Chapters, 1)
	require.Equal(t, "not_executed", result.Chapters[0].Disposition)
	require.Contains(t, result.Chapters[0].Message, "status 503")
	require.Empty(t, fixture.Calls(), "a failing hook must stop before the device effect")

	invalidDecision := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"halt":true,"disposition":"passed","message":"bogus"}`))
	}))
	defer invalidDecision.Close()
	result, err = svc.RunWithRouteCaptureAndStepHook(ctx, flow, "session-device", "owner", lease.LeaseToken, false, nil, &StepHookBinding{
		URL: invalidDecision.URL, Token: "hook-token-1234",
	})
	require.NoError(t, err)
	require.Len(t, result.Chapters, 1)
	require.Equal(t, "not_executed", result.Chapters[0].Disposition)
	require.Contains(t, result.Chapters[0].Message, "unsupported halt disposition")
	require.Empty(t, fixture.Calls())
}
