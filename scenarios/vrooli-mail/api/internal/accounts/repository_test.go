package accounts

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	_ "modernc.org/sqlite"
)

func TestAccountIdentityIsolation(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	ctx := context.Background()
	a := Account{ID: "local-a", Provider: "gmail", ProviderAccountID: "opaque-id", BindingID: "binding-a", Address: "a@example.test"}
	b := Account{ID: "local-b", Provider: "other", ProviderAccountID: "opaque-id", BindingID: "binding-b", Address: "b@example.test"}
	for _, item := range []Account{a, b} {
		if err := repo.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []Account{a, b} {
		got, err := repo.Get(ctx, want.ID)
		if err != nil || got != want {
			t.Fatalf("Get(%q) = %+v, %v; want %+v", want.ID, got, err, want)
		}
	}
	duplicate := a
	duplicate.ID = "another-local-id"
	if err := repo.Create(ctx, duplicate); err == nil {
		t.Fatal("duplicate provider identity was accepted")
	}
	got, err := repo.List(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("List = %+v, %v; want two accounts", got, err)
	}
	if _, err := repo.Get(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing account: %v", err)
	}
	if err := repo.Create(ctx, Account{ID: "unbound", Provider: "gmail", ProviderAccountID: "new"}); !errors.Is(err, ErrInvalidAccount) {
		t.Fatalf("unbound account: %v", err)
	}
}
