package componenttests

import (
	"context"
	"database/sql"
	"log"
	"sync"
)

// Report retention is one rule, applied after every save and once at startup.
//
// A report is KEPT, whatever the budget, when it is evidence about a version
// that still exists in the library and is one of:
//   - the newest report of that version for its closure setting: what a reader
//     or the catalog sees as the version's current evidence; or
//   - the first passing report or the first failing report of the version,
//     the anchors of its history (recorded by the rollup).
//
// A draft that its release has superseded (the library holds a report for the
// version the draft became) keeps nothing: its history now belongs to the
// release. Reports of versions no longer in the library keep nothing either.
//
// Every other report is EVICTABLE. Evictable reports are removed when they are
// not among the newest reportsPerVersion of their version, when their draft was
// superseded, and, oldest first, until the evictable rows fit reportEvictableBudget.
// The budget is spent on evictable rows only: kept evidence is never traded
// against it, so a large anchor set cannot wipe other callers' fresh reports
// (it once did, on every save).
//
// The report being saved is never removed by its own save, so a successful Save
// always leaves its exact ID readable.
const (
	reportsPerVersion int = 5
	// reportEvictableBudget bounds the stored bytes (plain JSON plus compressed
	// snapshots) of evictable reports.
	reportEvictableBudget int64 = 128 * 1024 * 1024
	// reportKeptWarnBytes is where kept evidence is large enough to deserve a
	// look: it is not evicted, but nothing else bounds it.
	reportKeptWarnBytes int64 = 256 * 1024 * 1024
)

// retentionRules defines, as CTEs over component_test_reports, which reports
// are kept (kept), superseded (superseded) and how big each is (sized).
const retentionRules = `
live AS (SELECT DISTINCT library_id, version FROM component_versions),
superseded AS (
  SELECT r.id FROM component_test_reports r
  WHERE instr(r.root_version, '-draft.') > 0
    AND EXISTS (
      SELECT 1 FROM component_test_reports release
      WHERE release.root_library_id = r.root_library_id
        AND release.root_version = substr(r.root_version, 1, instr(r.root_version, '-draft.') - 1))
),
heads AS (
  SELECT id FROM (
    SELECT id, ROW_NUMBER() OVER (PARTITION BY root_library_id, root_version, include_closure ORDER BY created_at DESC, id DESC) AS head_rank
    FROM component_test_reports
  ) WHERE head_rank = 1
),
anchors AS (
  SELECT first_pass_report_id AS id FROM component_version_test_rollup WHERE first_pass_report_id <> ''
  UNION
  SELECT first_fail_report_id FROM component_version_test_rollup WHERE first_fail_report_id <> ''
),
kept AS (
  SELECT r.id FROM component_test_reports r
  JOIN live ON live.library_id = r.root_library_id AND live.version = r.root_version
  WHERE (r.id IN (SELECT id FROM heads) OR r.id IN (SELECT id FROM anchors))
    AND r.id NOT IN (SELECT id FROM superseded)
),
sized AS (
  SELECT id, created_at, length(results_json) + length(accessibility_gz) AS bytes FROM component_test_reports
)`

var keptWarnOnce sync.Once

// applyRetention runs the rule inside tx. preserveID is exempt (the report just
// saved); startup passes "".
func applyRetention(ctx context.Context, tx *sql.Tx, evictableBudget int64, preserveID string) error {
	if _, err := tx.ExecContext(ctx, `
WITH `+retentionRules+`,
ranked AS (
  SELECT id, ROW_NUMBER() OVER (PARTITION BY root_library_id, root_version ORDER BY created_at DESC, id DESC) AS version_rank
  FROM component_test_reports
),
candidates AS (
  SELECT sized.id, sized.created_at, sized.bytes,
    (ranked.version_rank > ? OR sized.id IN (SELECT id FROM superseded)) AS doomed
  FROM sized JOIN ranked ON ranked.id = sized.id
  WHERE sized.id NOT IN (SELECT id FROM kept) AND sized.id <> ?
),
survivors AS (
  SELECT id, bytes, SUM(bytes) OVER (ORDER BY created_at ASC, id ASC) AS cumulative FROM candidates WHERE NOT doomed
),
excess AS (SELECT COALESCE(SUM(bytes), 0) - ? AS bytes FROM candidates WHERE NOT doomed)
DELETE FROM component_test_reports WHERE id IN (
  SELECT id FROM candidates WHERE doomed
  UNION
  SELECT survivors.id FROM survivors, excess WHERE survivors.cumulative - survivors.bytes < excess.bytes
)`, reportsPerVersion, preserveID, evictableBudget); err != nil {
		return err
	}
	var keptBytes int64
	if err := tx.QueryRowContext(ctx, `WITH `+retentionRules+` SELECT COALESCE(SUM(bytes), 0) FROM sized WHERE id IN (SELECT id FROM kept)`).Scan(&keptBytes); err != nil {
		return err
	}
	if keptBytes > reportKeptWarnBytes {
		keptWarnOnce.Do(func() {
			log.Printf("component test reports: kept evidence is %d MiB, over the %d MiB it is expected to fit; it is never evicted, so look at what the rollup anchors", keptBytes>>20, reportKeptWarnBytes>>20)
		})
	}
	return nil
}
