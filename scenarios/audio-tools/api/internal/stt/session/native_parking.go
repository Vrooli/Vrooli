package session

import "context"

// A terminal error can leave acknowledged input unprocessed. Keep those
// bytes under the parked replay budget when the last owner exits. Only a
// terminal with full coverage can retire its journal at persistence time.
func nativeReplayClosed(reason TerminalReason, received, processed int64) bool {
	return reason != TerminalNone && received == processed
}

// PinNativeReplay fences the current ledger while a transport is admitting
// or a retained recognizer is running. The recognizer keeps its own pin for
// the entire detached grace period. The last release may park a recoverable
// native turn once nobody can advance it.
func (r *Registry) PinNativeReplay(ctx context.Context, ledger *Ledger) (func() error, error) {
	id := ledger.SessionID()
	unlock := r.acquireSessionLock(id)
	defer unlock()
	return r.pinNativeReplayLocked(ctx, id, ledger)
}

func (r *Registry) pinNativeReplayLocked(ctx context.Context, id string, ledger *Ledger) (func() error, error) {
	if r.nativeReplay == nil {
		return func() error { return nil }, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessions[id] != ledger || ledger.isRetired() {
		return nil, ErrTerminal
	}
	if r.nativePins == nil {
		r.nativePins = make(map[*Ledger]int)
	}
	r.nativePins[ledger]++
	return func() error { return r.unpinNativeReplay(context.WithoutCancel(ctx), id, ledger) }, nil
}

func (r *Registry) unpinNativeReplay(ctx context.Context, id string, ledger *Ledger) error {
	unlock := r.acquireSessionLock(id)
	defer unlock()

	r.mu.Lock()
	pins := r.nativePins[ledger]
	if pins > 1 {
		r.nativePins[ledger]--
		r.mu.Unlock()
		return nil
	}
	delete(r.nativePins, ledger)
	current, directory := r.sessions[id], r.spoolDirs[id]
	r.mu.Unlock()
	if pins == 0 || current != ledger || ledger.isRetired() || directory == "" ||
		ledger.NativeRoute() == (NativeRoute{}) {
		return nil
	}
	state := ledger.MetadataSnapshot()
	if nativeReplayClosed(state.TerminalReason, state.ReceivedSequence, state.ProcessedSequence) {
		return nil
	}

	// Keep every accepted byte and commit in its current journal. A
	// successful park changes admission accounting only; the existing
	// expiry timer still owns removal.
	if err := r.persistLocked(ctx, ledger); err != nil {
		return err
	}
	key := nativeReplayKey{directory, id}
	if state.ReceivedSequence < 0 && state.CommittedCount == 0 {
		// A disconnected microphone may never send PCM. Keep the durable
		// route and credentials until expiry, but there is no replay audio
		// to park. A cold reopen authenticates and reserves before use.
		if err := r.nativeReplay.release(key); err != nil {
			return err
		}
	} else {
		token, actor := ledger.nativeReplayIdentity()
		parked, err := r.nativeReplay.park(key, token, actor)
		if err != nil || !parked {
			return err
		}
	}

	ledger.retire()
	r.mu.Lock()
	delete(r.sessions, id)
	delete(r.persisted, id)
	delete(r.logOps, id)
	r.mu.Unlock()
	if r.roots != nil {
		r.roots.RecordWrite(ctx)
	}
	return nil
}

func (l *Ledger) nativeReplayIdentity() (token, actor string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg.ResumeToken, l.nativeRoute.Actor
}
