package backgroundbatch

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func TestAdvanceClosesRowsPagesAndContinuesAfterItemFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE jobs (id TEXT PRIMARY KEY, touched INTEGER NOT NULL DEFAULT 0)`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= Limit+1; i++ {
		if _, err := db.Exec(`INSERT INTO jobs (id) VALUES (?)`, fmt.Sprintf("%02d", i)); err != nil {
			t.Fatal(err)
		}
	}

	principalCalls := 0
	var processed []string
	var itemErrors []error
	wantItemError := errors.New("one job failed")
	batch := Batch{
		DB: db,
		Principal: func(context.Context) (identity.Principal, error) {
			principalCalls++
			return identity.Principal{Kind: identity.ActorService, Subject: "worker", Verified: true}, nil
		},
		Process: func(ctx context.Context, id string) error {
			principal, ok := identity.PrincipalFromContext(ctx)
			if !ok || !principal.IsVerified() || principal.Subject != "worker" {
				return errors.New("worker identity missing")
			}
			if _, err := db.ExecContext(ctx, `UPDATE jobs SET touched=touched+1 WHERE id=?`, id); err != nil {
				return err
			}
			processed = append(processed, id)
			if id == "03" {
				return wantItemError
			}
			return nil
		},
		OnError: func(err error) { itemErrors = append(itemErrors, err) },
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cursor, err := batch.Advance(ctx, "", `SELECT id FROM jobs WHERE id>? ORDER BY id LIMIT ?`, "", Limit)
	if err != nil || cursor != "16" {
		t.Fatalf("first cursor=%q err=%v", cursor, err)
	}
	if len(processed) != Limit || len(itemErrors) != 1 || !errors.Is(itemErrors[0], wantItemError) {
		t.Fatalf("first batch processed=%d errors=%v", len(processed), itemErrors)
	}

	cursor, err = batch.Advance(ctx, cursor, `SELECT id FROM jobs WHERE id>? ORDER BY id LIMIT ?`, cursor, Limit)
	if err != nil || cursor != "" || len(processed) != Limit+1 || principalCalls != 2 {
		t.Fatalf("second cursor=%q processed=%d principal calls=%d err=%v", cursor, len(processed), principalCalls, err)
	}
	if processed[len(processed)-1] != "17" {
		t.Fatalf("last processed id=%q, want 17", processed[len(processed)-1])
	}
}
