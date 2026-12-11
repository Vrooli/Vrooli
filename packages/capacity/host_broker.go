package capacity

import (
	"context"
	"fmt"
	"sync"
)

// HostBroker is the shared ledger connection of a long-running process. It
// opens on first use, so the process starts while the ledger is unavailable and
// each admission then fails closed, and it stays open so every admission in the
// process shares one connection. The zero value is ready to use; Close it at
// shutdown. A process that admits once, for the life of one operation, can use
// AcquireScoped or Run instead.
type HostBroker struct {
	// DBPath selects the ledger. Empty is the shared host ledger.
	DBPath string

	mu     sync.Mutex
	broker *Broker
}

// HostBrokerOf wraps an already-open broker, for tests that use a temporary
// ledger. Closing it closes the broker.
func HostBrokerOf(broker *Broker) *HostBroker { return &HostBroker{broker: broker} }

// Broker returns the open ledger connection, opening it first if needed.
func (h *HostBroker) Broker(ctx context.Context) (*Broker, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.broker == nil {
		opened, err := NewBroker(ctx, h.DBPath)
		if err != nil {
			return nil, fmt.Errorf("open capacity broker: %w", err)
		}
		h.broker = opened
	}
	return h.broker, nil
}

// Admit admits work through the shared ledger.
func (h *HostBroker) Admit(ctx context.Context, work Work) (RenewableLease, Verdict, error) {
	broker, err := h.Broker(ctx)
	if err != nil {
		return nil, Verdict{}, err
	}
	return broker.Admit(ctx, work)
}

// Probe asks the shared ledger whether work would be admitted now, recording
// nothing.
func (h *HostBroker) Probe(ctx context.Context, work Work) (Verdict, error) {
	broker, err := h.Broker(ctx)
	if err != nil {
		return Verdict{}, err
	}
	return broker.Probe(ctx, work)
}

// ActiveClaims lists the live claims of one owner id in the shared ledger.
func (h *HostBroker) ActiveClaims(ctx context.Context, ownerID string) ([]ClaimInfo, error) {
	broker, err := h.Broker(ctx)
	if err != nil {
		return nil, err
	}
	return broker.ActiveClaims(ctx, ownerID)
}

// Close releases the ledger connection. The next use opens it again.
func (h *HostBroker) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.broker == nil {
		return nil
	}
	err := h.broker.Close()
	h.broker = nil
	return err
}
