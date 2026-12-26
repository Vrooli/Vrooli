// Package reconcile compares provider inventory with durable local records.
// A sweep reports divergence and never destroys a resource.
package reconcile

import (
	"context"
	"errors"
	"fmt"
	"time"

	"compute-manager/internal/provider"
)

type Kind string

const (
	ProviderOnly Kind = "provider_only"
	LocalOnly    Kind = "local_only"
	StateDrift   Kind = "state_drift"
	CostDrift    Kind = "cost_divergence"
)

type Local struct {
	Owner         string
	InstanceID    string
	ProviderID    string
	State         string
	ReservationID string
	CreatedAt     time.Time
}

type Finding struct {
	InstanceID string
	Kind       Kind
	ProviderID string
	Detail     string
}

type CostObservation struct {
	ProviderID, InstanceID string
	MeteredMinutes         int64
	ProviderMinutes        int64
	DeltaMinutes           int64
	Alarm                  bool
}

// CompareCost compares locally-derived lifecycle usage with provider
// accounting observations. It only reports; it never alters usage or money.
func CompareCost(metered map[string]int64, statements []provider.BillingStatement, threshold int64) []CostObservation {
	out := make([]CostObservation, 0, len(statements))
	for _, statement := range statements {
		out = append(out, compareMinutes(metered[statement.ProviderInstanceID], statement, threshold))
	}
	return out
}

func compareMinutes(local int64, statement provider.BillingStatement, threshold int64) CostObservation {
	delta := local - statement.Minutes
	if delta < 0 {
		delta = -delta
	}
	return CostObservation{ProviderID: statement.Provider, InstanceID: statement.ProviderInstanceID, MeteredMinutes: local, ProviderMinutes: statement.Minutes, DeltaMinutes: delta, Alarm: delta > max(0, threshold)}
}

type Service struct {
	Provider provider.Provider
	// Settle closes usage for a locally-recorded instance that the provider no
	// longer has. It must not destroy provider resources.
	Settle func(context.Context, Local) error
}

func (s Service) Sweep(ctx context.Context, local []Local) ([]Finding, error) {
	if s.Provider == nil {
		return nil, fmt.Errorf("reconciliation provider is unavailable")
	}
	observed, err := s.Provider.List(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]provider.Instance, len(observed))
	for _, item := range observed {
		byID[item.ID] = item
	}
	localByID := make(map[string]Local, len(local))
	findings := make([]Finding, 0)
	for _, item := range local {
		localByID[item.ProviderID] = item
		observedItem, ok := byID[item.ProviderID]
		if !ok {
			// Inventory may be paginated or stale. Only exact absence closes usage.
			exact, err := s.Provider.Describe(ctx, item.ProviderID)
			if err == nil && exact.ID == item.ProviderID && exact.ID != "" {
				observedItem, ok = exact, true
			} else if !errors.Is(err, provider.ErrInstanceNotFound) {
				findings = append(findings, Finding{InstanceID: item.InstanceID, Kind: StateDrift, ProviderID: item.ProviderID, Detail: "provider absence unconfirmed; usage remains open"})
				continue
			}
		}
		if !ok {
			if s.Settle != nil {
				if err := s.Settle(ctx, item); err != nil {
					return nil, fmt.Errorf("settle local-only instance %s: %w", item.ProviderID, err)
				}
			}
			findings = append(findings, Finding{InstanceID: item.InstanceID, Kind: LocalOnly, ProviderID: item.ProviderID, Detail: "local instance is absent at provider"})
			continue
		}
		if item.State != "" && item.State != "running" {
			findings = append(findings, Finding{InstanceID: item.InstanceID, Kind: StateDrift, ProviderID: item.ProviderID, Detail: fmt.Sprintf("local state %s differs from provider instance %s", item.State, observedItem.ID)})
		}
	}
	for _, item := range observed {
		if _, ok := localByID[item.ID]; !ok {
			findings = append(findings, Finding{Kind: ProviderOnly, ProviderID: item.ID, Detail: "provider instance is absent from local records"})
		}
	}
	return findings, nil
}
