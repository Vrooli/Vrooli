package compute

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"log/slog"
	"time"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

// DB is the part of the database this package uses.
type DB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) allowance(ctx context.Context, profile string) (Allowance, error) {
	a := Allowance{Profile: profile}
	err := s.db.QueryRowContext(ctx, `SELECT enabled,weekly_minor,ask_above_minor,currency FROM compute_allowances WHERE agent_profile=?`, profile).
		Scan(&a.Enabled, &a.WeeklyMinor, &a.AskAboveMinor, &a.Currency)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	a.UsedMinor, err = s.used(ctx, profile)
	return a, err
}

// used is what this agent spent under its allowance in the last seven days. A
// spend counts in full until there is a final cost in its currency, and then the
// smaller of the two.
func (s *Service) used(ctx context.Context, profile string) (total int64, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(MIN(s.amount_minor,COALESCE(c.cost_minor,s.amount_minor))),0)
		FROM compute_spends s LEFT JOIN compute_spend_costs c ON c.review_digest=s.review_digest AND c.currency=s.currency
		WHERE s.agent_profile=? AND s.status='approved' AND s.created_at>?`,
		profile, s.clock.Now().Add(-week).Unix()).Scan(&total)
	return total, err
}

// unsettled is the review digests still to ask about, by currency.
func (s *Service) unsettled(ctx context.Context, profile string) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT currency,review_digest FROM compute_spends
		WHERE status='approved' AND created_at>? AND (?='' OR agent_profile=?)
		AND review_digest NOT IN (SELECT review_digest FROM compute_spend_costs) ORDER BY 1,2`,
		s.clock.Now().Add(-week).Unix(), profile, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var currency, digest string
		if err := rows.Scan(&currency, &digest); err != nil {
			return nil, err
		}
		out[currency] = append(out[currency], digest)
	}
	return out, rows.Err()
}

func (s *Service) proposedSince(ctx context.Context, digest string, since time.Time) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM compute_spends WHERE review_digest=? AND created_at>?`, digest, since.Unix()).Scan(&n)
	return n > 0, err
}

// settled says whether there is a final answer about this review.
func (s *Service) settled(ctx context.Context, digest string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM compute_spend_costs WHERE review_digest=?`, digest).Scan(&n)
	return n > 0, err
}

// keepCost writes the first final answer about a review. Another one changes
// nothing.
func (s *Service) keepCost(ctx context.Context, currency string, cost Cost) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO compute_spend_costs(review_digest,currency,state,cost_minor,settled_at) VALUES(?,?,?,?,?)
		ON CONFLICT(review_digest) DO NOTHING`, cost.ReviewDigest, currency, cost.State, cost.Minor, s.clock.Now().Unix()); err != nil {
		return err
	}
	var had Cost
	var hadCurrency string
	if err := s.db.QueryRowContext(ctx, `SELECT currency,state,cost_minor FROM compute_spend_costs WHERE review_digest=?`, cost.ReviewDigest).
		Scan(&hadCurrency, &had.State, &had.Minor); err != nil {
		return err
	}
	if hadCurrency != currency || had.State != cost.State || had.Minor != cost.Minor {
		slog.Warn("Compute Manager gave a second, different cost, which is ignored", "review_digest", cost.ReviewDigest,
			"kept_state", had.State, "kept_minor", had.Minor, "kept_currency", hadCurrency,
			"state", cost.State, "minor", cost.Minor, "currency", currency)
	}
	return nil
}

const spendColumns = `id,agent_profile,agent_run_id,amount_minor,currency,provider,review_digest,summary,status,resolver,created_at,expires_at`

func (s *Service) spend(ctx context.Context, id string) (Spend, error) {
	var v Spend
	var created, expires int64
	err := s.db.QueryRowContext(ctx, `SELECT `+spendColumns+` FROM compute_spends WHERE id=?`, id).
		Scan(&v.ID, &v.Profile, &v.RunID, &v.AmountMinor, &v.Currency, &v.Provider, &v.ReviewDigest, &v.Summary, &v.Status, &v.Resolver, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrNotFound
	}
	v.CreatedAt, v.ExpiresAt = time.Unix(created, 0).UTC(), time.Unix(expires, 0).UTC()
	if err == nil && v.Status == Pending && !s.clock.Now().Before(v.ExpiresAt) {
		v.Status = Expired
	}
	return v, err
}

func (s *Service) insert(ctx context.Context, v Spend) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO compute_spends(`+spendColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		v.ID, v.Profile, v.RunID, v.AmountMinor, v.Currency, v.Provider, v.ReviewDigest, v.Summary, v.Status, v.Resolver, v.CreatedAt.Unix(), v.ExpiresAt.Unix())
	return err
}

func (s *Service) settle(ctx context.Context, id string, status Status, resolver string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE compute_spends SET status=?,resolver=? WHERE id=? AND status='pending'`, status, resolver, id)
	return err
}

func (s *Service) strings(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}
