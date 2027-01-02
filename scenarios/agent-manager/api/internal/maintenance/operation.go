package maintenance

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
)

var errOperationNotFound = errors.New("maintenance operation receipt not found")

type operationReceipt struct {
	ID               string
	Revision         int64
	Token            string
	Authority        string
	Reason           string
	Checkpointed     bool
	ReleasedRevision int64
}

type operationStore interface {
	operation(context.Context, string, int64) (operationReceipt, error)
	saveOperation(context.Context, State, State, operationReceipt) error
	checkpointOperation(context.Context, operationReceipt) error
}

func (g *Gate) prepareOperation(ctx context.Context, store operationStore, id, reason, authority string, override bool) (operationReceipt, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state, err := g.store.Load(ctx)
	if err != nil {
		return operationReceipt{}, err
	}
	receipt, err := store.operation(ctx, id, 0)
	if err != nil {
		return operationReceipt{}, err
	}
	if receipt.ID != "" {
		if receipt.Authority != authority || !state.Closed || receipt.Revision != state.Revision || receipt.ReleasedRevision != 0 || receipt.Reason != reason {
			return operationReceipt{}, ErrConflict
		}
		return receipt, nil
	}
	if state.Closed {
		if !override || authority == hostRebootAuthority {
			return operationReceipt{}, ErrClosed
		}
		current, err := store.operation(ctx, "", state.Revision)
		if err != nil {
			return operationReceipt{}, err
		}
		if current.ID != "" && current.Authority != authority {
			return operationReceipt{}, ErrClosed
		}
	}
	var token [24]byte
	if _, err := rand.Read(token[:]); err != nil {
		return operationReceipt{}, err
	}
	next := State{Closed: true, Revision: state.Revision + 1, Owner: authority, Reason: reason}
	receipt = operationReceipt{ID: id, Revision: next.Revision, Token: hex.EncodeToString(token[:]), Authority: authority, Reason: reason}
	if err := store.saveOperation(ctx, state, next, receipt); err != nil {
		return operationReceipt{}, err
	}
	g.signal()
	return receipt, nil
}

func (g *Gate) readOperation(ctx context.Context, store operationStore, id, authority string) (Standing, operationReceipt, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	state, err := g.store.Load(ctx)
	standing := Standing{State: state, Admitting: g.admitting}
	if err != nil || (id == "" && !state.Closed) {
		return standing, operationReceipt{}, err
	}
	receipt, err := store.operation(ctx, id, state.Revision)
	if err != nil {
		return standing, receipt, err
	}
	if receipt.ID != "" && receipt.Authority != authority {
		receipt = operationReceipt{}
	}
	if id != "" && receipt.ID == "" {
		return standing, receipt, errOperationNotFound
	}
	if receipt.ID != "" && receipt.ReleasedRevision == 0 && (!state.Closed || receipt.Revision != state.Revision) {
		return standing, receipt, ErrConflict
	}
	return standing, receipt, nil
}

func (g *Gate) releaseOperation(ctx context.Context, store operationStore, id, token, authority string, revision int64) (operationReceipt, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	receipt, err := store.operation(ctx, id, 0)
	if err != nil {
		return receipt, err
	}
	if receipt.ID != id || receipt.Authority != authority || receipt.Token != token || receipt.Revision != revision {
		return receipt, ErrConflict
	}
	if receipt.ReleasedRevision != 0 {
		return receipt, nil
	}
	state, err := g.store.Load(ctx)
	if err != nil {
		return receipt, err
	}
	if !state.Closed || state.Revision != revision {
		return receipt, ErrConflict
	}
	next := State{Revision: state.Revision + 1, Owner: state.Owner, Reason: state.Reason}
	receipt.ReleasedRevision = next.Revision
	if err := store.saveOperation(ctx, state, next, receipt); err != nil {
		return receipt, fmt.Errorf("release maintenance operation: %w", err)
	}
	g.signal()
	return receipt, nil
}
