// Command live-check reads a real provider through the credential authority and
// reports what Compute Manager can see there. It never creates, changes or
// deletes anything, and it never prints the key.
//
// It is the operator's read-only readiness check for a provider that has a key
// but is not yet connected, before `compute-manager accounts check` can be used.
// Run it from this folder, naming the provider's id from the accounts catalogue:
//
//	COMPUTE_MANAGER_LIVE_<PROVIDER>=1 go run ./cmd/live-check <provider>
//
// The key is resolved from the credential authority under
// vrooli/compute-manager and is never read from a file, an argument or the
// environment. Provider names come from the accounts catalogue, so nothing here
// decides by a provider's name.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"compute-manager/internal/accounts"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/rentable"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "live-check:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	providerID := ""
	if len(args) > 0 {
		providerID = strings.TrimSpace(args[0])
	}
	row, ok := providerRow(providerID)
	if !ok {
		return fmt.Errorf("no provider %q in the accounts catalogue", providerID)
	}
	providerID = row.ID
	if os.Getenv(confirmVar(providerID)) != "1" {
		return fmt.Errorf("refusing to read a live account: set %s=1 (read-only; changes nothing)", confirmVar(providerID))
	}

	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	authority, err := credentialauthority.Default()
	if err != nil {
		return fmt.Errorf("credential authority: %w", err)
	}
	identity, err := credentialauthority.ParseIdentity(rentable.KeyIdentity)
	if err != nil {
		return fmt.Errorf("parse identity %q: %w", rentable.KeyIdentity, err)
	}
	field := row.Rent.Field
	key, err := authority.Resolve(identity, field)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", field, err)
	}
	if key == "" {
		return fmt.Errorf("%s resolved empty", field)
	}
	fmt.Printf("credential authority resolved %s (%d chars, redacted)\n", field, len(key))

	adapter, ok := rentable.Get(providerID)
	if !ok {
		return fmt.Errorf("no adapter row for %q", providerID)
	}
	p := adapter.New(rentable.Parts{Token: func(context.Context) (string, error) { return key, nil }, Now: time.Now})
	fmt.Printf("adapter: %s, ends itself: %v\n", p.Name(), adapter.EndsItself())

	if prober, ok := p.(provider.KeyProber); ok {
		powers, err := prober.ProbeKey(ctx)
		if err != nil {
			return fmt.Errorf("probe key: %w", err)
		}
		fmt.Printf("key powers: look=%s create=%s delete=%s smallKeys=%v account=%s foreignServers=%d\n",
			yes(powers.Look), yes(powers.Create), yes(powers.Delete), powers.SmallKeys, presence(powers.Account), len(powers.Foreign))
	}

	servers, err := p.List(ctx)
	if err != nil {
		return fmt.Errorf("list servers: %w", err)
	}
	ours := 0
	for _, s := range servers {
		if mark, _ := provider.MarkOf(s.Tags); mark != "" {
			ours++
		}
	}
	fmt.Printf("servers in the account: %d (with our mark: %d)\n", len(servers), ours)

	if source, ok := p.(provider.OfferSource); ok {
		offers, err := source.Offers(ctx)
		if err != nil {
			return fmt.Errorf("offers: %w", err)
		}
		if len(offers) == 0 {
			return errors.New("no offers read")
		}
		sort.Slice(offers, func(i, j int) bool { return offers[i].Monthly.GetMicros() < offers[j].Monthly.GetMicros() })
		fmt.Printf("offers: %d across %d regions\n", len(offers), distinctRegions(offers))
		for i, o := range offers {
			if i >= 5 {
				break
			}
			fmt.Printf("  %s %s/%s %g cores %.1f GB %.0f GB disk $%.4f/hour $%.2f/month\n",
				o.Name, o.Region, o.Size, o.Cores, float64(o.MemoryBytes)/(1<<30),
				float64(o.DiskBytes)/(1<<30), float64(o.Hourly.GetMicros())/1e6, float64(o.Monthly.GetMicros())/1e6)
		}
	}

	if source, ok := p.(provider.LeftoverSource); ok {
		leftovers, err := source.Leftovers(ctx)
		if err != nil {
			fmt.Printf("leftovers: %v\n", err)
		} else {
			fmt.Printf("leftovers: %d\n", len(leftovers))
		}
	}
	if source, ok := p.(provider.ChargeSource); ok {
		from := time.Now().AddDate(0, -1, 0).UTC()
		charges, err := source.Charges(ctx, from, time.Now().UTC())
		switch {
		case errors.Is(err, provider.ErrKeyRefused):
			fmt.Println("charges: the key may not read billing")
		case err != nil:
			fmt.Printf("charges: %v\n", err)
		default:
			fmt.Printf("charges in the last month: %d\n", len(charges))
		}
	}
	return nil
}

// providerRow finds a catalogue row. With no id it takes the first one, so a
// bare run still works without naming a provider here.
func providerRow(id string) (accounts.Provider, bool) {
	for _, p := range accounts.Catalogue() {
		if id == "" || p.ID == id {
			return p, true
		}
	}
	return accounts.Provider{}, false
}

func confirmVar(providerID string) string {
	return "COMPUTE_MANAGER_LIVE_" + strings.ToUpper(providerID)
}

func yes(b *bool) string {
	switch {
	case b == nil:
		return "unknown"
	case *b:
		return "yes"
	default:
		return "no"
	}
}

func presence(s string) string {
	if s == "" {
		return "(none)"
	}
	return "(present)"
}

func distinctRegions(offers []provider.Offer) int {
	seen := map[string]bool{}
	for _, o := range offers {
		seen[o.Region] = true
	}
	return len(seen)
}
