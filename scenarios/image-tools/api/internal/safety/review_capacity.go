package safety

import (
	"context"
	"errors"
	"time"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// Host diagnostics stay on the job. Picture readers receive only the phase.
const (
	CheckingPicture = "Checking the picture before release"
	WaitingForCheck = "Waiting for capacity to check the picture"
)

type reviewJobKey struct{}
type reviewJob struct {
	tier     string
	progress func(string)
}

// WithReviewJob preserves the scheduler's priority after inference and
// gives a waiting checker a way to explain the delay without publishing pixels.
func WithReviewJob(ctx context.Context, tier string, progress func(string)) context.Context {
	return context.WithValue(ctx, reviewJobKey{}, reviewJob{tier, progress})
}

// An instant edit has no model lease. AI jobs relinquish their inference
// claims before checking results. Video and library callers retain their own
// admission, so only a foreground still-picture run claims capacity here.
func (d *Decisions) reviewImages(ctx context.Context, images [][]byte) (verdict MinorVerdict, err error) {
	run := current(ctx)
	if run == nil || run.video || d.AcquireReview == nil {
		return d.Gate.minor.Review(WithStrictReview(ctx), images)
	}
	phase, _ := ctx.Value(reviewJobKey{}).(reviewJob)
	if phase.tier == "" {
		phase.tier = "interactive"
	}
	scope, err := d.reviewLease(ctx, phase, sharedcapacity.Work{
		OwnerID: "image-tools:review:" + run.before, Tier: phase.tier, NoReclaim: true,
		Demand: sharedcapacity.Demand{RAMBytes: 2 << 30, CPUMilli: reviewThreads * 1000},
	})
	if err != nil {
		return MinorVerdict{}, err
	}
	if scope == nil {
		return MinorVerdict{}, errors.New("picture check received no capacity lease")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		err = errors.Join(err, scope.Release(cleanup))
	}()
	return d.Gate.minor.Review(WithStrictReview(scope.Context()), images)
}

// A busy host can recover while an asynchronous job still owns the staged
// output. Never rerun a provider (possibly a billed one) to retry a check.
// Instant callers without progress get a retryable response immediately.
func (d *Decisions) reviewLease(ctx context.Context, phase reviewJob, work sharedcapacity.Work) (*sharedcapacity.Scope, error) {
	deadline := time.Now().Add(45 * time.Second)
	for delay := 500 * time.Millisecond; ; delay = min(2*delay, 4*time.Second) {
		scope, err := d.AcquireReview(ctx, work)
		if phase.progress != nil && scope != nil && err == nil {
			phase.progress(CheckingPicture)
		}
		var busy *sharedcapacity.UnavailableError
		if phase.progress == nil || !errors.As(err, &busy) || time.Until(deadline) < delay {
			return scope, err
		}
		if busy.Verdict.Refusal != "pressured" && busy.Verdict.Refusal != "insufficient" {
			return nil, err
		}
		phase.progress(WaitingForCheck + ". " + busy.Verdict.Reason)
		select {
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		case <-time.After(delay):
		}
	}
}
