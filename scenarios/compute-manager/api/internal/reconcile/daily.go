package reconcile

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"compute-manager/internal/provider"
)

// DailyCostRunner reports discrepancies. It never changes usage or settles money.
type DailyCostRunner struct {
	Source provider.BillingStatementSource
	DB     interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	}
	Provider  string
	Threshold int64
	Now       func() time.Time
	Report    func([]CostObservation)
}

type lifetime struct {
	id         string
	start, end time.Time
}

// Run compares statements overlapping one UTC day.
func (r DailyCostRunner) Run(ctx context.Context, day time.Time) error {
	from := day.UTC().Truncate(24 * time.Hour)
	return r.compare(ctx, from, from.Add(24*time.Hour))
}

// RunThrough also considers invoices published after the usage day. The source
// already reads the invoice catalogue once. Never request it once per day.
func (r DailyCostRunner) RunThrough(ctx context.Context, day time.Time) error {
	return r.compare(ctx, time.Time{}, day.UTC().Truncate(24*time.Hour).Add(24*time.Hour))
}

func (r DailyCostRunner) compare(ctx context.Context, from, to time.Time) error {
	if r.Source == nil || r.DB == nil || r.Provider == "" {
		return fmt.Errorf("daily cost source, database and provider are required")
	}
	spans, earliest, err := r.lifetimes(ctx, to)
	if err != nil {
		return err
	}
	if from.IsZero() {
		if earliest.IsZero() {
			return nil
		}
		from = earliest.UTC().Truncate(24 * time.Hour)
	}
	statements, err := r.Source.BillingStatements(ctx, from, to)
	if err != nil {
		return err
	}
	observed := time.Now
	if r.Now != nil {
		observed = r.Now
	}
	now := observed().UTC()
	var observations []CostObservation
	for _, s := range statements {
		if s.Provider != r.Provider || s.ProviderInstanceID == "" || s.Minutes < 0 {
			return fmt.Errorf("invalid provider statement identity or duration")
		}
		// Sources reporting a requested window as a single total may omit both bounds.
		if s.From.IsZero() && s.To.IsZero() {
			s.From, s.To = from, to
		}
		if s.From.IsZero() || !s.To.After(s.From) {
			return fmt.Errorf("invalid provider billing interval")
		}
		if s.To.After(to) || !s.To.After(from) {
			continue
		}
		// A complete invoice line is indivisible. Compare its full interval with
		// the same slice of local usage, including a line crossing midnight.
		var minutes int64
		target := spans[s.ProviderInstanceID]
		var instanceID string
		if len(target) == 1 {
			instanceID = target[0].id
		}
		for _, span := range target {
			start, end := span.start, span.end
			if start.Before(s.From) {
				start = s.From
			}
			if end.After(s.To) {
				end = s.To
			}
			if end.After(start) {
				minutes += int64(math.Ceil(end.Sub(start).Minutes()))
			}
		}
		o := compareMinutes(minutes, s, r.Threshold)
		observations = append(observations, o)
		if o.Alarm {
			if err := r.record(ctx, now, instanceID, s, o); err != nil {
				return err
			}
		}
	}
	if r.Report != nil {
		r.Report(observations)
	}
	return nil
}

func (r DailyCostRunner) lifetimes(ctx context.Context, to time.Time) (map[string][]lifetime, time.Time, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT id,provider_instance_id,created_at,destroyed_at FROM instances WHERE provider=? AND provider_instance_id<>''`, r.Provider)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()
	spans := map[string][]lifetime{}
	var earliest time.Time
	for rows.Next() {
		var instanceID, id, created, destroyed string
		if err := rows.Scan(&instanceID, &id, &created, &destroyed); err != nil {
			return nil, time.Time{}, err
		}
		start, err := time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("parse instance creation time: %w", err)
		}
		if !start.Before(to) {
			continue
		}
		end := to
		if destroyed != "" {
			end, err = time.Parse(time.RFC3339Nano, destroyed)
			if err != nil {
				return nil, time.Time{}, fmt.Errorf("parse instance destruction time: %w", err)
			}
		}
		if earliest.IsZero() || start.Before(earliest) {
			earliest = start
		}
		spans[id] = append(spans[id], lifetime{instanceID, start, end})
	}
	return spans, earliest, rows.Err()
}

// Preserve the first observation and any operator disposition on replay.
// Ambiguous provider IDs remain unlinked instead of guessing an owner.
func (r DailyCostRunner) record(ctx context.Context, now time.Time, instanceID string, s provider.BillingStatement, o CostObservation) error {
	detail, err := json.Marshal(struct {
		From   time.Time `json:"from"`
		To     time.Time `json:"to"`
		Local  int64     `json:"metered_minutes"`
		Billed int64     `json:"provider_minutes"`
	}{s.From.UTC(), s.To.UTC(), o.MeteredMinutes, o.ProviderMinutes})
	if err != nil {
		return err
	}
	key := fmt.Sprintf("usage-%x", sha256.Sum256([]byte(fmt.Sprintf("%q/%q/%q/%s", s.Provider, s.ProviderInstanceID, instanceID, detail))))
	_, err = r.DB.ExecContext(ctx, `INSERT INTO reconcile_findings(id,observed_at,kind,provider,provider_instance_id,instance_id,status,detail_json)
 VALUES (?,?,'cost_divergence',?,?,?,'open',?)
 ON CONFLICT(id) DO NOTHING`, key, now.Format(time.RFC3339Nano), s.Provider, s.ProviderInstanceID, instanceID, string(detail))
	return err
}
