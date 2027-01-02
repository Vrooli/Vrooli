package sceneprep

import (
	"errors"
	"testing"

	testdb "github.com/vrooli/api-core/databasetest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/preparation"
	"image-tools/internal/access"
)

func TestPreparedPhotoAndReviewBelongToOneOwner(t *testing.T) {
	db := testdb.NewSQLite(t)
	if _, err := db.ExecContext(t.Context(), Schema()); err != nil {
		t.Fatal(err)
	}
	s := NewSQLRepository(db)
	a, b := access.WithOwner(t.Context(), "a"), access.WithOwner(t.Context(), "b")
	first := &v1.StoredPhotograph{Id: "same", CreatedAtUnixMs: 1}
	if err := s.Put(a, first); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(b, first.Id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("shared record visible: %v", err)
	}
	if got, err := s.List(b, 10); err != nil || len(got) != 0 {
		t.Fatalf("foreign list: %v %v", got, err)
	}
	if _, err := s.PutReviewOperation(a, "review", "a", first); err != nil {
		t.Fatal(err)
	}
	if _, got, err := s.ReviewOperation(b, "review"); err != nil || got != nil {
		t.Fatalf("foreign review: %v %v", got, err)
	}
	second := &v1.StoredPhotograph{Id: "same", CreatedAtUnixMs: 2}
	if got, err := s.PutReviewOperation(b, "review", "b", second); err != nil || got.CreatedAtUnixMs != 2 {
		t.Fatalf("shared id collision: %v %v", got, err)
	}
	if got, err := s.Get(a, first.Id); err != nil || got.CreatedAtUnixMs != 1 {
		t.Fatal(got, err)
	}
}
