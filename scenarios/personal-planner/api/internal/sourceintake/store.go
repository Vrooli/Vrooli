package sourceintake

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

var (
	ErrNotFound  = errors.New("this machine job is unavailable")
	ErrConflict  = errors.New("the source sequence already has a different observation")
	ErrWithdrawn = errors.New("this machine job was withdrawn")
)

type sqlStore interface {
	database.SQLExecutor
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

// Store keeps one workspace's machine activity.
type Store struct {
	db    sqlStore
	clock schedule.Clock
}

func NewStore(db sqlStore, clock schedule.Clock) *Store {
	return &Store{db: db, clock: clock}
}

// Entry is one stored observation.
type Entry struct {
	ID     string `json:"id"`
	Intent Intent `json:"intent"`
	State  string `json:"state"`
}

// Deliver records one observation of a machine job.
func (s *Store) Deliver(ctx context.Context, delivery Delivery) (Entry, error) {
	now := s.clock.Now().UTC()
	if err := ValidateDelivery(delivery, now); err != nil {
		return Entry{}, err
	}
	return s.deliverActivity(ctx, delivery, now)
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
