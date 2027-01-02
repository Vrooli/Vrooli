package fixtureseed

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/vrooli/api-core/database"
)

func TestSeedCommitsAllFixtureWritesTogether(t *testing.T) {
	primary, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	db := database.NewFromPrimary(primary)

	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO users").WithArgs("person@example.test").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("user-id"))
	mock.ExpectExec("INSERT INTO subscriptions").WithArgs(SubscriptionID("person@example.test"), "user-id", "person@example.test", "pro", "fixture_pro", "bundle").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO credit_wallets").WithArgs("person@example.test", int64(25)).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO subscription_tier_limits").WithArgs("pro", int64(25), "bundle").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO subscription_tier_limits").WithArgs("pro", int64(100), "lease-bundle").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	id, err := New(db).Seed(context.Background(), SeedRequest{
		Email: "person@example.test", Tier: "pro", CreditBalance: 25,
		BundleKey: "bundle", LeaseBundleKey: "lease-bundle",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != SubscriptionID("person@example.test") {
		t.Fatalf("subscription id = %q", id)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSeedRollsBackWhenAWriteFails(t *testing.T) {
	primary, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	db := database.NewFromPrimary(primary)

	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO users").WithArgs("person@example.test").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("user-id"))
	mock.ExpectExec("INSERT INTO subscriptions").WithArgs(SubscriptionID("person@example.test"), "user-id", "person@example.test", "pro", "fixture_pro", "bundle").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec("INSERT INTO credit_wallets").WithArgs("person@example.test", int64(25)).WillReturnError(errors.New("write failed"))
	mock.ExpectRollback()

	_, err = New(db).Seed(context.Background(), SeedRequest{Email: "person@example.test", Tier: "pro", CreditBalance: 25, BundleKey: "bundle", LeaseBundleKey: "lease-bundle"})
	if !errors.Is(err, ErrWallet) {
		t.Fatalf("seed error = %v, want ErrWallet", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBalanceReturnsZeroWhenWalletIsMissing(t *testing.T) {
	primary, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	mock.ExpectQuery("SELECT COALESCE\\(balance_credits, 0\\) FROM credit_wallets WHERE customer_email = \\$1").
		WithArgs("missing@example.test").WillReturnRows(sqlmock.NewRows([]string{"balance"}))

	balance, err := New(database.NewFromPrimary(primary)).Balance(context.Background(), "missing@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if balance != 0 {
		t.Fatalf("balance = %d, want zero for a missing wallet", balance)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestZeroBalanceUpdatesTimestamp(t *testing.T) {
	primary, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	mock.ExpectExec("UPDATE credit_wallets SET balance_credits = 0, updated_at = NOW\\(\\) WHERE customer_email = \\$1").
		WithArgs("person@example.test").WillReturnResult(sqlmock.NewResult(0, 1))

	if err := New(database.NewFromPrimary(primary)).ZeroBalance(context.Background(), "person@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
