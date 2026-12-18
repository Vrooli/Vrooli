// Package sqliteutil holds the SQLite spellings that every store must agree on.
// It owns value conversion, placeholder construction, and lock-contention
// classification so two stores cannot drift on the same database contract.
package sqliteutil

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Close releases a database handle when it is present.
func Close(db *sql.DB) error {
	if db == nil {
		return nil
	}
	return db.Close()
}

// IsLockContention reports whether err is SQLite's busy or locked condition.
// Callers retry these; every other error is terminal for the attempt.
func IsLockContention(err error) bool {
	if err == nil {
		return false
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		switch sqliteErr.Code() & 0xff {
		case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "table in the database is locked")
}

// OptionalIntValue renders an optional integer for a driver argument.
func OptionalIntValue(v *int) any { return OptionalValue(v) }

// OptionalValue renders an optional value for a driver argument.
func OptionalValue[T any](v *T) any {
	if v == nil {
		return nil
	}
	return *v
}

// ParseOptionalTime decodes a nullable RFC3339Nano column.
func ParseOptionalTime(v sql.NullString) (*time.Time, error) {
	if !v.Valid || strings.TrimSpace(v.String) == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, v.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ParseRequiredTime decodes an RFC3339Nano column, treating an empty value as
// the zero time.
func ParseRequiredTime(v string) (time.Time, error) {
	if strings.TrimSpace(v) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, v)
}

// Placeholders renders "?,?,?" for an n-argument statement.
func Placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimRight(strings.Repeat("?,", n), ",")
}
