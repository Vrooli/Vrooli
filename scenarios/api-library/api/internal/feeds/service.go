package feeds

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
)

const cadence = 24 * time.Hour

const (
	transientRetry = 5 * time.Minute
	limitedRetry   = time.Hour
	invalidRetry   = 6 * time.Hour
)

type Service struct {
	URL            string
	MaxBytes       int64
	Accept         string
	ContentType    string
	ConfigRevision int
	Project        func([]byte) (any, error)
	DB             interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
	Now       func() time.Time
	Transport http.RoundTripper
	Disabled  bool
}

type failure struct {
	code string
	err  error
}

func (f failure) Error() string { return f.err.Error() }
func (f failure) Unwrap() error { return f.err }

func failureCode(err error) string {
	var typed failure
	if errors.As(err, &typed) {
		return typed.code
	}
	return "network_error"
}

func (s Service) validate() error {
	if s.DB == nil {
		return errors.New("feed database is not configured")
	}
	if s.Now == nil {
		return errors.New("feed clock is not configured")
	}
	if s.URL == "" || s.MaxBytes <= 0 || s.Project == nil {
		return errors.New("feed source is not configured")
	}
	return nil
}

// RefreshIfDue never holds a transaction across the HTTP call. A crashed
// process leaves a short lease, and an expired worker cannot publish over
// a newer attempt. Failure keeps both good snapshots and their timestamps.
func (s Service) RefreshIfDue(ctx context.Context) error {
	if s.Disabled {
		return nil
	}
	if err := s.validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var lease time.Time
	err := s.DB.QueryRowContext(ctx, `INSERT INTO catalog_feeds AS f(source,attempted_at,next_attempt,status,config_revision)
 VALUES ($1,$2,$2::timestamptz+interval '1 minute','refreshing',$3)
		ON CONFLICT(source) DO UPDATE SET attempted_at=excluded.attempted_at,
		next_attempt=excluded.next_attempt,status='refreshing',failure_code=NULL,
		config_revision=excluded.config_revision
 WHERE f.config_revision IS DISTINCT FROM excluded.config_revision OR f.next_attempt<=excluded.attempted_at
 RETURNING attempted_at`, s.URL, s.Now().UTC(), s.ConfigRevision).Scan(&lease)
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
		retryAt := retryTime(now, failureCode(failure))
		_, err = s.DB.ExecContext(ctx, `UPDATE catalog_feeds SET status='failed',failure_code=$3,next_attempt=$4
	 WHERE source=$1 AND attempted_at=$2`, s.URL, lease, failureCode(failure), retryAt)
		return errors.Join(failure, err)
	}

	result, err := s.DB.ExecContext(ctx, `UPDATE catalog_feeds SET previous_payload=payload,previous_at=fetched_at,
 payload=$3,fetched_at=$4,next_attempt=$5,status='current',failure_code=NULL
 WHERE source=$1 AND attempted_at=$2`, s.URL, lease, string(data), now, now.Add(cadence))
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("lost feed lease")
	}
	return nil
}

func retryTime(now time.Time, code string) time.Time {
	delay := transientRetry
	switch code {
	case "rate_limited":
		delay = limitedRetry
	case "upstream_rejected", "unexpected_content_type", "invalid_payload", "oversize_response":
		delay = invalidRetry
	}
	return now.Add(delay)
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
	if s.URL == "" || s.MaxBytes <= 0 || s.Project == nil {
		return nil, errors.New("feed source is not configured")
	}
	req, err := s.request(ctx)
	if err != nil {
		return nil, err
	}
	client := http.Client{Timeout: 15 * time.Second, Transport: s.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := readFeedBody(res, s.MaxBytes, s.ContentType)
	if err != nil {
		return nil, err
	}
	value, err := s.Project(raw)
	if err != nil {
		return nil, failure{"invalid_payload", err}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, failure{"invalid_payload", err}
	}
	return encoded, nil
}

func (s Service) request(ctx context.Context) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	accept := s.Accept
	if accept == "" {
		accept = "application/json"
	}
	req.Header.Set("Accept", accept)
	return req, nil
}

