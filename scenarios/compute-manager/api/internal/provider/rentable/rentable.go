// Package rentable gives every program that holds a provider key the same
// adapters, built from the one catalogue row for each provider. The watcher has
// no database, so it reads the rows here rather than the account catalogue,
// which is the same table projected for the API.
package rentable

import (
	"context"
	"fmt"
	"strings"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/catalog"
)

// Parts is what every adapter needs from the program it runs in.
type Parts = provider.Conn

// Row is one provider, as the watcher and the API need it.
type Row struct {
	ID, Name string
	// WatchField is where the watcher's own key is kept, under KeyIdentity.
	// Empty when the provider ends rentals itself.
	WatchField string
	build      func(Parts) provider.Provider
}

// PretendKey starts every key of a pretend provider.
const PretendKey = "pretend-"

// A key goes only where it belongs. Both are refusals of the key, so nothing
// reads them as an answer about a server.
var (
	ErrPretendKey = fmt.Errorf("%w: a pretend key never goes to a real provider", provider.ErrKeyRefused)
	ErrRealKey    = fmt.Errorf("%w: a real key never goes to a pretend provider", provider.ErrKeyRefused)
)

// New builds the adapter. Every program that holds a provider key gets its
// adapters here, so no setting that is missing or wrong sends a key to the
// other kind of provider.
func (r Row) New(p Parts) provider.Provider {
	if read := p.Token; read != nil {
		p.Token = func(ctx context.Context) (string, error) {
			key, err := read(ctx)
			switch pretend := strings.HasPrefix(key, PretendKey); {
			case err != nil:
				return "", err
			case key != "" && pretend && p.BaseURL == "":
				return "", ErrPretendKey
			case key != "" && !pretend && p.BaseURL != "":
				return "", ErrRealKey
			}
			return key, nil
		}
	}
	return r.build(p)
}

// KeyIdentity is where every provider key lives in the credential authority.
// It is the same on both computers, because Bridge delivers a key to the
// address it was read from.
const KeyIdentity = catalog.CredentialID

// EndsItself reports whether the provider ends a rental at a set time without
// being asked again. Nothing else needs to watch it, or hold its key.
func (r Row) EndsItself() bool {
	_, ok := r.New(Parts{}).(provider.SelfEnder)
	return ok
}

// rows is the catalogue, projected for a program that holds keys.
var rows = func() []Row {
	implemented := catalog.Implemented()
	out := make([]Row, 0, len(implemented))
	for _, d := range implemented {
		out = append(out, Row{ID: d.ID, Name: d.Name, WatchField: d.Watch.Field, build: d.Adapter})
	}
	return out
}()

// All returns every row.
func All() []Row { return append([]Row(nil), rows...) }

// Get finds a row by provider ID.
func Get(id string) (Row, bool) {
	for _, row := range rows {
		if row.ID == id {
			return row, true
		}
	}
	return Row{}, false
}
