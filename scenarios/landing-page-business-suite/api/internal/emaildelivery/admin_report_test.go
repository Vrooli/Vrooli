package emaildelivery

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdminDetailsReadsRoutedStoreSections(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT provider_id, window_key").WillReturnRows(sqlmock.NewRows([]string{"provider_id", "window_key", "used_count", "ceiling", "window_started_at", "window_ends_at"}).AddRow("smtp", "hour", 3, 10, now, now.Add(time.Hour)))
	mock.ExpectQuery("SELECT priority, COUNT").WillReturnRows(sqlmock.NewRows([]string{"priority", "count", "age"}).AddRow(4, 2, int64(15)))
	mock.ExpectQuery("SELECT percentile_cont").WillReturnRows(sqlmock.NewRows([]string{"median"}).AddRow(8.5))
	mock.ExpectQuery("SELECT id::text, purpose, recipient").WithArgs("person@example.test", "message-1").WillReturnRows(sqlmock.NewRows([]string{"id", "purpose", "recipient", "requested_at", "provider_id", "accepted_at", "status", "last_error", "provider_message_id"}).AddRow("outbox-1", "signin", "person@example.test", now, "smtp", now.Add(time.Second), "sent", nil, "provider-1"))
	mock.ExpectQuery("SELECT attempt_number, provider_id").WithArgs("outbox-1").WillReturnRows(sqlmock.NewRows([]string{"attempt_number", "provider_id", "outcome", "diagnostic_code", "provider_message_id", "started_at", "finished_at"}).AddRow(1, "smtp", "accepted", nil, "provider-1", now, now.Add(time.Second)))

	ctx := context.WithValue(context.Background(), struct{}{}, "request")
	result := AdminDetails(ctx, db, "person@example.test", "message-1")
	if len(result["quotas"].([]map[string]any)) != 1 {
		t.Fatalf("quota report = %#v", result["quotas"])
	}
	queue := result["queue_health"].(map[string]any)
	if queue["oldest_wait_seconds"] != int64(15) {
		t.Fatalf("queue report = %#v", queue)
	}
	history := result["history"].([]map[string]any)
	if len(history) != 1 || history[0]["attempts"].([]map[string]any)[0]["attempt"] != 1 {
		t.Fatalf("message history = %#v", history)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
