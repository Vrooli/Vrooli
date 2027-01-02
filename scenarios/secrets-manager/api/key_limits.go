package main

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

var errDailyLimit = errors.New("daily key limit reached")

// Reserve the configured maximum per outbound call, including calls that
// time out. We cannot tell whether a provider charged a failed request.
// Amounts are integer millionths of a US dollar, so fractional cents survive.
type keyLimit struct {
	Limit    int64  `json:"limit_micros"`
	Cost     int64  `json:"cost_micros"`
	Reserved int64  `json:"reserved_micros"`
	Day      string `json:"day"`
}

func (p *PasswordManager) keyBudget(ctx context.Context, workspace, id string, change *keyLimit, now time.Time) (keyLimit, error) {
	day := now.UTC().Format(time.DateOnly)
	if change != nil && (change.Cost < 0 || change.Limit < 0 || change.Cost > 1_000_000_000_000 || change.Limit > 1_000_000_000_000 || (change.Cost == 0 && change.Limit != 0)) {
		return keyLimit{}, errors.New("invalid key price or limit")
	}
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.limits == nil {
			p.limits = make(map[[2]string]keyLimit)
		}
		key := [2]string{workspace, id}
		b := p.limits[key]
		if b.Day < day {
			b.Day = day
			b.Reserved = 0
		}
		if change != nil {
			b.Limit = change.Limit
			b.Cost = change.Cost
			p.limits[key] = b
		}
		return b, nil
	}
	if change != nil {
		_, err := p.db.ExecContext(ctx, `INSERT INTO pm_key_limits(workspace_id,item_id,daily_limit,max_cost,day_utc,reserved)
   VALUES($1,$2,$3,$4,$5,0)
   ON CONFLICT(workspace_id,item_id) DO UPDATE SET daily_limit=excluded.daily_limit,max_cost=excluded.max_cost`, workspace, id, change.Limit, change.Cost, day)
		if err != nil {
			return keyLimit{}, err
		}
	}
	var b keyLimit
	err := p.db.QueryRowContext(ctx, `SELECT daily_limit,max_cost,day_utc,reserved FROM pm_key_limits WHERE workspace_id=$1 AND item_id=$2`, workspace, id).Scan(&b.Limit, &b.Cost, &b.Day, &b.Reserved)
	if errors.Is(err, sql.ErrNoRows) {
		return keyLimit{Day: day}, nil
	}
	if b.Day < day {
		b.Day = day
		b.Reserved = 0
	}
	return b, err
}

func (p *PasswordManager) reserveKeyUse(ctx context.Context, workspace, id string, now time.Time) error {
	day := now.UTC().Format(time.DateOnly)
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		key := [2]string{workspace, id}
		b := p.limits[key]
		if b.Cost == 0 {
			return nil
		}
		if b.Day < day {
			b.Day = day
			b.Reserved = 0
		}
		if b.Reserved+b.Cost > b.Limit {
			return errDailyLimit
		}
		b.Reserved += b.Cost
		p.limits[key] = b
		return nil
	}
	// A single conditional update serializes concurrent callers, including
	// separate API processes using the same database. Do not roll the day back.
	result, err := p.db.ExecContext(ctx, `UPDATE pm_key_limits SET
  reserved=(CASE WHEN day_utc<$3 THEN 0 ELSE reserved END)+max_cost,
  day_utc=CASE WHEN day_utc<$3 THEN $3 ELSE day_utc END
  WHERE workspace_id=$1 AND item_id=$2 AND max_cost>0 AND
  (CASE WHEN day_utc<$3 THEN 0 ELSE reserved END)+max_cost<=daily_limit`, workspace, id, day)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count > 0 {
		return err
	}
	b, err := p.keyBudget(ctx, workspace, id, nil, now)
	if err != nil {
		return err
	}
	if b.Cost > 0 {
		return errDailyLimit
	}
	return nil
}
