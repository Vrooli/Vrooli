package middleware

import (
	"context"
	"net/http"
	"time"

	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/entitlement"
)

// Account authenticates the exact token that downstream services will use.
// Offline leases remain available to local capacity checks. They cannot bind
// an unverified caller to the previous operator's online account.
func Account(service *entitlement.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return monetization.InjectEntitlement(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			identity, token, err := service.ResolveConsumer(ctx)
			account := monetization.WithAccessToken(r.Context(), "")
			if err == nil && identity != "" && token != "" {
				account = monetization.WithUserIdentity(monetization.WithAccessToken(account, token), identity)
				lease, err := service.GetEntitlement(ctx, identity, token)
				if err == nil && lease.UserIdentity == identity {
					account = monetization.WithSnapshot(account, lease)
				}
			}
			next.ServeHTTP(w, r.WithContext(account))
		}))
	}
}
