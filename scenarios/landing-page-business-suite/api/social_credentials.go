package main

import (
	"context"
	"strings"

	"landing-page-business-suite-api/internal/administration"
)

// socialCredentialResolver resolves an OAuth client id or secret from the
// credential authority by its declared field. A field the operator has not
// provisioned is reported unconfigured, never as an empty value, so an
// unconfigured provider is cleanly unavailable rather than half-working.
func socialCredentialResolver(_ context.Context, field string) (string, bool) {
	value, err := administration.ResolveAuthorityCredential(field)
	if err != nil || strings.TrimSpace(value) == "" {
		return "", false
	}
	return strings.TrimSpace(value), true
}
