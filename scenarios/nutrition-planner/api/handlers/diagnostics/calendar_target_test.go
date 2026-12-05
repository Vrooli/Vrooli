package diagnostics

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCalendarTargetReportsOnlyConfiguredRemoteDestination(t *testing.T) {
	for _, test := range []struct{ config, want string }{
		{"https://planner.example.test/app", "https://planner.example.test/app"},
		{"https://user:password@planner.example.test", ""},
		{"javascript:alert(1)", ""},
		{"", ""},
	} {
		request := httptest.NewRequest(http.MethodGet, "https://nooch.example.test/api/v1/calendar-target", nil)
		response := httptest.NewRecorder()
		handler := moduleHandler{config: Config{PersonalPlannerUIURL: test.config}}
		handler.calendarTarget(response, request)
		var payload struct{ URL string }
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || response.Code != http.StatusOK || payload.URL != test.want || response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d body=%s error=%v", response.Code, response.Body.String(), err)
		}
	}
}

func TestCalendarTargetUsesDiscoveryOnlyForTheLocalBrowser(t *testing.T) {
	calls := 0
	handler := moduleHandler{config: Config{ResolveExternalURL: func(_ context.Context, scenario, host string) (string, error) {
		calls++
		if scenario != "personal-planner" || host != "localhost" {
			t.Fatalf("unexpected discovery request: %s %s", scenario, host)
		}
		return "http://localhost:21000/planner", nil
	}}}
	for _, test := range []struct{ host, want string }{{"nooch.example.test", ""}, {"localhost:20002", "http://localhost:21000/planner"}} {
		request := httptest.NewRequest(http.MethodGet, "http://"+test.host+"/api/v1/calendar-target", nil)
		response := httptest.NewRecorder()
		handler.calendarTarget(response, request)
		var payload struct{ URL string }
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil || payload.URL != test.want {
			t.Fatalf("host=%s body=%s error=%v", test.host, response.Body.String(), err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected one local discovery, got %d", calls)
	}
}
