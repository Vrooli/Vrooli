package verification

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

const (
	evidenceLifetime  = 7 * 24 * time.Hour
	handoffLifetime   = contract.MaxWorkerLease
	claimLifetime     = contract.MaxExecution + 15*time.Second
	maxConcurrentJobs = 2
)

var (
	errConflict = errors.New("request key already used for different input")
	errBusy     = errors.New("verification capacity reached")
	errLost     = errors.New("verification no longer active")
	buyerPrefix = checkoutauth.Role.Principal(commerce) + "/"
)

type store struct {
	db    *sql.DB
	owner string
}

// Preserve only the job identity, status, timing and provider cost. Omitting
// the report ID hides this row from all reads. The unique (owner, request_key)
// still prevents the job from running again, including after a restart.
const clearDelivery = `desktop = NULL, mobile = NULL,
 report = json_object('duration_ms', json_extract(report, '$.duration_ms'),
                      'provider_cost_usd_micros', json_extract(report, '$.provider_cost_usd_micros'))`

// Erase the checkout copy or reserve its key before a delayed request can
// arrive. A concurrent running job must finish or become interrupted first.
func (s store) erase(ctx context.Context, key string) error {
	result, err := s.db.ExecContext(ctx, `
INSERT INTO device_verifications (id, owner, request_key, started_ms, status, report)
 VALUES (?, ?, ?, ?, 'unavailable', '{}')
 ON CONFLICT(owner, request_key) DO UPDATE SET `+clearDelivery+`
 WHERE status <> 'running'`, uuid.NewString(), s.owner, key, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errBusy
	}
	return nil
}

// Prune expires buyer copies independently of the local owner's longer
// screenshot history. A lost job is never run or charged again.
func Prune(ctx context.Context, db *sql.DB, now time.Time) error {
	if _, err := db.ExecContext(ctx, `
UPDATE device_verifications SET status = 'unavailable',
 report = json_set(report, '$.status', 'unavailable', '$.reason', 'worker_interrupted')
 WHERE status = 'running' AND started_ms <= ?`, now.Add(-claimLifetime).UnixMilli()); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `
UPDATE device_verifications SET `+clearDelivery+`
 WHERE owner GLOB ? AND started_ms <= ? AND status <> 'running' AND json_extract(report, '$.id') IS NOT NULL`,
		buyerPrefix+"*", now.Add(-handoffLifetime).UnixMilli()); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `
UPDATE device_verifications SET desktop = NULL, mobile = NULL
 WHERE desktop IS NOT NULL AND started_ms <= ?`, now.Add(-evidenceLifetime).UnixMilli())
	return err
}

// Match the claim limit after stale-job pruning without mutating storage.
func admissionCapacity(ctx context.Context, db *sql.DB, now time.Time, slots int) contract.Capacity {
	var running int
	err := db.QueryRowContext(ctx, "SELECT count(*) FROM device_verifications WHERE status = 'running' AND started_ms > ?", now.Add(-claimLifetime).UnixMilli()).Scan(&running)
	if err != nil {
		return contract.Capacity{Status: contract.Unavailable}
	}
	c := contract.Capacity{Status: contract.Ready, Slots: slots, Available: max(0, slots-running)}
	if c.Available == 0 {
		c.Status = contract.Busy
	}
	return c
}

func (s store) claim(ctx context.Context, key string, input contract.Input, now time.Time, grant *contract.SiteGrant, slots int) (contract.Report, bool, error) {
	lifetime := evidenceLifetime
	if strings.HasPrefix(s.owner, buyerPrefix) {
		lifetime = handoffLifetime
	}
	r := contract.Report{
		ID: uuid.NewString(), Key: key, SiteGrant: grant, URL: input.URL, Profile: input.Profile,
		InputSHA256: input.Fingerprint(), Status: contract.Running, StartedAt: now,
		EvidenceExpiresAt: now.Add(lifetime), Checks: []contract.Check{}, Evidence: []contract.Evidence{},
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return contract.Report{}, false, err
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO device_verifications (id, owner, request_key, started_ms, status, report)
 SELECT ?, ?, ?, ?, 'running', ?
 WHERE (SELECT count(*) FROM device_verifications WHERE status = 'running') < ?
 ON CONFLICT(owner, request_key) DO NOTHING`,
		r.ID, s.owner, key, now.UnixMilli(), string(raw), slots)
	if err != nil {
		return contract.Report{}, false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 1 {
		return r, n == 1, err
	}
	var binding string
	if grant != nil {
		binding = grant.Binding
	}
	prior, err := s.prior(ctx, key, input, binding)
	if errors.Is(err, sql.ErrNoRows) {
		err = errBusy
	}
	return prior, false, err
}

func (s store) prior(ctx context.Context, key string, input contract.Input, binding string) (contract.Report, error) {
	prior, err := scanReport(s.db.QueryRowContext(ctx, "SELECT report FROM device_verifications WHERE owner = ? AND request_key = ?", s.owner, key))
	if err != nil {
		return contract.Report{}, err
	}
	var priorBinding string
	if prior.SiteGrant != nil {
		priorBinding = prior.SiteGrant.Binding
	}
	if prior.InputSHA256 != input.Fingerprint() || priorBinding != binding {
		return contract.Report{}, errConflict
	}
	return prior, nil
}

func (s store) publish(ctx context.Context, r contract.Report, images map[string][]byte) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE device_verifications SET status = ?, report = ?, desktop = ?, mobile = ?
 WHERE id = ? AND owner = ? AND status = 'running'`,
		r.Status, string(raw), images["desktop"], images["mobile"], r.ID, s.owner)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errLost
	}
	return nil
}

func scanReport(row interface{ Scan(...any) error }) (contract.Report, error) {
	var data []byte
	var r contract.Report
	if err := row.Scan(&data); err != nil {
		return r, err
	}
	err := json.Unmarshal(data, &r)
	return r, err
}

func (s store) get(ctx context.Context, id string) (contract.Report, error) {
	return scanReport(s.db.QueryRowContext(ctx, "SELECT report FROM device_verifications WHERE owner = ? AND id = ? AND json_extract(report, '$.id') IS NOT NULL", s.owner, id))
}

func (s store) list(ctx context.Context, cursor string) (contract.History, error) {
	const pageSize = 25
	page := contract.History{Verifications: []contract.Report{}}
	query := "SELECT report FROM device_verifications WHERE owner = ? AND json_extract(report, '$.id') IS NOT NULL"
	args := []any{s.owner}
	if cursor != "" {
		query += " AND (started_ms,id) < (SELECT started_ms,id FROM device_verifications WHERE owner = ? AND id = ?)"
		args = append(args, s.owner, cursor)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY started_ms DESC, id DESC LIMIT ?", append(args, pageSize+1)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Verifications) == pageSize {
			page.NextCursor = page.Verifications[pageSize-1].ID
			break
		}
		r, err := scanReport(rows)
		if err != nil {
			return page, err
		}
		page.Verifications = append(page.Verifications, r)
	}
	return page, rows.Err()
}

func (s store) image(ctx context.Context, id, view string) ([]byte, error) {
	var body []byte
	err := s.db.QueryRowContext(ctx, `
SELECT CASE ? WHEN 'desktop' THEN desktop WHEN 'mobile' THEN mobile END
 FROM device_verifications WHERE owner = ? AND id = ?`, view, s.owner, id).Scan(&body)
	if err == nil && len(body) == 0 {
		err = sql.ErrNoRows
	}
	return body, err
}
