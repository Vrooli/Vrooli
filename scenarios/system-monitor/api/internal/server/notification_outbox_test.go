package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/repository"
)

type notificationOutboxStub struct {
	records []repository.AlertNotificationOutboxRecord
}

func (s notificationOutboxStub) CreateAlertWithNotification(context.Context, *models.Alert, repository.AlertNotificationIntent) error {
	return nil
}
func (s notificationOutboxStub) UpdateAlertWithNotification(context.Context, *models.Alert, repository.AlertNotificationIntent) error {
	return nil
}
func (s notificationOutboxStub) PendingAlertNotifications(context.Context, time.Time, int) ([]repository.AlertNotificationOutboxRecord, error) {
	return nil, nil
}
func (s notificationOutboxStub) RecordAlertNotificationAttempt(context.Context, string, time.Time, bool, bool, string, *time.Time) error {
	return nil
}
func (s notificationOutboxStub) AlertNotificationOutbox(_ context.Context, alertID string) ([]repository.AlertNotificationOutboxRecord, error) {
	if alertID != "alert-1" {
		return nil, nil
	}
	return s.records, nil
}

func TestAlertNotificationOutboxStatusRoute(t *testing.T) {
	updated := time.Date(2026, 12, 21, 21, 45, 0, 0, time.UTC)
	outbox := notificationOutboxStub{records: []repository.AlertNotificationOutboxRecord{{ID: "alert-1:opened", State: "retryable_failure", Attempts: 1, LastError: "events unavailable", UpdatedAt: updated, EventType: "system_monitor.alert.notification.v1"}}}
	mux := http.NewServeMux()
	registerAlertNotificationOutboxRoute(mux, outbox)
	request := httptest.NewRequest("GET", "/api/v1/alerts/alert-1/notification-outbox", nil)
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != 200 {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("content type = %q", recorder.Header().Get("Content-Type"))
	}
	var response struct {
		AlertID       string                                     `json:"alert_id"`
		Notifications []repository.AlertNotificationOutboxRecord `json:"notifications"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.AlertID != "alert-1" || len(response.Notifications) != 1 || response.Notifications[0].State != "retryable_failure" {
		t.Fatalf("response = %+v", response)
	}
	if string(recorder.Body.Bytes()) == "" {
		t.Fatal("empty response")
	}
}
