package integration

import (
	"context"
	"net/http"

	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys/keysv1connect"
)

// Onboarding is where a person types keys.
type Onboarding struct{ Resolve Resolve }

// HasKeyPages says whether the installed one opens a single key by its
// address. Looking for the service sends nothing and reads no key.
func (o Onboarding) HasKeyPages(ctx context.Context) bool {
	if o.Resolve == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, quick)
	defer cancel()
	base, err := o.Resolve(ctx, "vrooli-onboarding")
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+keysv1connect.KeysServiceListKeysProcedure, nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_ = res.Body.Close()
	return res.StatusCode != http.StatusNotFound && res.StatusCode < http.StatusInternalServerError
}
