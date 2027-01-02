package aidoor

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	batchRecoveryPassTimeout = 15 * time.Second
	batchRecoveryItemTimeout = time.Second
	batchRecoveryPageSize    = 100
	batchRecoveryMaxPages    = 8
	// The database claim outlives the entire pass, including cleanup.
	batchRecoveryLeaseSeconds = 20
)

// BatchRecoveryPass reports work observed within one bounded scheduler pass.
type BatchRecoveryPass struct {
	Claimed, Attempted, Failed int
	ReachedPageLimit           bool
}

// RunRecovery resumes committed wallet intents immediately and periodically.
// The caller owns the process context and the LPBS database scope.
func (d *BatchDoor) RunRecovery(ctx context.Context, interval time.Duration, report func(error)) {
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		stats, err := d.recoverPending(ctx)
		if d != nil && d.ObserveRecovery != nil && (stats.Claimed > 0 || err != nil) && ctx.Err() == nil {
			d.ObserveRecovery(stats)
		}
		if err != nil && report != nil && ctx.Err() == nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RecoverPending settles committed acknowledgements, finishes releases, and
// expires unacknowledged results. Provider contact and the media payload are
// unnecessary for recovery.
func (d *BatchDoor) RecoverPending(ctx context.Context) error {
	_, err := d.recoverPending(ctx)
	return err
}

func (d *BatchDoor) recoverPending(ctx context.Context) (BatchRecoveryPass, error) {
	var stats BatchRecoveryPass
	if d == nil || d.Door == nil || d.Door.Wallet == nil || d.Store.DB == nil {
		return stats, errors.New("batch recovery authority unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, batchRecoveryPassTimeout)
	defer cancel()
	var startedAt time.Time
	err := d.Store.DB.QueryRowContext(ctx, "SELECT statement_timestamp()").Scan(&startedAt)
	if err != nil {
		return stats, err
	}
	liveMode := d.Door.Wallet.FundingLiveMode()
	cleanup, stop := context.WithTimeout(ctx, batchRecoveryItemTimeout)
	err = d.Store.clearExpiredPreAdmissionCancellations(cleanup, liveMode, batchRecoveryPageSize)
	stop()
	var firstFailure error
	if err != nil {
		firstFailure = fmt.Errorf("expire pre-admission batch cancellations: %w", err)
	}
	for i := 0; i < batchRecoveryMaxPages; i++ {
		page, err := d.Store.claimRecoveryPage(ctx, liveMode, startedAt, batchRecoveryPageSize, batchRecoveryLeaseSeconds)
		if err != nil {
			return stats, errors.Join(firstFailure, err)
		}
		stats.Claimed += len(page.items)
		if len(page.items) > 0 {
			firstFailure = errors.Join(firstFailure, d.recoverPage(ctx, page, &stats))
		}
		if len(page.items) < batchRecoveryPageSize || ctx.Err() != nil {
			return stats, firstFailure
		}
	}
	stats.ReachedPageLimit = true
	return stats, firstFailure
}

func (d *BatchDoor) recoverPage(ctx context.Context, page batchRecoveryPage, stats *BatchRecoveryPass) (result error) {
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		if err := d.Store.releaseRecoveryPage(cleanup, page); err != nil {
			result = errors.Join(result, fmt.Errorf("release batch recovery page: %w", err))
		}
	}()
	var firstFailure error
	for _, item := range page.items {
		if err := ctx.Err(); err != nil {
			return errors.Join(firstFailure, err)
		}
		itemCtx, cancel := context.WithTimeout(ctx, batchRecoveryItemTimeout)
		err := d.recoverOne(itemCtx, item)
		cancel()
		stats.Attempted++
		if err != nil {
			stats.Failed++
			if firstFailure == nil {
				firstFailure = fmt.Errorf("batch recovery for %s: %w", item.ID, err)
			}
		}
	}
	return firstFailure
}

func (d *BatchDoor) recoverOne(ctx context.Context, item batchBinding) error {
	delivery, err := d.Store.read(ctx, item.BatchScope, item.ID, false)
	if err != nil {
		return err
	}
	// Scrub before touching the wallet so a billing failure or lock cannot
	// retain an expired acknowledged transcript or waveform.
	cleanupErr := d.Store.clearResult(ctx, delivery)
	switch delivery.Phase {
	case "acking":
		err = d.finalize(ctx, delivery)
	case "releasing":
		err = d.cancel(ctx, delivery)
	case "queued", "running", "ready":
		if !delivery.ExpiresAt.After(time.Now()) {
			// The cancel CAS excludes a concurrent acknowledgement.
			err = d.cancel(ctx, delivery)
		}
	}
	return errors.Join(err, cleanupErr)
}
