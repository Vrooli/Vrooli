package duplex

import (
	"context"
	"errors"
	"time"
)

const (
	defaultRecoveryInterval = 30 * time.Second
	recoveryPassTimeout     = 2 * time.Second
	recoveryPassSize        = 8
)

// automaticRecoveryJournal selects only saved measurements. Unknown provider
// outcomes and unconfirmed reservation intents still need owner reconciliation.
type automaticRecoveryJournal interface {
	RecoveryJournal
	pendingSettlements(context.Context, string, int) ([]JournalOperation, error)
	noteSettlementRecoveryAttempt(context.Context, JournalOperation) (bool, error)
}

// runRecovery uses only the current admitted session's cancellable context.
// Schedule no work when there is no live authenticated caller.
func (a *AccountCreditAdmission) runRecovery(ctx context.Context) {
	if a == nil || a.Client == nil {
		return
	}
	if _, ok := a.Client.journal.(automaticRecoveryJournal); !ok {
		return
	}
	interval := a.recoveryInterval
	if interval <= 0 {
		interval = defaultRecoveryInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.recoverSettlements(ctx)
		}
	}
}

func (a *AccountCreditAdmission) recoverSettlements(ctx context.Context) {
	err := a.Client.recoverSavedSettlements(ctx)
	if err != nil && a.Logger != nil && ctx.Err() == nil {
		// Recovery errors indicate pending owner work. Avoid logging receipt
		// contents or the bearer from the live request.
		a.Logger.Printf("duplex: authenticated settlement recovery is incomplete")
	}
}

func (c *AccountCreditClient) recoverSavedSettlements(ctx context.Context) error {
	journal, ok := c.journal.(automaticRecoveryJournal)
	if !ok {
		return nil
	}
	if _, ok := humanBearer(ctx); !ok {
		return ErrHumanBearerRequired
	}
	owner, err := verifiedHumanOwnerKey(ctx)
	if err != nil {
		return err
	}
	if _, busy := c.recovering.LoadOrStore(owner, struct{}{}); busy {
		return nil
	}
	defer c.recovering.Delete(owner)

	pass, cancel := context.WithTimeout(ctx, recoveryPassTimeout)
	defer cancel()
	operations, err := journal.pendingSettlements(pass, owner, recoveryPassSize)
	if err != nil {
		return err
	}
	var failures []error
	for _, operation := range operations {
		// Rotate attempted records behind untouched records so one permanent
		// refusal cannot keep later work out of a bounded batch.
		pending, err := journal.noteSettlementRecoveryAttempt(pass, operation)
		if err == nil && pending {
			err = c.reconcileOperation(pass, journal, operation)
		}
		if err != nil {
			failures = append(failures, err)
		}
		if pass.Err() != nil {
			break
		}
	}
	return errors.Join(failures...)
}
