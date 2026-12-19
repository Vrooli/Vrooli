// Package portability transfers private Planner data through a versioned,
// positive allowlist. A portable snapshot carries facts, never authority.
package portability

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
)

const (
	Format     = "personal-planner.workspace"
	Version    = 1
	MaxBytes   = 32 << 20
	maxRecords = 50000
	dateLayout = "2006-01-02"
)

type record map[string]any

func (row record) text(key string) string {
	value, _ := row[key].(string)
	return value
}

func (row record) integer(key string) int64 {
	value, _ := row[key].(int64)
	return value
}

type Preview struct {
	Version          int            `json:"version"`
	ExportedAt       time.Time      `json:"exported_at"`
	Timezone         string         `json:"timezone"`
	Digest           string         `json:"digest"`
	Counts           map[string]int `json:"counts"`
	FocusNeedsReview int            `json:"focus_needs_review"`
	CanRestore       bool           `json:"can_restore"`
	AlreadyRestored  bool           `json:"already_restored"`
}

var (
	ErrDestination = errors.New("choose an empty private workspace to restore this backup")
	ErrPreview     = errors.New("preview this exact backup before confirming restore")
	ErrTooLarge    = errors.New("workspace exceeds the supported backup size")
)

type InvalidSnapshot struct{ Problem string }

func (e InvalidSnapshot) Error() string { return e.Problem }

type transactionDB interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

type Store struct {
	db    transactionDB
	clock schedule.Clock
}

func NewStore(db transactionDB, clock schedule.Clock) *Store {
	return &Store{db: db, clock: clock}
}

// Restore with an empty digest is a dry run. Both paths validate the upload
// and exercise the real inserts and constraints inside one transaction.
// An apply commits the restored records and receipt together.
func (s *Store) Restore(ctx context.Context, owner string, raw []byte, digest string) (Preview, error) {
	if len(raw) > MaxBytes {
		return Preview{}, ErrTooLarge
	}
	return s.restoreReader(ctx, owner, bytes.NewReader(raw), digest, nil, nil, nil)
}

func (s *Store) restoreReader(ctx context.Context, owner string, raw io.ReadSeeker, digest string, onScan, onInsert func(int) error, commit func(*sql.Tx) error) (Preview, error) {
	in, preview, err := readSnapshot(ctx, raw, onScan)
	if err != nil {
		return Preview{}, err
	}
	if digest != "" && digest != preview.Digest {
		return Preview{}, ErrPreview
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Preview{}, err
	}
	defer tx.Rollback()
	// Take SQLite's write lock before checking for conflicting writes.
	// Preview exercises these same writes but always rolls them back.
	if _, err := tx.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision WHERE id='default'`); err != nil {
		return Preview{}, err
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_restore_receipts WHERE digest=?)`, preview.Digest).Scan(&preview.AlreadyRestored)
	if err != nil || preview.AlreadyRestored {
		return preview, err
	}
	empty, err := emptyWorkspace(ctx, tx)
	if err != nil {
		return Preview{}, err
	}
	if !empty {
		if digest != "" {
			return preview, ErrDestination
		}
		return preview, nil
	}
	written := 0
	reportInsert := func() error {
		written++
		if onInsert != nil && written%256 == 0 {
			return onInsert(written)
		}
		return nil
	}
	for _, table := range catalog {
		if preview.Counts[table.name] == 0 {
			continue
		}
		rows, err := in.rows(table.name)
		if err != nil {
			return Preview{}, err
		}
		if err := insertRows(ctx, tx, owner, table, rows, reportInsert); err != nil {
			return Preview{}, err
		}
	}
	preview.CanRestore = true
	if digest == "" {
		return preview, nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO workspace_restore_receipts(digest,restored_at) VALUES(?,?)`, digest, s.clock.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return Preview{}, err
	}
	if commit == nil {
		commit = func(tx *sql.Tx) error { return tx.Commit() }
	}
	if err := commit(tx); err != nil {
		return Preview{}, err
	}
	preview.CanRestore = false
	return preview, nil
}

func emptyWorkspace(ctx context.Context, tx *sql.Tx) (bool, error) {
	// An existing grant could expose newly restored records with matching IDs.
	// The destination must be empty of grants as well as portable facts.
	tables := []string{"provider_connections", "imported_events", "provider_calendar_events", "workspace_restore_receipts", "scheduling_source_intents", "planning_profiles", "availability_rules", "availability_exceptions", "share_grants"}
	for _, table := range catalog {
		if table.name != "calendar_schedule_state" && table.name != "actor_planning_profiles" && table.name != "reminder_preferences" {
			tables = append(tables, table.name)
		}
	}
	for _, table := range tables {
		var occupied bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+quotedIdentifier(table)+")").Scan(&occupied); err != nil {
			return false, err
		}
		if occupied {
			return false, nil
		}
	}
	var changed bool
	err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM calendar_schedule_state WHERE id!='default' OR revision!=1)
		OR EXISTS(SELECT 1 FROM actor_planning_profiles WHERE id!='default' OR revision!=1
			OR timezone!='UTC' OR week_start!='monday' OR reserve_minutes!=60 OR focus_session_minutes!=45)
		OR EXISTS(SELECT 1 FROM reminder_preferences WHERE id!='workspace' OR enabled!=1 OR quiet_start_minutes!=1320 OR quiet_end_minutes!=420 OR lead_minutes!=60)`).Scan(&changed)
	return !changed, err
}

