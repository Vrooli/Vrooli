package aidoor

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestKeyStoreBeginGatewayRunBindsAndChecksRequestScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := KeyStore{DB: db}
	key := Key{ID: "key-1"}
	mock.ExpectExec("INSERT INTO ai_gateway_run_operations").
		WithArgs("operation-1", "key-1", "feature-1", "role-1", "digest-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT key_id,feature_id,role,request_digest FROM ai_gateway_run_operations WHERE operation_id=\\$1").
		WithArgs("operation-1").WillReturnRows(sqlmock.NewRows([]string{"key_id", "feature_id", "role", "request_digest"}).AddRow("key-1", "feature-1", "role-1", "digest-1"))
	if err := store.beginGatewayRun(context.Background(), "operation-1", key, "feature-1", "role-1", "digest-1"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestKeyStoreGatewayRunAndChargedAmountQueriesKeepIdentityScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := KeyStore{DB: db}
	mock.ExpectQuery("SELECT 1 FROM ai_gateway_run_operations WHERE operation_id=\\$1 AND key_id=\\$2").
		WithArgs("operation-1", "key-1").WillReturnRows(sqlmock.NewRows([]string{"found"}).AddRow(1))
	found, err := store.IsGatewayRun(context.Background(), "operation-1", Key{ID: "key-1"})
	if err != nil || !found {
		t.Fatalf("IsGatewayRun = %v, %v", found, err)
	}
	mock.ExpectQuery("SELECT charged_amount FROM business_account_credit_reservations WHERE id=\\$1 AND business_account_id=\\$2").
		WithArgs("operation-1", "account-1").WillReturnRows(sqlmock.NewRows([]string{"charged_amount"}).AddRow(int64(37)))
	charged, err := store.chargedReservationAmount(context.Background(), "operation-1", "account-1")
	if err != nil || charged != 37 {
		t.Fatalf("chargedReservationAmount = %d, %v", charged, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestKeyStoreBeginGatewayRunRejectsScopeConflict(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := KeyStore{DB: db}
	mock.ExpectExec("INSERT INTO ai_gateway_run_operations").
		WithArgs("operation-1", "key-1", "feature-1", "role-1", "digest-1").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT key_id,feature_id,role,request_digest FROM ai_gateway_run_operations WHERE operation_id=\\$1").
		WithArgs("operation-1").WillReturnRows(sqlmock.NewRows([]string{"key_id", "feature_id", "role", "request_digest"}).AddRow("key-other", "feature-1", "role-1", "digest-1"))
	if err := store.beginGatewayRun(context.Background(), "operation-1", Key{ID: "key-1"}, "feature-1", "role-1", "digest-1"); err == nil {
		t.Fatal("expected prior scope conflict")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
