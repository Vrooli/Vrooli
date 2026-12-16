package accounts

import (
	"context"
	"errors"
	"time"

	"scenario-authenticator/internal/ratelimit"
)

type ExchangeLimits struct {
	PerPrincipal *ratelimit.Limiter
	Rejected     *ratelimit.Limiter
}

var ErrExchangeLimitUnavailable = errors.New("service exchange limit unavailable")
var ErrExchangeRateLimited = errors.New("service exchange rate limited")

type ExchangeRateLimitedError struct{ RetryAfter time.Duration }

func (e *ExchangeRateLimitedError) Error() string {
	return ErrExchangeRateLimited.Error() + ", retry after " + e.RetryAfter.String()
}
func (e *ExchangeRateLimitedError) Unwrap() error { return ErrExchangeRateLimited }

// Only a credential already verified against custody can name a principal
// bucket. Unauthenticated input shares one bounded rejection bucket.
func (l ExchangeLimits) check(ctx context.Context, principal string) error {
	limiter, key := l.PerPrincipal, "service:"+principal
	if principal == "" {
		limiter, key = l.Rejected, "service-rejected"
	}
	if limiter == nil {
		return nil
	}
	retry, err := limiter.Take(ctx, key)
	if err != nil {
		return ErrExchangeLimitUnavailable
	}
	if retry > 0 {
		return &ExchangeRateLimitedError{RetryAfter: retry}
	}
	return nil
}