func readFeedBody(res *http.Response, maxBytes int64, expectedType string) ([]byte, error) {
	if err := feedStatusFailure(res.StatusCode); err != nil {
		return nil, err
	}
	if res.ContentLength > maxBytes {
		return nil, failure{"oversize_response", errors.New("oversize feed")}
	}
	if err := validateFeedContentType(res.Header.Get("Content-Type"), expectedType); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxBytes {
		return nil, failure{"oversize_response", errors.New("oversize feed")}
	}
	return raw, nil
}

func feedStatusFailure(status int) error {
	if status == http.StatusOK {
		return nil
	}
	code := "upstream_unavailable"
	if status == http.StatusTooManyRequests {
		code = "rate_limited"
	} else if status >= 400 && status < 500 {
		code = "upstream_rejected"
	}
	return failure{code, errors.New("public feed unavailable")}
}

func validateFeedContentType(actual, expected string) error {
	if expected == "" {
		expected = "application/json"
	}
	actualType, _, actualErr := mime.ParseMediaType(actual)
	expectedType, _, expectedErr := mime.ParseMediaType(expected)
	if actualErr == nil && expectedErr == nil && strings.EqualFold(actualType, expectedType) {
		return nil
	}
	return failure{"unexpected_content_type", errors.New("unexpected feed content type")}
}

type Status struct {
	Status      string     `json:"status"`
	FailureCode string     `json:"failure_code,omitempty"`
	Stale       bool       `json:"stale"`
	AttemptedAt *time.Time `json:"attempted_at,omitempty"`
	FetchedAt   *time.Time `json:"fetched_at,omitempty"`
	PreviousAt  *time.Time `json:"previous_at,omitempty"`
	NextAttempt *time.Time `json:"next_attempt,omitempty"`
}

func (s Service) Read(ctx context.Context, current, previous any) (Status, error) {
	if err := s.validate(); err != nil {
		return Status{}, err
	}
	if current == nil || previous == nil {
		return Status{}, errors.New("feed snapshot targets are not configured")
	}
	out, data, prior, err := s.readSavedStatus(ctx)
	if err != nil || restoreSnapshots(data, prior, current, previous) != nil {
		return Status{}, errors.New("saved feed unavailable")
	}
	return s.currentStatus(out), nil
}

func (s Service) readSavedStatus(ctx context.Context) (Status, []byte, []byte, error) {
	out := Status{Status: "pending", Stale: true}
	var data, prior []byte
	err := s.DB.QueryRowContext(ctx, `SELECT status,COALESCE(failure_code,''),attempted_at,next_attempt,fetched_at,previous_at,payload,previous_payload
FROM catalog_feeds WHERE source=$1`, s.URL).Scan(&out.Status, &out.FailureCode, &out.AttemptedAt, &out.NextAttempt, &out.FetchedAt, &out.PreviousAt, &data, &prior)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Status{}, nil, nil, err
	}
	return out, data, prior, nil
}

func restoreSnapshots(data, prior []byte, current, previous any) error {
	if data != nil && json.Unmarshal(data, current) != nil {
		return errors.New("invalid current saved feed")
	}
	if prior != nil && json.Unmarshal(prior, previous) != nil {
		return errors.New("invalid previous saved feed")
	}
	return nil
}

func (s Service) currentStatus(out Status) Status {
	if s.Disabled {
		out.Status = "disabled"
		out.FailureCode = ""
		out.NextAttempt = nil
	}
	if out.FetchedAt != nil {
		age := s.Now().Sub(*out.FetchedAt)
		out.Stale = age < 0 || age >= cadence
	}
	if out.Stale && out.Status == "current" {
		out.Status = "stale"
	}
	return out
}
