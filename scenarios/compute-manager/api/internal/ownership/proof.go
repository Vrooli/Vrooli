package ownership

import (
	"context"
	"net/http"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

type proofKey struct{}

// KeepProof keeps the owner's own sign-in with their request, so that another
// app, asked because of it, sees who asks. It runs after the sign-in was
// checked.
//
// Only the installation's sign-in is kept. The other proofs of the owner, the
// tunnel's and the packaged app's, are good for this app alone. An agent's or
// another app's identity is never taken for the owner's.
func KeepProof(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, err := authn.RequireHuman(r.Context()); err == nil && p.Source == identity.SourceScenarioAuthenticator && Owns(r.Context()) {
			r = r.WithContext(context.WithValue(r.Context(), proofKey{}, authn.SignedInBearer(r.Header)))
		}
		next.ServeHTTP(w, r)
	})
}

// Proof is the whole Authorization header KeepProof kept, or nothing.
func Proof(ctx context.Context) string {
	proof, _ := ctx.Value(proofKey{}).(string)
	return proof
}
