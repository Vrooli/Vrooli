// Command outbox-status reports aggregate delivery evidence in an offline
// SQLite snapshot. It has no billing client and never selects event contents.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type report struct {
	Total                  int64 `json:"total"`
	Delivered              int64 `json:"delivered"`
	Pending                int64 `json:"pending"`
	Other                  int64 `json:"other_status"`
	UnacknowledgedAttempts int64 `json:"pending_attempts"`
	MinAttempts            int64 `json:"min_pending_attempts"`
	MaxAttempts            int64 `json:"max_pending_attempts"`
	AckMismatch            int64 `json:"acknowledgment_mismatch"`
	UnparsedClock          int64 `json:"unparsed_pending_timestamps"`
	ClockMismatch          int64 `json:"pending_deadlines_misordered_by_text"`
}

const summary = `SELECT count(*),
 count(*) FILTER (WHERE status='delivered'),
 count(*) FILTER (WHERE status='pending'),
 count(*) FILTER (WHERE status IS NULL OR status NOT IN ('pending','delivered')),
 coalesce(sum(attempts) FILTER (WHERE status='pending'),0),
 coalesce(min(attempts) FILTER (WHERE status='pending'),0),
 coalesce(max(attempts) FILTER (WHERE status='pending'),0),
 count(*) FILTER (WHERE (status='delivered') != (delivered_at IS NOT NULL)),
 count(*) FILTER (WHERE status='pending' AND (julianday(next_attempt_at) IS NULL OR julianday(updated_at) IS NULL)),
 count(*) FILTER (WHERE status='pending' AND
    (next_attempt_at<=updated_at)!=(julianday(next_attempt_at)<=julianday(updated_at)))
 FROM main.monetization_usage_outbox`

func inspect(ctx context.Context, path string) (report, error) {
	var result report
	file, err := filepath.Abs(path)
	if err != nil || path == "" {
		return result, errors.New("supply one offline SQLite snapshot")
	}
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return result, errors.New("snapshot must be an existing regular file")
	}
	for _, suffix := range []string{"-wal", "-journal", "-shm"} {
		if _, err := os.Lstat(file + suffix); !errors.Is(err, os.ErrNotExist) {
			return result, errors.New("use an offline consolidated snapshot without SQLite sidecars")
		}
	}
	source := url.URL{Scheme: "file", Path: file, RawQuery: "mode=ro&immutable=1&_pragma=query_only(1)&_pragma=trusted_schema(0)"}
	db, err := sql.Open("sqlite", source.String())
	if err != nil {
		return result, errors.New("could not open read-only snapshot")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var readonly, table int
	if db.QueryRowContext(ctx, "PRAGMA query_only").Scan(&readonly) != nil || readonly != 1 {
		return result, errors.New("snapshot read-only mode unavailable")
	}
	if db.QueryRowContext(ctx, `SELECT count(*) FROM main.sqlite_schema WHERE type='table' AND name='monetization_usage_outbox' AND rootpage>0`).Scan(&table) != nil || table != 1 {
		return result, errors.New("snapshot lacks the shared outbox table")
	}
	err = db.QueryRowContext(ctx, summary).Scan(&result.Total, &result.Delivered, &result.Pending, &result.Other, &result.UnacknowledgedAttempts, &result.MinAttempts, &result.MaxAttempts, &result.AckMismatch, &result.UnparsedClock, &result.ClockMismatch)
	if err != nil {
		return report{}, errors.New("unrecognized outbox status schema")
	}
	return result, nil
}

func main() {
	path := flag.String("snapshot", "", "path to a consolidated offline SQLite snapshot")
	flag.Parse()
	if flag.NArg() != 0 || *path == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := inspect(ctx, *path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		os.Exit(1)
	}
}
