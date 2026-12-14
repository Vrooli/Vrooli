package routing

import (
	"context"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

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
	finalizeCtx, cancel := context.WithTimeout(ctx, r.deps.PerProviderTimeout)
	defer cancel()
	for _, extension := range r.deps.ProviderExtensions {
		if extension == nil {
			continue
		}
		for _, finalized := range extension.Finalize(finalizeCtx, groups) {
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
				for key := range part.anonymousHits {
					if key.providerID == finalized.ProviderID {
						delete(part.anonymousHits, key)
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
