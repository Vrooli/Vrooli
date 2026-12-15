package routing

import (
	"context"
	"slices"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

type federationJoinKey struct{}

// WithFederationJoin lets a request with an independently authenticated
// provider wait for that work before releasing protected local evidence.
// The router never receives the other provider's credentials or results.
func WithFederationJoin(ctx context.Context, join func(context.Context)) context.Context {
	return context.WithValue(ctx, federationJoinKey{}, join)
}

func (r *Router) providerExtension(providerID string) ProviderExtension {
	for _, extension := range r.deps.ProviderExtensions {
		if extension != nil && extension.Handles(providerID) {
			return extension
		}
	}
	return nil
}

func (r *Router) filterExtensionAutomatic(ctx context.Context, providers []*registryv1.ProviderDescriptor, scope string) []*registryv1.ProviderDescriptor {
	filtered := providers[:0]
	for _, provider := range providers {
		extension := r.providerExtension(provider.GetProviderId())
		if extension == nil || extension.AllowAutomatic(ctx, provider.GetProviderId(), scope) {
			filtered = append(filtered, provider)
		}
	}
	return filtered
}

func (r *Router) finalizeProviderExtensions(ctx context.Context, groups []*routingv1.ProviderResultGroup, parts []*queryPartState) {
	if len(r.deps.ProviderExtensions) == 0 {
		return
	}
	finalizeCtx, cancel := federationContext(ctx, r.deps.PerProviderTimeout)
	defer cancel()
	for _, extension := range r.deps.ProviderExtensions {
		if extension == nil || !slices.ContainsFunc(groups, func(g *routingv1.ProviderResultGroup) bool { return extension.Handles(g.GetProviderId()) }) {
			continue
		}
		// Even if admission expires, run the finalizer with the cancelled
		// context so protected evidence is discarded before assembly.
		slots := r.ownerSlots(ctx)
		admitted := slots.acquire(finalizeCtx)
		outcomes := extension.Finalize(finalizeCtx, groups)
		if admitted {
			slots.release()
		}
		for _, finalized := range outcomes {
			for _, part := range parts {
				if _, ok := part.providers[finalized.ProviderID]; !ok {
					continue
				}
				part.degraded = true
				part.reason = finalized.Reason
				for key := range part.hits {
					if key.providerID == finalized.ProviderID {
						delete(part.hits, key)
					}
				}
			}
		}
	}
}

func (r *Router) mustPreserveProviderGrouping(groups []*routingv1.ProviderResultGroup) bool {
	for _, group := range groups {
		if group == nil || len(group.GetHits()) == 0 {
			continue
		}
		if extension := r.providerExtension(group.GetProviderId()); extension != nil && extension.PreserveGrouping(group.GetProviderId()) {
			return true
		}
	}
	return false
}

func (r *Router) allowProviderTelemetry(targets []*registryv1.ProviderDescriptor) bool {
	for _, target := range targets {
		if extension := r.providerExtension(target.GetProviderId()); extension != nil && !extension.AllowTelemetry(target.GetProviderId()) {
			return false
		}
	}
	return true
}
