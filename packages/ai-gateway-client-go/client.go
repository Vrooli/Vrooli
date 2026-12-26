// Package aigatewayclient shares RoutingService transport setup while callers
// retain their request policy, payload shaping, and response handling.
package aigatewayclient

import (
	"context"
	"errors"
	"strings"
)

// URLResolver resolves the Gateway address for one caller operation.
type URLResolver func(context.Context) (string, error)

// ResolveBaseURL preserves resolver errors and normalizes the address shared by
// Gateway consumers. Empty-address behavior stays with each caller.
func ResolveBaseURL(ctx context.Context, resolve URLResolver) (string, error) {
	if resolve == nil {
		return "", ErrResolverUnavailable
	}
	baseURL, err := resolve(ctx)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(strings.TrimSpace(baseURL), "/"), nil
}

// ErrResolverUnavailable reports a missing resolver. Callers may wrap it in
// their existing scenario-specific configuration error.
var ErrResolverUnavailable = errors.New("AI Gateway URL resolver is not configured")

// NewClient centralizes the common factory step without importing a generated
// protocol package. The caller supplies its generated client constructor, so
// policy and protocol dependencies stay in the caller's module.
func NewClient[H any, T any](httpClient H, baseURL string, factory func(H, string) T) T {
	return factory(httpClient, strings.TrimRight(strings.TrimSpace(baseURL), "/"))
}
