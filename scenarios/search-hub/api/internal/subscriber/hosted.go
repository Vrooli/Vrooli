package subscriber

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
)

func fetchJWKS(client *http.Client, baseURL string) consumeridentity.Fetcher {
	return func(incoming *http.Request) ([]byte, error) {
		req, err := http.NewRequestWithContext(incoming.Context(), http.MethodGet, baseURL+"/.well-known/jwks.json", nil)
		if err != nil {
			return nil, consumeridentity.ErrKeySetUnavailable
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, consumeridentity.ErrKeySetUnavailable
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, consumeridentity.ErrKeySetUnavailable
		}
		const limit = 128 << 10
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || len(body) > limit {
			return nil, consumeridentity.ErrKeySetUnavailable
		}
		return body, nil
	}
}

func hostedSearch(index *corpus, proof *consumeridentity.Cache, client *http.Client, baseURL string) func(context.Context, string, int32, string) Result {
	return func(ctx context.Context, query string, limit int32, token string) Result {
		proofRequest := (&http.Request{}).WithContext(ctx)
		claims, err := proof.Verify(proofRequest, token)
		switch {
		case errors.Is(err, consumeridentity.ErrExpired):
			return Result{Err: errExpired}
		case errors.Is(err, consumeridentity.ErrKeySetUnavailable):
			return Result{Err: errUnavailable}
		case err != nil || claims.Credit != nil || strings.TrimSpace(claims.Email) == "":
			return Result{Err: errDenied}
		}
		tokenExpiry := time.Unix(claims.ExpiresAt, 0)
		if !time.Now().Before(tokenExpiry) {
			return Result{Err: errExpired}
		}
		// A request-local client uses the shared signed-lease verifier and never
		// retains another caller's lease or honors a lease after revocation.
		entitlements := entitlementclient.NewClient(baseURL, nil, client)
		lease, err := entitlements.GetWithAccess(ctx, claims.Email, token)
		switch {
		case errors.Is(err, entitlementclient.ErrLeaseExpired):
			return Result{Err: errExpired}
		case errors.Is(err, entitlementclient.ErrLeaseUnauthorized):
			return Result{Err: errDenied}
		case err != nil:
			return Result{Err: errUnavailable}
		}
		if !hasSubscriberGrant(lease) {
			return Result{Err: errDenied}
		}
		expiry := lease.NotAfter
		if tokenExpiry.Before(expiry) {
			expiry = tokenExpiry
		}
		if !time.Now().Before(expiry) {
			return Result{Err: errExpired}
		}
		return Result{Hits: index.search(ctx, query, limit), ValidUntil: expiry}
	}
}

// This hosted corpus requires its own commercial offer entitlement. Legacy
// global features and entitlements for other apps carry no permission.
func hasSubscriberGrant(lease entitlementclient.Payload) bool {
	for _, grant := range lease.AppEntitlements {
		if grant.AppKey != appKey || !slices.Contains(grant.Features, feature) {
			continue
		}
		switch grant.Status {
		case "active", "trialing", "past_due":
			return true
		}
	}
	return false
}
