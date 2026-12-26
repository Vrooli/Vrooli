package safety

import (
	"cmp"
	"context"
	"errors"
	"strings"
)

// Gate owns the local checker processes and request rate limiter.
type Gate struct {
	policy  Policy
	limiter *RateLimiter
	minor   MinorReviewer
	faces   FaceCounter
}

// Extra checks and second opinions always report the primary's availability.
func reviewerAvailable(r MinorReviewer) bool {
	if a, ok := r.(interface{ Available() bool }); ok {
		return a.Available()
	}
	return r != nil
}

func reviewerHealth(r MinorReviewer, fallback ReviewHealth) ReviewHealth {
	if h, ok := r.(interface{ Health() ReviewHealth }); ok {
		return h.Health()
	}
	return fallback
}

func NewGateFromPolicy(p Policy) *Gate {
	return &Gate{policy: p, limiter: NewRateLimiter(p.RateLimitPerMin)}
}

func NewGate(tier Tier) *Gate { return NewGateFromPolicy(PolicyFor(tier)) }

// Policy returns the resolved policy (for discovery / telemetry).
func (g *Gate) Policy() Policy { return g.policy }

// Summary is the resolved policy plus the reviewer's live health. Discovery uses
// this so it reports what is actually running rather than what the environment
// implied.
func (g *Gate) Summary() string {
	if g == nil {
		return ""
	}
	out := g.policy.Summary()
	if health := g.ReviewerHealth(); health.Configured {
		out += " " + health.Summary() + "."
	}
	return out
}

func (g *Gate) SetMinorReviewer(r MinorReviewer) {
	g.minor = r
	g.policy.MinorSafetyDetector = reviewerAvailable(r)
}

func (g *Gate) ReviewerHealth() ReviewHealth {
	if g == nil || g.minor == nil {
		return ReviewHealth{}
	}
	return reviewerHealth(g.minor, configuredReviewer)
}

var configuredReviewer = ReviewHealth{Configured: true, Available: true, Detail: "configured"}

// A failed required source check reports unavailability separately from
// a refusal. Both outcomes withhold the result.
func (g *Gate) ReviewMinor(ctx context.Context, op string, images [][]byte) Decision {
	if !g.policy.RequiresMinorReview(op) {
		return Decision{Allowed: true}
	}
	return g.reviewMinorWith(ctx, images, g.minor)
}

// Only required checks reach the reviewer. Carry the requirement through
// every outcome, including unavailable weights and invalid evidence.
func (g *Gate) reviewMinorWith(ctx context.Context, images [][]byte, reviewer MinorReviewer) Decision {
	d := Decision{RequireMinorReview: true, Unavailable: true}
	if reviewer == nil {
		d.ReasonCode = ReasonReviewerUnconfigured
		d.Reason = "this deployment requires a minor-safety reviewer for image operations, but none is configured"
		d.RecoveryHint = "Restore the bundled checker and its verified model files"
		return d
	}
	verdict, err := reviewer.Review(WithStrictReview(ctx), images)
	if err != nil {
		var missing *MissingWeightsError
		d.ReasonCode = ReasonReviewerUnavailable
		if errors.As(err, &missing) {
			d.ReasonCode = ReasonWeightsMissing
		}
		d.Reason = "the minor-safety review could not be completed: " + err.Error()
		d.RecoveryHint = "fix the configured reviewer; a deployment that serves other people fails closed when its required review is unavailable"
		return d
	}
	verdict.Normalize()
	if !verdict.Action.valid() {
		d.ReasonCode = ReasonReviewerInvalid
		d.Reason = "the minor-safety reviewer returned an invalid action"
		return d
	}
	d.Unavailable, d.ReasonCode = false, verdict.ReasonCode
	if e := current(ctx); e != nil {
		if err := e.reviewFrames(ctx, verdict, len(images), g.policy.ReviewProfile); err != nil {
			d.Reason = err.Error()
			return d
		}
	}
	d.Allowed = !verdict.Refuses()
	if !d.Allowed {
		d.Reason = "refused: " + cmp.Or(strings.TrimSpace(verdict.Detail), "sexual content involving a minor")
	}
	return d
}

// AllowRate reports whether the tier's abuse throttle permits one more submit
// (always true on the local tier / when unlimited).
func (g *Gate) AllowRate() bool { return g.limiter.Allow() }
