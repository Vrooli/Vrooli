package componenttests

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
)

// A report row stores its payload in two parts. Accessibility snapshots (the
// axe output of every story, 87% of a report's bytes and almost entirely
// repeated structure) live gzipped in accessibility_gz; everything else stays
// plain JSON in results_json, so the gates that scan the table never read the
// snapshots and a row is about a twentieth of its former size. A row written
// before the split carries its snapshots inline in results_json and decodes
// the same way; ApplyRetention moves them once.

type accessibilitySnapshot struct {
	Result   int    `json:"r"`
	Evidence int    `json:"e"`
	JSON     string `json:"j"`
}

// encodePayload returns the plain-JSON part and the compressed snapshots of a
// report envelope. It never changes the envelope it is given.
func encodePayload(envelope persistedEnvelope) (plain string, accessibility []byte, err error) {
	results := make([]Result, len(envelope.Results))
	copy(results, envelope.Results)
	var snapshots []accessibilitySnapshot
	for i := range results {
		if len(results[i].Evidence) == 0 {
			continue
		}
		evidence := make([]Evidence, len(results[i].Evidence))
		copy(evidence, results[i].Evidence)
		for j := range evidence {
			if evidence[j].AccessibilityJSON == "" {
				continue
			}
			snapshots = append(snapshots, accessibilitySnapshot{Result: i, Evidence: j, JSON: evidence[j].AccessibilityJSON})
			evidence[j].AccessibilityJSON = ""
		}
		results[i].Evidence = evidence
	}
	envelope.Results = results
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return "", nil, err
	}
	// An empty blob, never NULL: the column is NOT NULL.
	accessibility = []byte{}
	if len(snapshots) > 0 {
		if accessibility, err = gzipJSON(snapshots); err != nil {
			return "", nil, err
		}
	}
	return string(encoded), accessibility, nil
}

// decodePayload is the inverse of encodePayload for a stored row, and also
// reads rows written before the split.
func decodePayload(plain string, accessibility []byte) (persistedEnvelope, error) {
	envelope, err := decodePersistedResults(plain)
	if err != nil || len(accessibility) == 0 {
		return envelope, err
	}
	var snapshots []accessibilitySnapshot
	if err := gunzipJSON(accessibility, &snapshots); err != nil {
		return envelope, fmt.Errorf("decode report accessibility snapshots: %w", err)
	}
	for _, snapshot := range snapshots {
		if snapshot.Result >= len(envelope.Results) || snapshot.Evidence >= len(envelope.Results[snapshot.Result].Evidence) {
			return envelope, fmt.Errorf("accessibility snapshot %d/%d has no evidence row", snapshot.Result, snapshot.Evidence)
		}
		envelope.Results[snapshot.Result].Evidence[snapshot.Evidence].AccessibilityJSON = snapshot.JSON
	}
	return envelope, nil
}

func gzipJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	writer, err := gzip.NewWriterLevel(&buffer, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(writer).Encode(value); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func gunzipJSON(raw []byte, into any) error {
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	defer reader.Close()
	decoded, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	return json.Unmarshal(decoded, into)
}

// legacyCompactionBatch bounds how many rows one transaction rewrites, so a
// large old database is converted without holding the write lock for long.
const legacyCompactionBatch = 25

type compactionDB interface {
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// compactLegacyReports moves the inline accessibility snapshots of rows
// written before the split into the compressed column. It is idempotent: a
// converted row no longer carries the inline field.
func compactLegacyReports(ctx context.Context, db compactionDB) error {
	after := ""
	for {
		ids, err := legacyReportIDs(ctx, db, after, legacyCompactionBatch)
		if err != nil || len(ids) == 0 {
			return err
		}
		after = ids[len(ids)-1]
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := compactReport(ctx, tx, id); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("compact report %s: %w", id, err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
}

func legacyReportIDs(ctx context.Context, db compactionDB, after string, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM component_test_reports WHERE id > ? AND length(accessibility_gz) = 0 AND instr(results_json, '"accessibilityJson":"') > 0 ORDER BY id LIMIT ?`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func compactReport(ctx context.Context, tx *sql.Tx, id string) error {
	var plain string
	if err := tx.QueryRowContext(ctx, `SELECT results_json FROM component_test_reports WHERE id = ?`, id).Scan(&plain); err != nil {
		return err
	}
	envelope, err := decodePersistedResults(plain)
	if err != nil {
		return err
	}
	compact, accessibility, err := encodePayload(envelope)
	if err != nil {
		return err
	}
	if len(accessibility) == 0 {
		return nil // nothing movable: the text only appears inside some other field
	}
	_, err = tx.ExecContext(ctx, `UPDATE component_test_reports SET results_json = ?, accessibility_gz = ? WHERE id = ?`, compact, accessibility, id)
	return err
}