func invalidRecord(table string, index int, problem string) InvalidSnapshot {
	return InvalidSnapshot{fmt.Sprintf("%s record %d %s", table, index+1, problem)}
}

func normalizeFields(table collection, row record) bool {
	present := 0
	for _, col := range table.fields {
		if _, ok := row[col.name]; ok {
			present++
		}
	}
	if present != len(row) {
		return false
	}
	for _, col := range table.fields {
		value, ok := row[col.name]
		if !ok {
			if !col.optional {
				return false
			}
			row[col.name] = zeroValue(col)
			continue
		}
		switch col.kind {
		case "i", "n":
			if value == nil && col.kind == "n" {
				continue
			}
			number, ok := value.(json.Number)
			if !ok {
				return false
			}
			n, err := number.Int64()
			if err != nil || n < -(1<<53-1) || n > 1<<53-1 {
				return false
			}
			row[col.name] = n
		default:
			if value == nil && col.kind == "s" {
				continue
			}
			str, ok := value.(string)
			if !ok || strings.ContainsRune(str, '\x00') {
				return false
			}
		}
	}
	return true
}

// zeroValue is what a field added after a backup was written restores as.
func zeroValue(col field) any {
	switch col.kind {
	case "i":
		return int64(0)
	case "n", "s":
		return nil
	default:
		return ""
	}
}

func insertRows(ctx context.Context, tx *sql.Tx, owner string, table collection, rows *json.Decoder, oneInserted func() error) error {
	query, valueCount := table.insertStatement()
	if table.name == "actor_planning_profiles" {
		if _, err := tx.ExecContext(ctx, `DELETE FROM actor_planning_profiles WHERE owner_subject=? AND id='default'`, owner); err != nil {
			return err
		}
	}
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer stmt.Close()
	ownerQuery := table.insertOwnerStatement()
	for i := 0; rows.More(); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row record
		if err := rows.Decode(&row); err != nil || !normalizeFields(table, row) {
			return invalidRecord(table.name, i, "has invalid or unsupported fields")
		}
		args := make([]any, 0, valueCount)
		for _, col := range table.fields {
			args = append(args, row[col.name])
		}
		if table.owner == "partition" {
			args = append(args, owner)
		}
		if table.name == "calendar_events" {
			start, end, err := calendar.NativeEventRange(eventFromRecord(row))
			if err != nil {
				return invalidRecord(table.name, i, "has invalid event timing")
			}
			args = append(args, start, end)
		}
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			if isConstraint(err) {
				return invalidRecord(table.name, i, "conflicts with a record or violates a storage constraint")
			}
			return err
		}
		if ownerQuery != "" {
			if _, err := tx.ExecContext(ctx, ownerQuery, row["id"], owner); err != nil {
				return err
			}
		}
		if err := oneInserted(); err != nil {
			return err
		}
	}
	return nil
}

func isConstraint(err error) bool {
	var coded interface{ Code() int }
	return errors.As(err, &coded) && (coded.Code()&255) == 19 // SQLITE_CONSTRAINT
}

func eventFromRecord(row record) calendar.Event {
	return calendar.Event{
		ID: row.text("id"), Title: row.text("title"), Subject: row.text("subject"),
		Notes: row.text("notes"), Location: row.text("location"), Availability: row.text("availability"),
		Timezone: row.text("timezone"), AllDay: row.integer("all_day") == 1,
		StartDate: row.text("start_date"), EndDateExclusive: row.text("end_date_exclusive"),
		StartAt: row.text("start_at"), EndAt: row.text("end_at"),
	}
}
