package accounts

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	_ "modernc.org/sqlite"
)

type grants struct {
	ids map[string]bool
	err error
}

func (g *grants) CanReadAccount(_ context.Context, id string) (bool, error) { return g.ids[id], g.err }

func TestServiceEnforcesCurrentAccountGrants(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	ctx := context.Background()
	for _, a := range []Account{
		{ID: "a", Provider: "gmail", ProviderAccountID: "one", BindingID: "binding-a"},
		{ID: "b", Provider: "gmail", ProviderAccountID: "two", BindingID: "binding-b"},
	} {
		if err := repo.Create(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	policy := &grants{ids: map[string]bool{"a": true}}
	svc := NewService(repo, policy)
	items, incomplete, err := svc.List(ctx)
	if err != nil || incomplete || len(items) != 1 || items[0].ID != "a" {
		t.Fatalf("filtered list: %+v, %v", items, err)
	}
	if _, err = svc.Get(ctx, "b"); !errors.Is(err, ErrDenied) {
		t.Fatalf("ungranted account: %v", err)
	}
	delete(policy.ids, "a")
	if _, err = svc.Get(ctx, "a"); !errors.Is(err, ErrDenied) {
		t.Fatalf("revoked grant: %v", err)
	}
	policy.err = errors.New("authority unavailable")
	if items, _, err = svc.List(ctx); err == nil || items != nil {
		t.Fatalf("authority failure returned data: %+v, %v", items, err)
	}
	if _, _, err = NewService(repo, nil).List(ctx); !errors.Is(err, ErrDenied) {
		t.Fatalf("missing authority: %v", err)
	}
}

type partialPolicy struct{}

func (partialPolicy) CanReadAccount(_ context.Context, id string) (bool, error) {
	switch id {
	case "healthy":
		return true, nil
	case "unavailable":
		return false, ErrBindingUnavailable
	default:
		return false, nil
	}
}

func TestListKeepsHealthyAccountsWhenOneBindingUnavailable(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	for _, a := range []Account{
		{ID: "healthy", Provider: "gmail", ProviderAccountID: "one", BindingID: "one"},
		{ID: "unavailable", Provider: "gmail", ProviderAccountID: "two", BindingID: "two", Address: "private@example.test"},
		{ID: "ungranted", Provider: "gmail", ProviderAccountID: "three", BindingID: "three"},
	} {
		if err = repo.Create(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	items, incomplete, err := NewService(repo, partialPolicy{}).List(context.Background())
	if err != nil || !incomplete || len(items) != 1 || items[0].ID != "healthy" {
		t.Fatalf("partial list: %+v incomplete=%v err=%v", items, incomplete, err)
	}
}
