package hostreboot

import (
	"context"
	"errors"
	"fmt"
)

// An owner maintains a durable admission gate for its workload.
type ownerParticipant interface {
	check(context.Context) error
	prepare(context.Context, Intent) (Receipt, error)
	verify(context.Context, Intent, Receipt) error
	release(context.Context, Intent, *Receipt) error
}

type namedOwner struct {
	name string
	ownerParticipant
}

// owners orders preparation from outer actuators to workload executors, and
// reopens in reverse. A failed release never prevents unrelated owners from
// reopening. Each owner releases only the exact operation.
type owners []namedOwner

func (o owners) Check(ctx context.Context) error {
	var errs []error
	for _, owner := range o {
		if err := owner.check(ctx); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", owner.name, err))
		}
	}
	return errors.Join(errs...)
}

func (o owners) Prepare(ctx context.Context, intent Intent, record func(Receipt) error) error {
	if err := o.Check(ctx); err != nil {
		return err
	}
	for _, owner := range o {
		if err := ctx.Err(); err != nil {
			return err
		}
		receipt, err := owner.prepare(ctx, intent)
		if err != nil {
			return fmt.Errorf("%s prepare: %w", owner.name, err)
		}
		receipt.Owner = owner.name
		if err := record(receipt); err != nil {
			return fmt.Errorf("%s record checkpoint: %w", owner.name, err)
		}
	}
	return nil
}

func (o owners) Verify(ctx context.Context, intent Intent, receipts []Receipt) error {
	if len(receipts) != len(o) {
		return errors.New("host reboot checkpoint does not cover every owner")
	}
	for i, owner := range o {
		receipt := receipts[i]
		if receipt.Owner != owner.name {
			return fmt.Errorf("host reboot checkpoint identity changed for %s", owner.name)
		}
		if err := owner.verify(ctx, intent, receipt); err != nil {
			return fmt.Errorf("%s verify: %w", owner.name, err)
		}
	}
	return nil
}

func (o owners) Release(ctx context.Context, intent Intent, _ string, receipts []Receipt) error {
	var errs []error
	for i := len(o) - 1; i >= 0; i-- {
		owner := o[i]
		var checkpoint *Receipt
		for _, receipt := range receipts {
			if receipt.Owner == owner.name {
				checkpoint = &receipt
				break
			}
		}
		if err := owner.release(ctx, intent, checkpoint); err != nil {
			errs = append(errs, fmt.Errorf("%s release: %w", owner.name, err))
		}
	}
	return errors.Join(errs...)
}
