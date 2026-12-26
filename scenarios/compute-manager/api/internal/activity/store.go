// Package activity keeps the record of what happened, computes what needs a
// person from live facts, and sends each of those once.
package activity

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

//go:embed schema.sql
var schema string

// Schema is this domain's tables.
func Schema() string { return schema }

// Kinds of entry. The contract lists them all; these are the ones this package
// and its callers spell in code.
const (
	StillCharging   = "still_charging"
	NeverStarted    = "never_started"
	NotAnswering    = "not_answering"
	NothingWatching = "nothing_watching"
	KeyRefused      = "key_refused"
	OverLimit       = "over_limit"
	FilesWaiting    = "files_waiting"
	FilesAtRisk     = "files_at_risk"
	LeftoverFound   = "leftover_found"
	Saving          = "saving"
	RoundMissed     = "round_missed"
	RoundsEnd       = "rounds_end"
	Ended           = "ended"
	Removed         = "removed"
)

// Entry is one thing that happened, or one thing that needs a person.
type Entry struct {
	// ID is optional when recording. A caller that may record the same event
	// twice passes its own, and the second one is ignored.
	ID           string
	Kind         string
	SubjectID    string
	SubjectName  string
	ProviderName string
	Amount       *sharedv1.Money
	// At is when it happened. For an open fact it is since when, and stays the
	// same while the fact holds.
	At time.Time
	// Which tells an open fact from another of its kind, for one whose time
	// moves while it holds.
	Which string
	// Limit and Due are what an open OverLimit fact compares.
	Limit, Due *sharedv1.Money
	Detail     string
	// By is person, watcher, this_computer or an agent's name.
	By          string
	OperationID string
}

// Recorder is what other domains write through.
type Recorder interface {
	Record(ctx context.Context, e Entry) error
}

// Store holds the record and the notice choices.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

const columns = `id,kind,subject_id,subject_name,provider_name,currency,micros,at,detail,by_actor,operation_id`

// Record appends one entry.
func (s *Store) Record(ctx context.Context, e Entry) error {
	if strings.TrimSpace(e.Kind) == "" {
		return errors.New("an activity entry needs a kind")
	}
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.At.IsZero() {
		e.At = s.now()
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO activity_entries(`+columns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
		e.ID, e.Kind, e.SubjectID, e.SubjectName, e.ProviderName, e.Amount.GetCurrency(), e.Amount.GetMicros(), e.At.UTC().Format(timeLayout), e.Detail, e.By, e.OperationID)
	if err != nil {
		return fmt.Errorf("record activity: %w", err)
	}
	return nil
}

// Happened lists the newest entries first. beforeID continues after a page.
func (s *Store) Happened(ctx context.Context, limit int, beforeID string) ([]Entry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.read(ctx, `WHERE ?1='' OR (at,id) < (SELECT at,id FROM activity_entries WHERE id=?1) ORDER BY at DESC,id DESC LIMIT ?2`, beforeID, limit)
}

// Since lists entries of one kind from a moment on, oldest first.
func (s *Store) Since(ctx context.Context, kind string, from time.Time) ([]Entry, error) {
	return s.read(ctx, `WHERE kind=?1 AND at>=?2 ORDER BY at,id`, kind, from.UTC().Format(timeLayout))
}

func (s *Store) read(ctx context.Context, where string, args ...any) ([]Entry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+columns+` FROM activity_entries `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("read activity: %w", err)
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		var currency, at string
		var micros int64
		if err := rows.Scan(&e.ID, &e.Kind, &e.SubjectID, &e.SubjectName, &e.ProviderName, &currency, &micros, &at, &e.Detail, &e.By, &e.OperationID); err != nil {
			return nil, err
		}
		if currency != "" {
			e.Amount = &sharedv1.Money{Currency: currency, Micros: micros}
		}
		if e.At, err = time.Parse(timeLayout, at); err != nil {
			return nil, fmt.Errorf("read activity %s: %w", e.ID, err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Settings are the notice choices.
type Settings struct {
	NeedsYou, RentalEnded, Savings bool
	// Recipient is the person notices go to. Empty means nobody yet.
	Recipient string
	// Problem is why the last notice could not be sent.
	Problem string
}

// Settings reads the choices. Every notice is wanted until a person says
// otherwise.
func (s *Store) Settings(ctx context.Context) (Settings, error) {
	out := Settings{NeedsYou: true, RentalEnded: true, Savings: true}
	err := s.DB.QueryRowContext(ctx, `SELECT needs_you,rental_ended,savings,recipient,problem FROM activity_notice_settings WHERE id=1`).
		Scan(&out.NeedsYou, &out.RentalEnded, &out.Savings, &out.Recipient, &out.Problem)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	return out, err
}

// SaveSettings stores the choices of a verified person.
func (s *Store) SaveSettings(ctx context.Context, v Settings) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO activity_notice_settings(id,needs_you,rental_ended,savings,recipient,problem) VALUES(1,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET needs_you=excluded.needs_you,rental_ended=excluded.rental_ended,savings=excluded.savings,recipient=excluded.recipient,problem=excluded.problem`,
		v.NeedsYou, v.RentalEnded, v.Savings, v.Recipient, v.Problem)
	return err
}

func (s *Store) setProblem(ctx context.Context, problem string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE activity_notice_settings SET problem=? WHERE id=1`, problem)
	return err
}

func (s *Store) sent(ctx context.Context) (map[string]bool, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT fact FROM activity_notices_sent`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var fact string
		if err := rows.Scan(&fact); err != nil {
			return nil, err
		}
		out[fact] = true
	}
	return out, rows.Err()
}

func (s *Store) markSent(ctx context.Context, fact string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO activity_notices_sent(fact,sent_at) VALUES(?,?) ON CONFLICT(fact) DO NOTHING`, fact, s.now().Format(timeLayout))
	return err
}

func (s *Store) forgetSent(ctx context.Context, fact string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM activity_notices_sent WHERE fact=?`, fact)
	return err
}
