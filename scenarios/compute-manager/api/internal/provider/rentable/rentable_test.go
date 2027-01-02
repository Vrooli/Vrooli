package rentable

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"compute-manager/internal/accounts"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/catalog"
)

// A rental at a provider whose adapter lacks one of these could be started and
// then never ended by the watcher.
func TestEveryRentableProviderCanBeWatched(t *testing.T) {
	for _, known := range accounts.Catalogue() {
		row, ok := Get(known.ID)
		if !known.Implemented {
			if ok {
				t.Errorf("%s has no adapter, but one is registered here", known.ID)
			}
			continue
		}
		if !ok {
			t.Errorf("%s can be connected, but has no adapter here", known.ID)
			continue
		}
		if row.Name != known.Name || row.WatchField != known.Watch.Field || accounts.CredentialID != KeyIdentity {
			t.Errorf("%s: the watcher would look for its key in another place than it is asked for", known.ID)
		}
		if row.EndsItself() != (known.Watch.Field == "") {
			t.Errorf("%s: a watcher key is needed exactly when the provider doesn't end rentals itself", known.ID)
		}
		adapter := row.New(Parts{})
		if adapter.Name() != row.ID {
			t.Errorf("row %s builds the adapter for %s", row.ID, adapter.Name())
		}
		if _, ok := adapter.(provider.ResourceOwner); !ok {
			t.Errorf("%s can't end disks and addresses", row.ID)
		}
		if _, ok := adapter.(provider.KeyProber); !ok {
			t.Errorf("%s can't say what a key may do", row.ID)
		}
		// A machine carries our mark at the provider, so the watcher can find
		// it again by that mark. A lease carries no mark of ours, so it is
		// found by the intent that made it instead.
		if kind, ok := catalog.Get(row.ID); ok && kind.Scope.Lease {
			if _, ok := adapter.(provider.IntentRecoveryProvider); !ok {
				t.Errorf("%s is a lease with no mark of ours, and can't be found by its intent", row.ID)
			}
		} else if _, ok := adapter.(provider.Marked); !ok {
			t.Errorf("%s can't show our mark", row.ID)
		}
	}
}

// A provider that is declared but has no adapter is listed so a person sees it
// coming, and can never be connected until one exists.
func TestADeclaredProviderWithoutAnAdapterIsNeverRentable(t *testing.T) {
	planned := 0
	for _, known := range accounts.Catalogue() {
		if known.Implemented {
			continue
		}
		planned++
		if _, ok := Get(known.ID); ok {
			t.Errorf("%s has no adapter, yet it is rentable", known.ID)
		}
	}
	if planned == 0 {
		t.Fatal("no provider is declared ahead of its adapter")
	}
}

type closed struct{ calls int }

func (c *closed) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls++
	return nil, errors.New("nothing is reachable in this test")
}

func TestAKeyGoesOnlyToItsOwnKindOfProvider(t *testing.T) {
	for _, row := range All() {
		for name, c := range map[string]struct {
			key, address string
			refusal      error
		}{
			"real key, real provider":       {"a-real-key", "", nil},
			"pretend key, pretend provider": {PretendKey + "key", "http://127.0.0.1:9", nil},
			"pretend key, real provider":    {PretendKey + "key", "", ErrPretendKey},
			"real key, pretend provider":    {"a-real-key", "http://127.0.0.1:9", ErrRealKey},
		} {
			t.Run(row.ID+" "+name, func(t *testing.T) {
				wire := &closed{}
				adapter := row.New(Parts{BaseURL: c.address, HTTPClient: &http.Client{Transport: wire}, Token: func(context.Context) (string, error) { return c.key, nil }})
				_, err := adapter.(provider.KeyProber).ProbeKey(t.Context())
				if c.refusal == nil {
					if wire.calls == 0 {
						t.Fatalf("the provider was never asked: %v", err)
					}
					return
				}
				if wire.calls > 0 || !errors.Is(err, c.refusal) || !errors.Is(err, provider.ErrKeyRefused) {
					t.Fatalf("%v after %d calls", err, wire.calls)
				}
			})
		}
	}
}
