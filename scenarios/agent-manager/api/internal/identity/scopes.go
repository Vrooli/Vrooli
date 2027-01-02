package identity

import (
	"github.com/vrooli/api-core/scopecatalog"
)

// IntersectScopes computes the one-way attenuation of account, profile and
// request scopes. A nil input means that layer did not narrow the account;
// an explicit empty slice means that layer grants nothing. The canonical
// implementation lives in the shared scope registry so a run-minting boundary
// and the shared middleware cannot derive attenuation differently.
func IntersectScopes(account, profile, requested []string) []string {
	return scopecatalog.Attenuate(account, profile, requested)
}
