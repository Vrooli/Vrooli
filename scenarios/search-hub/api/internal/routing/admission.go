package routing

import (
	"context"
	"errors"
	"sync/atomic"
)

// The two pools share the configured width, never the slots. An unattended
// sweep cannot occupy a caller's transport or become its in-flight leader.
type workSlots chan struct{}

type queueObservationKey struct{}

func backgroundWork(ctx context.Context) bool {
	return isBackgroundEvaluation(ctx) || isRoutingEvaluation(ctx)
}

func (r *Router) ownerSlots(ctx context.Context) workSlots {
	if backgroundWork(ctx) {
		return r.backgroundPool
	}
	return r.foregroundPool
}

// Admit the actual owner call after coalescing. A cancelled waiter cannot
// acquire a slot and send work even when cancellation races with a release.
func (pool workSlots) acquire(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case pool <- struct{}{}:
	default:
		if count, _ := ctx.Value(queueObservationKey{}).(*atomic.Int64); count != nil {
			count.Add(1)
		}
		select {
		case pool <- struct{}{}:
		case <-ctx.Done():
			return false
		}
	}
	if ctx.Err() != nil {
		pool.release()
		return false
	}
	return true
}

func (pool workSlots) release() { <-pool }

var errModelCapacity = errors.New("optional model capacity exhausted")

func (r *Router) modelSlots(ctx context.Context) workSlots {
	if backgroundWork(ctx) {
		return r.backgroundModels
	}
	return r.foregroundModels
}

// Optional inference never queues ahead of mandatory owner reads.
func (pool workSlots) tryAcquire(ctx context.Context) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case pool <- struct{}{}:
		return true
	default:
		return false
	}
}

func (r *Router) semanticShortlist(ctx context.Context, request ProviderDescriptionQuery, profiles []ProviderProfile) ([]ProviderProfile, DescriptionIndexResult) {
	timeout, ok := r.rerankBudgetWithTimeout(ctx, r.deps.RerankTimeout)
	if !ok || ctx.Err() != nil {
		return nil, DescriptionIndexResult{Reason: "routing_index_budget_exhausted"}
	}
	models := r.modelSlots(ctx)
	if !models.tryAcquire(ctx) {
		return nil, DescriptionIndexResult{Reason: "routing_index_capacity_exhausted"}
	}
	defer models.release()
	modelCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return r.deps.DescriptionIndex.Shortlist(modelCtx, request, profiles)
}
