package probes

import (
	"context"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"github.com/google/uuid"
)

type sqliteRepository struct {
	db    database.SQLExecutor
	clock schedule.Clock
}

// NewSQLiteRepository constructs the production Repository.
func NewSQLiteRepository(db database.SQLExecutor, clk schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clk}
}

// Compile-time guarantee.
var _ Repository = (*sqliteRepository)(nil)

const (
	// RFC3339Nano matches the wire format and the round-trip in scanProbe.
	probeTimeFormat = time.RFC3339Nano

	// defaultListLimit caps List when the caller passes a non-positive limit.
	defaultListLimit = 100

	probeColumns = `id, subdomain, kind, status, latency_ms, status_code, error_msg, created_at`

	insertProbeSQL = `
INSERT INTO probes (id, subdomain, kind, status, latency_ms, status_code, error_msg, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
`
)

func (s *sqliteRepository) Persist(ctx context.Context, r ProbeResult) (ProbeResult, error) {
	stored, err := s.persist(ctx, r)
	if err != nil {
		return ProbeResult{}, err
	}
	if err := s.PruneBefore(ctx, stored.CreatedAt.Add(-HistoryRetentionWindow)); err != nil {
		return ProbeResult{}, err
	}
	return stored, nil
}

// PersistWithoutPrune is used by the scheduler's batched probe cycle. The
// cycle calls PruneBefore once after all rows are written, preventing a
// DELETE after every probe from monopolizing the single SQLite connection.
func (s *sqliteRepository) PersistWithoutPrune(ctx context.Context, r ProbeResult) (ProbeResult, error) {
	return s.persist(ctx, r)
}

func (s *sqliteRepository) persist(ctx context.Context, r ProbeResult) (ProbeResult, error) {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = s.clock.Now().UTC()
	}

	_, err := s.db.ExecContext(ctx, insertProbeSQL,
		r.ID, r.Subdomain, string(r.Kind), string(r.Status),
		r.LatencyMS, r.StatusCode, r.ErrorMsg,
		r.CreatedAt.Format(probeTimeFormat),
	)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("insert probe %q: %w", r.ID, err)
	}
	return r, nil
}

func (s *sqliteRepository) PruneBefore(ctx context.Context, cutoff time.Time) error {
	_, err := s.db.ExecContext(ctx, pruneSQL, cutoff.UTC().Format(probeTimeFormat))
	if err != nil {
		return fmt.Errorf("prune probes before %s: %w", cutoff.UTC().Format(probeTimeFormat), err)
	}
	return nil
}

func (s *sqliteRepository) List(ctx context.Context, subdomain string, limit int) ([]ProbeResult, error) {
	if limit <= 0 {
		limit = defaultListLimit
	}
	query := "SELECT " + probeColumns + " FROM probes"
	var args []any
	if subdomain != "" {
		query += " WHERE subdomain = ?"
		args = append(args, subdomain)
	}
	query += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list probes: %w", err)
	}
	defer rows.Close()

	var results []ProbeResult
	for rows.Next() {
		r, err := scanProbe(rows)
		if err != nil {
			return nil, fmt.Errorf("scan probe: %w", err)
		}
		results = append(results, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate probes: %w", err)
	}
	return results, nil
}

// pairsSQL lists the distinct (subdomain, kind) pairs by jumping along
// idx_probes_subdomain_kind_created from one to the next. The history holds
// millions of probes for a few dozen pairs, and this scenario has a single
// database connection, so a query that reads the history keeps every other
// request waiting.
const pairsSQL = `
WITH RECURSIVE
subs(subdomain) AS (
  SELECT MIN(subdomain) FROM probes
  UNION ALL
  SELECT (SELECT MIN(p.subdomain) FROM probes p WHERE p.subdomain > subs.subdomain)
  FROM subs WHERE subs.subdomain IS NOT NULL
),
pairs(subdomain, kind) AS (
  SELECT subs.subdomain, (SELECT MIN(p.kind) FROM probes p WHERE p.subdomain = subs.subdomain)
  FROM subs WHERE subs.subdomain IS NOT NULL
  UNION ALL
  SELECT pairs.subdomain, (SELECT MIN(p.kind) FROM probes p WHERE p.subdomain = pairs.subdomain AND p.kind > pairs.kind)
  FROM pairs WHERE pairs.kind IS NOT NULL
)`

// latestPerRouteKindSQL selects the newest probe of each pair; of two at the
// same moment, the one with the greater ID.
const latestPerRouteKindSQL = pairsSQL + `
SELECT p.id, p.subdomain, p.kind, p.status, p.latency_ms, p.status_code, p.error_msg, p.created_at
FROM pairs CROSS JOIN probes p ON p.id = (
  SELECT MAX(q.id) FROM probes q
  WHERE q.subdomain = pairs.subdomain AND q.kind = pairs.kind AND q.created_at = (
    SELECT MAX(r.created_at) FROM probes r WHERE r.subdomain = pairs.subdomain AND r.kind = pairs.kind))
WHERE pairs.kind IS NOT NULL
ORDER BY p.subdomain ASC, p.kind ASC
`

// pruneSQL finds the expired probes pair by pair for the same reason.
const pruneSQL = pairsSQL + `
DELETE FROM probes WHERE rowid IN (
  SELECT p.rowid FROM pairs CROSS JOIN probes p
  ON p.subdomain = pairs.subdomain AND p.kind = pairs.kind AND p.created_at < ?
  WHERE pairs.kind IS NOT NULL)
`

func (s *sqliteRepository) LatestPerRoute(ctx context.Context) ([]LatestPair, error) {
	rows, err := s.db.QueryContext(ctx, latestPerRouteKindSQL)
	if err != nil {
		return nil, fmt.Errorf("latest probes per route: %w", err)
	}
	defer rows.Close()

	// Preserve first-seen subdomain order (rows are subdomain-sorted) so
	// Classify output is stable.
	bySub := make(map[string]*LatestPair)
	var order []string
	for rows.Next() {
		r, err := scanProbe(rows)
		if err != nil {
			return nil, fmt.Errorf("scan probe: %w", err)
		}
		pair, ok := bySub[r.Subdomain]
		if !ok {
			pair = &LatestPair{Subdomain: r.Subdomain}
			bySub[r.Subdomain] = pair
			order = append(order, r.Subdomain)
		}
		probe := r
		switch r.Kind {
		case ProbeKindInternal:
			pair.Internal = &probe
		case ProbeKindExternal:
			pair.External = &probe
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate latest probes: %w", err)
	}

	pairs := make([]LatestPair, 0, len(order))
	for _, sub := range order {
		pairs = append(pairs, *bySub[sub])
	}
	return pairs, nil
}

// rowScanner unifies *sql.Row and *sql.Rows under their common Scan
// surface so scanProbe works for both single-row and multi-row reads.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanProbe(sc rowScanner) (ProbeResult, error) {
	var (
		r          ProbeResult
		kindRaw    string
		statusRaw  string
		createdRaw string
	)
	if err := sc.Scan(&r.ID, &r.Subdomain, &kindRaw, &statusRaw,
		&r.LatencyMS, &r.StatusCode, &r.ErrorMsg, &createdRaw); err != nil {
		return ProbeResult{}, err
	}
	r.Kind = ProbeKind(kindRaw)
	r.Status = ProbeStatus(statusRaw)
	created, err := time.Parse(probeTimeFormat, createdRaw)
	if err != nil {
		return ProbeResult{}, fmt.Errorf("parse created_at %q: %w", createdRaw, err)
	}
	r.CreatedAt = created
	return r, nil
}
