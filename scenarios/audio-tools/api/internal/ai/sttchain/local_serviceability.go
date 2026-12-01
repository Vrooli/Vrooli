package sttchain

import (
	"context"
	"errors"
)

// serviceabilityObserver is implemented by local providers whose ordinary
// IsAvailable path may reconcile/start their backend. Health and inventory
// reads use this read-only seam instead.
type serviceabilityObserver interface {
	IsServiceable(context.Context) bool
}

// LocalEngineServiceable reports current liveness without causing resource
// lifecycle changes. A list or readiness request must not start a model just
// to describe it.
func (c *Chain) LocalEngineServiceable(ctx context.Context, engineID string) bool {
	if c == nil {
		return false
	}
	return c.localEngineAvailable(ctx, c.resolveLocalEngine(engineID), true)
}

// AttachedCompositionFailure distinguishes an attested native attachment
// rejected by automatic engine selection from an absent connection.
func (c *Chain) AttachedCompositionFailure(ctx context.Context, engineID string) error {
	if c == nil || !c.enableLocal {
		return nil
	}
	p, ok := c.resolveLocalEngine(engineID).(*KyutaiProvider)
	if !ok || p.compositionSHA256 == "" {
		return nil
	}
	var mismatch *StreamCompositionError
	if err := p.streamReadiness(ctx); errors.As(err, &mismatch) {
		return err
	}
	return nil
}
