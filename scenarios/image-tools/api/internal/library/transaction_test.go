package library

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestLibraryTransactionOwnershipAndRollback(t *testing.T) {
	r, db := newLibraryRepository(t)
	ctx := t.Context()
	lib, err := r.CreateLibrary(ctx, "alice", "Original", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		owner, id string
		want      error
	}{
		{"", lib.ID, ErrInvalid}, {"alice", " ", ErrInvalid}, {"bob", lib.ID, ErrNotFound}, {"alice", "missing", ErrNotFound},
	} {
		err = r.writeLibrary(ctx, tt.owner, tt.id, func(*sql.Tx) error {
			t.Fatal("unauthorized transaction reached callback")
			return nil
		})
		if !errors.Is(err, tt.want) {
			t.Errorf("%+v: %v", tt, err)
		}
	}
	write := func(tx *sql.Tx) (string, error) {
		_, err := tx.ExecContext(ctx, "UPDATE photo_library SET name='Saved' WHERE id=?", lib.ID)
		return "ok", err
	}
	refused := errors.New("no room for history")
	out, err := withLibraryTx(ctx, r, "alice", lib.ID, func(tx *sql.Tx) (string, error) {
		result, err := write(tx)
		if err != nil {
			t.Fatal(err)
		}
		return result, refused
	})
	if out != "" || !errors.Is(err, refused) {
		t.Fatalf("failed edit returned %q, %v", out, err)
	}
	cancelled, stop := context.WithCancel(ctx)
	defer stop()
	out, err = withLibraryTx(cancelled, r, "alice", lib.ID, func(tx *sql.Tx) (string, error) {
		result, err := write(tx)
		stop()
		return result, err
	})
	if err == nil || out != "" {
		t.Fatalf("canceled edit returned %q, %v", out, err)
	}
	var name string
	if err := db.QueryRow("SELECT name FROM photo_library WHERE id=?", lib.ID).Scan(&name); err != nil || name != "Original" {
		t.Fatalf("after rollback %s, %v", name, err)
	}
	out, err = withLibraryTx(ctx, r, "alice", lib.ID, write)
	if err != nil || out != "ok" {
		t.Fatal(out, err)
	}
	if err := db.QueryRow("SELECT name FROM photo_library WHERE id=?", lib.ID).Scan(&name); err != nil || name != "Saved" {
		t.Fatalf("after commit %s, %v", name, err)
	}
}
