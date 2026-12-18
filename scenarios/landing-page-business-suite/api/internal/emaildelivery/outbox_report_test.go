package emaildelivery

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestStatusCounts(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT status, COUNT\\(\\*\\) FROM email_outbox GROUP BY status").WillReturnRows(
		sqlmock.NewRows([]string{"status", "count"}).AddRow("pending", 2).AddRow("sent", 4),
	)
	counts, err := StatusCounts(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if counts["pending"] != 2 || counts["sent"] != 4 || len(counts) != 2 {
		t.Fatalf("unexpected outbox status counts: %#v", counts)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
