// Package accounts owns what Compute Manager may do at each provider: which
// ones are connected, what the person allowed there, which key serves it, and
// what the provider sells and at what price.
package accounts

import (
	"slices"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/catalog"
)

// CredentialID is where every provider key lives in the credential authority.
const CredentialID = catalog.CredentialID

// keyPages is where a person types a key. It never passes through here.
const keyPages = catalog.KeyPageRoot

// The shapes below are the catalogue's own, so there is one declaration of
// each and not two that can drift.
type (
	// Region is a place a provider rents in.
	Region = catalog.Region
	// Key is one credential a provider can issue for one purpose.
	Key = catalog.Key
	// Billing is how the provider charges, with the page that says so.
	Billing = catalog.Billing
)

// Provider is everything Compute Manager knows about one provider before it is
// connected. Adding a provider is one row in the catalogue and one adapter.
type Provider struct {
	ID, Name string
	// Computers by the month, and graphics computers.
	Monthly, Graphics bool
	// Regions shown before the account was read.
	Regions []Region

	ConsoleURL, KeysURL, PaymentURL string
	// LeftoverURLs are the pages that list each kind of thing a server can leave
	// behind. A kind without one opens ConsoleURL.
	LeftoverURLs map[provider.ResourceKind]string
	// Look can only read. Its Field is empty when there is no such key, and
	// then the full one is held and used only for what the person allowed.
	Look Key
	// Rent can look, rent and end.
	Rent Key
	// Watch is the watcher's own key. FullKeyOnly means it cannot be smaller
	// than Rent.
	Watch       Key
	FullKeyOnly bool

	Billing Billing
	// PriceSource is where the prices are read.
	PriceSource string
	// Unproven says in one sentence what has not been tried. Empty when the
	// provider was used for real.
	Unproven string
	// Implemented says whether an adapter can talk to it. A provider that is
	// declared but has none is listed and refused.
	Implemented bool
	// Recommended is the one a bare setup connects.
	Recommended bool
}

// catalogue is the providers, projected from the one declarative table.
var catalogue = func() []Provider {
	rows := catalog.All()
	out := make([]Provider, 0, len(rows))
	for _, d := range rows {
		out = append(out, Provider{
			ID: d.ID, Name: d.Name, Monthly: d.Scope.Monthly, Graphics: d.Scope.Graphics,
			Regions:      d.Regions,
			ConsoleURL:   d.ConsoleURL,
			KeysURL:      d.KeysURL,
			PaymentURL:   d.PaymentURL,
			LeftoverURLs: d.LeftoverURLs,
			Look:         d.Look, Rent: d.Rent, Watch: d.Watch, FullKeyOnly: d.Scope.FullKeyOnly,
			Billing: d.Billing, PriceSource: d.PriceSource,
			Unproven: d.Unproven, Implemented: d.Implemented(), Recommended: d.Recommended,
		})
	}
	return out
}()

// Catalogue lists every provider that can be connected, best supported first.
func Catalogue() []Provider { return slices.Clone(catalogue) }

// LeftoverPage is where a person finds and deletes a leftover on the provider's
// own site. The IDs its API gives open no page of their own there.
func LeftoverPage(providerID string, kind provider.ResourceKind) string {
	p, _ := find(providerID)
	if page := p.LeftoverURLs[kind]; page != "" {
		return page
	}
	return p.ConsoleURL
}

func find(id string) (Provider, bool) {
	i := slices.IndexFunc(catalogue, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return catalogue[i], true
}

// fields lists the credential fields in the order a read may use them.
func (p Provider) fields(allowed bool) []string {
	fields := []string{p.Look.Field, p.Rent.Field}
	if allowed {
		slices.Reverse(fields)
	}
	return slices.DeleteFunc(fields, func(f string) bool { return f == "" })
}
