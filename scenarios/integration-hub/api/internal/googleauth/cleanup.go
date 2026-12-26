package googleauth

import (
	"context"
	"errors"
	"time"
)

type ExpiredAttempts interface {
	ExpireOne(context.Context, time.Time) (Attempt, error)
	ForgetExpired(context.Context, string) error
}

// CleanupExpired marks each expired attempt unclaimable before deleting its
// verifier. A failed or interrupted cleanup remains eligible for retry. The
// batch limit prevents a maintenance call from monopolizing the service.
func CleanupExpired(ctx context.Context, attempts ExpiredAttempts, vault VerifierVault, now time.Time, limit int) (int, error) {
	if attempts == nil || vault == nil || now.IsZero() || limit < 1 || limit > 100 {
		return 0, ErrAttemptUnavailable
	}
	completed := 0
	for completed < limit {
		done, err := cleanupExpiredAttempt(ctx, attempts, vault, now)
		if err != nil {
			return completed, err
		}
		if !done {
			return completed, nil
		}
		completed++
	}
	return completed, nil
}

func cleanupExpiredAttempt(ctx context.Context, attempts ExpiredAttempts, vault VerifierVault, now time.Time) (bool, error) {
	attempt, err := attempts.ExpireOne(ctx, now)
	if errors.Is(err, ErrAttemptUnavailable) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err = vault.Delete(ctx, attempt.SecretRef); err != nil {
		return false, err
	}
	if err = attempts.ForgetExpired(ctx, attempt.ID); err != nil {
		return false, err
	}
	return true, nil
}
