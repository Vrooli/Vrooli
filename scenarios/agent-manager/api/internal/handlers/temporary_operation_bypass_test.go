package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/config"
	"agent-manager/internal/orchestration"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

type temporaryBypassSettingsService struct{ settings config.OrchestrationSettings }

func (s *temporaryBypassSettingsService) GetOrchestrationSettings(context.Context) (*config.OrchestrationSettings, error) {
	copy := s.settings
	return &copy, nil
}

func (s *temporaryBypassSettingsService) UpdateOrchestrationSettings(_ context.Context, settings *config.OrchestrationSettings) error {
	s.settings = *settings
	return nil
}

func (s *temporaryBypassSettingsService) ResetOrchestrationSettings(context.Context) error {
	s.settings = config.DefaultOrchestrationSettings()
	return nil
}

func (s *temporaryBypassSettingsService) SetTemporaryOperationApprovalBypass(_ context.Context, operation string, duration time.Duration) (*config.OrchestrationSettings, error) {
	if err := s.settings.OperationApprovals.SetTemporaryBypass(operation, time.Now(), duration); err != nil {
		return nil, err
	}
	copy := s.settings
	return &copy, nil
}

func TestTemporaryOperationApprovalBypassEndpoint(t *testing.T) {
	service := &temporaryBypassSettingsService{settings: config.DefaultOrchestrationSettings()}
	handler := New(orchestration.HandlerServices{OrchestrationSettingsService: service})
	router := mux.NewRouter()
	handler.RegisterRoutes(router)
	admitted := AgentOperationMiddleware(router)
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: []string{"agent-manager:write"}}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/orchestration-settings/temporary-operation-bypass", strings.NewReader(`{"operation":"run.create","durationMinutes":90}`))
	request = request.WithContext(identity.WithPrincipal(request.Context(), human))
	admitted.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var settings config.OrchestrationSettings
	if err := json.Unmarshal(recorder.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if expiry := settings.OperationApprovals.TemporaryBypassUntil["run.create"]; time.Until(expiry) < 89*time.Minute || time.Until(expiry) > 90*time.Minute {
		t.Fatalf("expiry=%s, expected server-clock expiry about 90 minutes out", expiry)
	}
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/api/v1/orchestration-settings/temporary-operation-bypass", strings.NewReader(`{"operation":"run.create","durationMinutes":0}`))
	request = request.WithContext(identity.WithPrincipal(request.Context(), human))
	admitted.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || len(service.settings.OperationApprovals.TemporaryBypassUntil) != 0 {
		t.Fatalf("clear status=%d settings=%+v body=%s", recorder.Code, service.settings.OperationApprovals.TemporaryBypassUntil, recorder.Body.String())
	}

	for _, principal := range []identity.Principal{
		{},
		{Kind: identity.ActorAgent, Subject: "agent-1", Owner: "owner-1", Verified: true, Scopes: []string{"agent-manager:write"}},
		{Kind: identity.ActorHuman, Subject: "operator", Verified: true},
	} {
		request = httptest.NewRequest(http.MethodPost, "/api/v1/orchestration-settings/temporary-operation-bypass", strings.NewReader(`{"operation":"run.create","durationMinutes":30}`))
		request = request.WithContext(identity.WithPrincipal(request.Context(), principal))
		recorder = httptest.NewRecorder()
		admitted.ServeHTTP(recorder, request)
		if (recorder.Code != http.StatusForbidden && recorder.Code != http.StatusUnauthorized) || len(service.settings.OperationApprovals.TemporaryBypassUntil) != 0 {
			t.Fatalf("unauthorized principal=%+v status=%d settings=%+v", principal, recorder.Code, service.settings.OperationApprovals.TemporaryBypassUntil)
		}
	}

	for _, body := range []string{
		`{"operation":"run.create","durationMinutes":-1}`,
		`{"operation":"unknown","durationMinutes":30}`,
		`{"operation":"run.create","durationMinutes":30,"unexpected":true}`,
	} {
		recorder = httptest.NewRecorder()
		request = httptest.NewRequest(http.MethodPost, "/api/v1/orchestration-settings/temporary-operation-bypass", strings.NewReader(body))
		request = request.WithContext(identity.WithPrincipal(request.Context(), human))
		admitted.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("body=%s status=%d response=%s", body, recorder.Code, recorder.Body.String())
		}
	}
}
