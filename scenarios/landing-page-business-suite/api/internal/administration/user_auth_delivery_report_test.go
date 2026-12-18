package administration

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestDeliveryReportMetricsUsesServiceStoreAndRequestContext(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	webhookAt := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT COUNT\\(\\*\\) FILTER").WillReturnRows(sqlmock.NewRows([]string{
		"sent", "failed", "delivered", "bounced", "deferred", "dropped", "last_error", "last_webhook_event",
	}).AddRow(5, 2, 3, 1, 1, 0, "provider unavailable", webhookAt))

	ctx := context.WithValue(context.Background(), struct{}{}, "request-scoped")
	service := NewUserAuthService(UserAuthServiceOptions{Store: db})
	metrics, err := service.DeliveryReportMetrics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if metrics.Sent != 5 || metrics.Failed != 2 || metrics.Delivered != 3 || metrics.Bounced != 1 || metrics.Deferred != 1 || metrics.Dropped != 0 {
		t.Fatalf("unexpected delivery metrics: %+v", metrics)
	}
	if metrics.LastError != "provider unavailable" || !metrics.LastWebhookEvent.Equal(webhookAt) {
		t.Fatalf("unexpected delivery diagnostics: %+v", metrics)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
