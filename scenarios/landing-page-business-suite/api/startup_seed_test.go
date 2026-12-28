package main

import (
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"landing-page-business-suite-api/internal/delivery"
)

func TestApplyRuntimeSchemaReleasesLockAfterFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	failure := errors.New("schema inspection failed")
	mock.ExpectExec("SELECT pg_advisory_lock").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT EXISTS.*information_schema.tables").WillReturnError(failure)
	mock.ExpectQuery("SELECT pg_advisory_unlock").
		WillReturnRows(sqlmock.NewRows([]string{"unlocked"}).AddRow(true))

	if err := applyRuntimeSchema(db); !errors.Is(err, failure) {
		t.Fatalf("schema failure = %v, want %v", err, failure)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSeedDownloadDefaultsUsesExactOwnerCatalogOnly(t *testing.T) {
	apps, err := delivery.DefaultDownloadSeed()
	if err != nil {
		t.Fatal(err)
	}
	// Which apps the catalog holds is the seed's own test; this one is about
	// writing exactly what it holds.
	if len(apps) == 0 {
		t.Fatal("seed holds no apps")
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	for _, app := range apps {
		mock.ExpectExec(regexp.QuoteMeta("INSERT INTO download_apps")).WillReturnResult(sqlmock.NewResult(1, 1))
		for range app.Platforms {
			mock.ExpectExec(regexp.QuoteMeta("INSERT INTO download_assets")).WillReturnResult(sqlmock.NewResult(1, 1))
		}
	}
	mock.ExpectExec(regexp.QuoteMeta("UPDATE download_apps")).WithArgs("business_suite").WillReturnResult(sqlmock.NewResult(0, 1))

	if err := seedDownloadDefaults(db, apps); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
