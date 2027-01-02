package resources

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/network"
)

func managedUpdatePortUnbound(port int) error {
	inspection := network.InspectPortListeners(port)
	if !inspection.Inspection.Available || len(inspection.Listeners) != 0 {
		return fmt.Errorf("canonical service port is occupied or ownership inspection is unavailable")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("canonical service port cannot be bound: %w", err)
	}
	return listener.Close()
}

func cleanupManagedUpdateRole(ctx context.Context, u ManagedServiceUpdate, p ManagedUpdateProcess) error {
	if p.Intent == nil {
		return nil
	}
	i := *p.Intent
	fences, err := newManagedUpdateExecStore(u.Resource, u.ID, i.InstanceID)
	if err != nil {
		return err
	}
	f, err := fences.Revoke(ctx, managedUpdateExecFence{SchemaVersion: managedUpdateExecFenceSchemaVersion, Resource: u.Resource, OperationID: u.ID, Intent: i, State: managedUpdateExecFencePrepared})
	if err != nil {
		return err
	}
	known := p.NativeRef
	if known == nil {
		known = f.Claim
	}
	current, lookupErr := platform.LookupOwnedService(ctx, i.NativeIntent)
	if u.Resource == openRGBResourceName {
		var observed *platform.ServiceRef
		if lookupErr == nil {
			observed = &current
		} else if !errors.Is(lookupErr, platform.ErrOperationOutcomeLost) {
			return lookupErr
		}
		handled, e := retireOpenRGBNativeBoot(ctx, fences, f, observed)
		if e != nil {
			return e
		}
		if handled {
			return fences.recordNativeRetired(ctx, f)
		}
	}
	if lookupErr == nil {
		if known != nil && known.NativeInvocationID != current.NativeInvocationID {
			return fmt.Errorf("%w: cleanup native invocation changed", ErrManagedUpdateConflict)
		}
		if known != nil {
			current = *known
		}
		receipt, err := platform.StopOwnedService(ctx, current)
		if err != nil {
			return err
		}
		if !receipt.NativeQuiescent {
			return fmt.Errorf("role native tree is not quiescent")
		}
		if err := platform.ReleaseOwnedService(ctx, current); err != nil {
			return err
		}
	} else {
		if !errors.Is(lookupErr, platform.ErrOperationOutcomeLost) {
			return lookupErr
		}
		absent, err := platform.OwnedServiceIntentAbsent(ctx, i.NativeIntent)
		if err != nil {
			return err
		}
		if !absent {
			return fmt.Errorf("role native unit absence is unconfirmed")
		}
		if known != nil {
			released, err := managedUpdateNativeReleased(ctx, *known, p.State)
			if err != nil {
				return err
			}
			if !released {
				return fmt.Errorf("role process absence is unconfirmed")
			}
		}
	}
	if u.Resource == openRGBResourceName {
		return fences.recordNativeRetired(ctx, f)
	}
	return nil
}
