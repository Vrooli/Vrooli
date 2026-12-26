package routing

import (
	"context"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

// ProviderExtension owns a provider-specific transport or policy that cannot
// be expressed by the public provider descriptor. The router supplies only
// generic lifecycle hooks; provider identities, credentials and protocols stay
// in the extension's owning integration package.
type ProviderExtension interface {
	BeginQuery(context.Context, string) context.Context
	Handles(string) bool
	AllowAutomatic(context.Context, string, string) bool
	Search(context.Context, *registryv1.ProviderDescriptor, string, int32, string) *routingv1.ProviderResultGroup
	Finalize(context.Context, []*routingv1.ProviderResultGroup) []ProviderFinalization
	PreserveGrouping(string) bool
	AllowTelemetry(string) bool
}

// ProviderFinalization identifies results whose owner could not confirm the
// policy revision at release. The router propagates this generic loss of
// evidence into derived query-part status.
type ProviderFinalization struct {
	ProviderID string
	Reason     string
}

// MaxProviderResponseBytes is the shared bound for provider adapters that
// supply a transport outside the router's generic HTTP path.
const MaxProviderResponseBytes = maxResponseBytes

// InterruptedProvider builds the standard cancellation/deadline group for an
// adapter whose transport was interrupted while the query was in flight.
func InterruptedProvider(ctx context.Context, providerID string) *routingv1.ProviderResultGroup {
	return interruptedProvider(ctx, providerID)
}

// MapProviderGroup applies the provider registry's declared result mapping to
// a response body returned by an owner-specific transport adapter.
func MapProviderGroup(group *routingv1.ProviderResultGroup, provider *registryv1.ProviderDescriptor, body []byte, limit int32) *routingv1.ProviderResultGroup {
	return mapProviderGroup(group, provider, body, limit)
}
