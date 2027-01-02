package computers

import (
	"context"

	"compute-manager/internal/accounts"
	"compute-manager/internal/provider"
	"compute-manager/internal/reconcile"
)

// Comparison is what this list needs from the comparison with each provider.
type Comparison interface {
	Found(ctx context.Context, providerID string) ([]reconcile.Found, error)
	Comparisons(ctx context.Context) ([]reconcile.Comparison, error)
}

// Reconciled reads the servers the last comparison saw. It never calls a
// provider.
type Reconciled struct{ From Comparison }

// Found lists the servers that are still there, and the providers whose last
// comparison failed.
func (r Reconciled) Found(ctx context.Context) ([]FoundServer, []Problem, error) {
	found, err := r.From.Found(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	comparisons, err := r.From.Comparisons(ctx)
	if err != nil {
		return nil, nil, err
	}
	observed := map[string]reconcile.Comparison{}
	var problems []Problem
	for _, c := range comparisons {
		observed[c.Provider] = c
		if c.Problem != "" {
			problems = append(problems, Problem{Source: c.Provider, Reason: c.Problem, LastGoodAt: c.GoodAt})
		}
	}
	var out []FoundServer
	for _, f := range found {
		if f.Kind != provider.ResourceServer || !f.GoneAt.IsZero() {
			continue
		}
		out = append(out, FoundServer{
			Provider: f.Provider, ProviderName: accounts.Name(f.Provider), ProviderURL: console(f.Provider), ServerID: f.ID,
			Name: f.Name, Region: f.Region, Address: f.Address,
			Arch: f.Offer.Arch, Cores: f.Offer.Cores, MemoryBytes: f.Offer.MemoryBytes, DiskBytes: f.Offer.DiskBytes,
			GPUName: f.Offer.GPUName, GPUMemoryBytes: f.Offer.GPUMemoryBytes,
			Monthly: f.Monthly, TaxBasis: f.Offer.TaxBasis, CreatedAt: f.CreatedAt, ObservedAt: observed[f.Provider].GoodAt,
		})
	}
	return out, problems, nil
}
