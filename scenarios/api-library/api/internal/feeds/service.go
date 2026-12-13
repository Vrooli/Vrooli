package feeds

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

const cadence = 24 * time.Hour

type Service struct {
	URL       string
	MaxBytes  int64
	Project   func([]byte) (any, error)
	DB        *sql.DB
	Now       func() time.Time
	Transport http.RoundTripper
	Disabled  bool
}

// RefreshIfDue never holds a transaction across the HTTP call. A crashed
// process leaves a short lease, and an expired worker cannot publish over
// a newer attempt. Failure keeps both good snapshots and their timestamps.
func (s Service) RefreshIfDue(ctx context.Context) error {
	if s.Disabled {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var lease time.Time
	err := s.DB.QueryRowContext(ctx, `INSERT INTO catalog_feeds AS f(source,attempted_at,next_attempt,status)
 VALUES ($1,$2,$2::timestamptz+interval '1 minute','refreshing')
 ON CONFLICT(source) DO UPDATE SET attempted_at=excluded.attempted_at,
 next_attempt=excluded.next_attempt,status='refreshing'
 WHERE f.next_attempt<=excluded.attempted_at RETURNING attempted_at`, s.URL, s.Now().UTC()).Scan(&lease)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	request, stop := context.WithTimeout(ctx, 15*time.Second)
	data, failure := s.fetch(request)
	stop()
	now := s.Now().UTC()
	if failure != nil {
		_, err = s.DB.ExecContext(ctx, `UPDATE catalog_feeds SET status='failed',next_attempt=$3
 WHERE source=$1 AND attempted_at=$2`, s.URL, lease, now.Add(time.Hour))
		return errors.Join(failure, err)
	}

	result, err := s.DB.ExecContext(ctx, `UPDATE catalog_feeds SET previous_payload=payload,previous_at=fetched_at,
 payload=$3,fetched_at=$4,next_attempt=$5,status='current'
 WHERE source=$1 AND attempted_at=$2`, s.URL, lease, string(data), now, now.Add(cadence))
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("lost feed lease")
	}
	return nil
}

// Run checks once at startup, then only when the lifecycle owner ticks.
// RefreshIfDue enforces the durable schedule even when ticks arrive early.
func (s Service) Run(ctx context.Context, ticks <-chan time.Time, warn func(string)) {
	if s.Disabled {
		return
	}
	for ctx.Err() == nil {
		if err := s.RefreshIfDue(ctx); err != nil && ctx.Err() == nil {
			warn("Public feed refresh failed for " + s.URL + ". Retaining the last saved result.")
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-ticks:
			if !ok {
				return
			}
		}
	}
}

func (s Service) fetch(ctx context.Context) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: 15 * time.Second, Transport: s.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("public feed unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, s.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > s.MaxBytes {
		return nil, errors.New("oversize feed")
	}
	value, err := s.Project(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

type Status struct {
	Status      string     `json:"status"`
	Stale       bool       `json:"stale"`
	AttemptedAt *time.Time `json:"attempted_at,omitempty"`
	FetchedAt   *time.Time `json:"fetched_at,omitempty"`
	PreviousAt  *time.Time `json:"previous_at,omitempty"`
	NextAttempt *time.Time `json:"next_attempt,omitempty"`
}

func (s Service) Read(ctx context.Context, current, previous any) (Status, error) {
	out := Status{Status: "pending", Stale: true}
	var data, prior []byte
	err := s.DB.QueryRowContext(ctx, `SELECT status,attempted_at,next_attempt,fetched_at,previous_at,payload,previous_payload
 FROM catalog_feeds WHERE source=$1`, s.URL).Scan(&out.Status, &out.AttemptedAt, &out.NextAttempt, &out.FetchedAt, &out.PreviousAt, &data, &prior)

	if err != nil && !errors.Is(err, sql.ErrNoRows) || data != nil && json.Unmarshal(data, current) != nil || prior != nil && json.Unmarshal(prior, previous) != nil {
		return Status{}, errors.New("saved feed unavailable")
	}
	if s.Disabled {
		out.Status = "disabled"
		out.NextAttempt = nil
	}
	if out.FetchedAt != nil {
		age := s.Now().Sub(*out.FetchedAt)
		out.Stale = age < 0 || age >= cadence
	}
	if out.Stale && out.Status == "current" {
		out.Status = "stale"
	}
	return out, nil
}
