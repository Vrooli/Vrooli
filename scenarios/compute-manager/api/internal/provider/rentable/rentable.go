// Package rentable builds the adapter of each provider in the accounts
// catalogue. The API and the watcher build theirs from the same rows. It stays
// apart from that catalogue because the watcher has no database.
package rentable

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/digitalocean"
	"compute-manager/internal/provider/hetzner"
	"compute-manager/internal/provider/runpod"
	"compute-manager/internal/provider/shadeform"
)

// Parts is what every adapter needs from the program it runs in.
type Parts struct {
	// BaseURL is empty for the provider's own address. Any other address is a
	// pretend provider.
	BaseURL    string
	HTTPClient *http.Client
	Token      func(context.Context) (string, error)
	Now        func() time.Time
}

// Row is one provider.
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
const KeyIdentity = "vrooli/compute-manager"

// EndsItself reports whether the provider ends a rental at a set time without
// being asked again. Nothing else needs to watch it, or hold its key.
func (r Row) EndsItself() bool {
	_, ok := r.New(Parts{}).(provider.SelfEnder)
	return ok
}

var rows = []Row{
	{"digitalocean", "DigitalOcean", "digitalocean-watch-token", func(p Parts) provider.Provider {
		return &digitalocean.Provider{BaseURL: p.BaseURL, HTTPClient: p.HTTPClient, Token: p.Token, Now: p.Now}
	}},
	{"hetzner", "Hetzner", "hetzner-watch-token", func(p Parts) provider.Provider {
		return &hetzner.Provider{BaseURL: p.BaseURL, HTTPClient: p.HTTPClient, Token: p.Token, Now: p.Now}
	}},
	{"runpod", "RunPod", "runpod-watch-key", func(p Parts) provider.Provider {
		return &runpod.Provider{BaseURL: p.BaseURL, HTTPClient: p.HTTPClient, Token: p.Token, Now: p.Now}
	}},
	{"shadeform", "Shadeform", "", func(p Parts) provider.Provider {
		return &shadeform.Provider{BaseURL: p.BaseURL, HTTPClient: p.HTTPClient, Token: p.Token, Now: p.Now}
	}},
}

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
