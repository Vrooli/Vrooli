package portability

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"personal-planner/internal/calendar"
)

// Export keeps the synchronous native download available for small workspaces.
// The artifact job streams the same format directly to its private file.
func (s *Store) Export(ctx context.Context, owner string) ([]byte, error) {
	var data bytes.Buffer
	if err := s.writeNative(ctx, owner, &data, nil); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

type exportProgress struct {
	Records int
	Bytes   int64
}

type exportWriter struct {
	out io.Writer
	exportProgress
}

func (w *exportWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > MaxBytes-w.Bytes {
		return 0, ErrTooLarge
	}
	n, err := w.out.Write(data)
	w.Bytes += int64(n)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return n, err
}

func (w *exportWriter) text(s string) error {
	_, err := io.WriteString(w, s)
	return err
}

func (s *Store) writeNative(ctx context.Context, owner string, out io.Writer, notify func(exportProgress) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var zone string
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT timezone FROM actor_planning_profiles WHERE owner_subject=? AND id='default'),'UTC')`, owner).Scan(&zone); err != nil {
		return err
	}
	metadata, err := json.Marshal(struct {
		Format     string `json:"format"`
		Version    int    `json:"version"`
		ExportedAt string `json:"exported_at"`
		Timezone   string `json:"timezone"`
	}{Format, Version, s.clock.Now().UTC().Format(time.RFC3339Nano), zone})
	if err != nil {
		return err
	}
	w := &exportWriter{out: out}
	if err := w.text(strings.TrimSuffix(string(metadata), "}") + `,"collections":{`); err != nil {
		return err
	}
	for i, table := range catalog {
		if i > 0 {
			if err := w.text(","); err != nil {
				return err
			}
		}
		if err := w.text(`"` + table.name + `":[`); err != nil {
			return err
		}
		if err := writeCollection(ctx, tx, owner, table, w, notify); err != nil {
			return err
		}
		if err := w.text("]"); err != nil {
			return err
		}
	}
	if err := w.text("}}"); err != nil {
		return err
	}
	if notify != nil {
		return notify(w.exportProgress)
	}
	return nil
}

func writeCollection(ctx context.Context, tx *sql.Tx, owner string, table collection, w *exportWriter, notify func(exportProgress) error) error {
	query, args := table.selectRows(owner)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("query %s: %w", table.name, err)
	}
	defer rows.Close()
	values := make([]any, len(table.fields))
	dest := make([]any, len(values))
	for i := range values {
		dest[i] = &values[i]
	}
	row := make(record, len(values))
	encoder := json.NewEncoder(w)
	first := true
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if w.Records >= maxRecords {
			return ErrTooLarge
		}
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		for i, col := range table.fields {
			row[col.name] = values[i]
		}
		snapshotFacts(table.name, row)
		if !first {
			if err := w.text(","); err != nil {
				return err
			}
		}
		first = false
		if err := encoder.Encode(row); err != nil {
			return err
		}
		w.Records++
		if notify != nil && w.Records%256 == 0 {
			if err := notify(w.exportProgress); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

func snapshotFacts(collection string, row record) {
	switch collection {
	case "work_items":
		// The original workspace retains live source authority.
		switch row.text("status") {
		case calendar.SourceManagedWorkStatus:
			row["status"] = "open"
		case calendar.SourceReleasedWorkStatus:
			row["status"] = "cancelled"
			row["remaining_minutes"] = int64(0)
		}
	case "focus_sessions":
		// Recorded boundaries remain reviewable after the timer is stopped.
		if row.text("state") == "running" || row.text("state") == "paused" {
			row["state"] = "needs_review"
		}
	case "focus_session_timers":
		row["phase_started_at"] = nil
	}
}
