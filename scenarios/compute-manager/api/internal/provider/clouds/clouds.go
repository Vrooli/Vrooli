// Package clouds gives the API every adapter in rentable, and keeps a key from
// being sent anywhere but its provider or this computer.
package clouds

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/rentable"
)

type Options struct {
	// Token returns the key source for one provider.
	Token func(providerID string) func(context.Context) (string, error)
	// BaseURLs send a provider's calls to a pretend one on this computer. The
	// key goes with them, so any other address is refused.
	BaseURLs   map[string]string
	HTTPClient *http.Client
	Now        func() time.Time
}

// New returns the adapters in the order of the rows.
func New(o Options) ([]provider.Provider, error) {
	for id, base := range o.BaseURLs {
		if !onThisComputer(base) {
			return nil, fmt.Errorf("the pretend address for %s must be on this computer", id)
		}
	}
	var out []provider.Provider
	for _, row := range rentable.All() {
		out = append(out, row.New(rentable.Parts{BaseURL: o.BaseURLs[row.ID], HTTPClient: o.HTTPClient, Token: o.Token(row.ID), Now: o.Now}))
	}
	return out, nil
}

func onThisComputer(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.User != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}
