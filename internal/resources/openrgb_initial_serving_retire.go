package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/lightingruntime"
	"github.com/vrooli/vrooli/internal/tuning"
)

func retireOpenRGBInitialWith(ctx context.Context, store *openRGBInitialStore, a openRGBInitialAttempt, o openRGBInitialCleanupOwner) error {
	// Revoke before observing absence or stopping: late native delivery must not
	// acquire exec permission after an ambiguous dispatch acknowledgement.
	f, err := o.revoke(ctx, a.fence())
	if err != nil {
		return err
	}
	ref, err := o.lookup(ctx, a.Intent)
	if o.retireBoot != nil {
		var current *platform.ServiceRef
		if err == nil {
			current = &ref
		} else if !errors.Is(err, platform.ErrOperationOutcomeLost) {
			return err
		}
		handled, e := o.retireBoot(ctx, f, current)
		if e != nil {
			return e
		}
		if handled {
			if a.State == openRGBInitialStopped {
				return nil
			}
			_, e = store.change(ctx, a, func(a *openRGBInitialAttempt) error {
				now := time.Now().UTC()
				a.State = openRGBInitialStopped
				a.StoppedAt = &now
				return nil
			})
			return e
		}
	}
	if err != nil {
		if a.QuiescentAt != nil && a.NativeRef != nil {
			released, e := o.released(ctx, *a.NativeRef)
			if e != nil {
				return e
			}
			if !released {
				return errors.New("initial native release remains unresolved")
			}
		} else {
			absent, e := o.absent(ctx, a.Intent)
			if e != nil || !absent {
				return errors.Join(err, e)
			}
		}
	} else {
		if f.Claim != nil && !ref.Equal(*f.Claim) || a.NativeRef != nil && !ref.Equal(*a.NativeRef) {
			return errors.New("initial OpenRGB cleanup found a different native invocation")
		}
		if a.QuiescentAt == nil {
			receipt, e := o.stop(ctx, ref)
			if e != nil {
				return e
			}
			if !receipt.NativeQuiescent {
				return errors.New("initial OpenRGB native stop remains unresolved")
			}
			// Persist exact quiescence before releasing native metadata. A lost
			// release reply can then be resolved against this retained identity.
			a, e = store.change(ctx, a, func(a *openRGBInitialAttempt) error {
				now := time.Now().UTC()
				a.State = openRGBInitialQuiescent
				a.StoppedAt = nil
				a.QuiescentAt = &now
				a.NativeRef = &ref
				return nil
			})
			if e != nil {
				return e
			}
		}
		released, e := o.released(ctx, ref)
		if e != nil {
			return e
		}
		if !released {
			if e = o.release(ctx, ref); e != nil {
				return e
			}
		}
	}
	if a.State == openRGBInitialStopped {
		return nil
	}
	_, err = store.change(ctx, a, func(a *openRGBInitialAttempt) error {
		now := time.Now().UTC()
		a.State = openRGBInitialStopped
		a.StoppedAt = &now
		return nil
	})
	return err
}

func (a *OpenRGBHeadless) ensureOpenRGBInitial(ctx context.Context, launch openRGBHeadlessLaunch, supervisor *ManagedServiceSupervisor) (backend lightingruntime.Backend, outcome error) {
	store, err := newOpenRGBInitialStore()
	if err != nil {
		return lightingruntime.Backend{}, err
	}
	var attempt openRGBInitialAttempt
	// Every uncertain exit retains admission and fences/drains the exact native
	// identity. Re-entering Ensure never repeats a prior submission.
	defer func() {
		if outcome == nil || attempt.ID == "" {
			return
		}
		latest, e := store.read(attempt.ID)
		if e != nil {
			outcome = errors.Join(outcome, e)
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		retireErr := retireOpenRGBInitial(cleanup, store, latest)
		if retireErr == nil {
			published, e := supervisor.readState()
			if e == nil && published.InitialLaunch != nil && published.InitialLaunch.AttemptID == latest.ID {
				retireErr = supervisor.stopManagedInitialServing(cleanup, published)
			}
		}
		outcome = errors.Join(outcome, retireErr)
	}()
	id, err := store.current()
	if err == nil {
		attempt, err = store.read(id)
		if err != nil {
			return lightingruntime.Backend{}, err
		}
		if attempt.State != openRGBInitialStopped {
			if attempt.State == openRGBInitialPrepared || attempt.State == openRGBInitialQuiescent {
				return lightingruntime.Backend{}, errors.New("initial OpenRGB pending attempt requires cleanup before retry")
			}
			if attempt.Contract.Artifact != launch.policy.Artifact || attempt.Policy.ID != launch.policy.PolicyID {
				return lightingruntime.Backend{}, errors.New("pending OpenRGB launch differs from selected artifact or policy")
			}
			return a.waitOpenRGBInitial(ctx, launch, supervisor, store, attempt)
		}
	} else if !os.IsNotExist(err) {
		return lightingruntime.Backend{}, err
	}
	if err := ensureManagedServicePortsAvailable(launch.manifest); err != nil {
		return lightingruntime.Backend{}, err
	}
	attempt, err = a.controller.prepareOpenRGBInitialAttempt(ctx, launch)
	if err != nil {
		return lightingruntime.Backend{}, err
	}
	fences, err := newManagedInitialExecStore(attempt.ID)
	if err != nil {
		return lightingruntime.Backend{}, err
	}
	if _, err := fences.Prepare(ctx, attempt.fence()); err != nil {
		return lightingruntime.Backend{}, err
	}
	if err := store.prepare(ctx, attempt); err != nil {
		return lightingruntime.Backend{}, err
	}
	attempt, err = store.submit(ctx, attempt)
	if err != nil {
		return lightingruntime.Backend{}, err
	}
	if attempt.Runtime.NativeAccount != "" {
		server, e := a.controller.startOpenRGBNativeInitialAdmission(ctx, attempt, fences)
		if e != nil {
			return lightingruntime.Backend{}, e
		}
		defer func() { outcome = errors.Join(outcome, server.Close()) }()
	}
	if _, err := platform.StartOwnedService(ctx, attempt.Intent, attempt.wrapperSpec()); err != nil {
		return lightingruntime.Backend{}, fmt.Errorf("initial OpenRGB dispatch requires reconciliation: %w", err)
	}
	return a.waitOpenRGBInitial(ctx, launch, supervisor, store, attempt)
}

func (a *OpenRGBHeadless) waitOpenRGBInitial(ctx context.Context, launch openRGBHeadlessLaunch, supervisor *ManagedServiceSupervisor, store *openRGBInitialStore, attempt openRGBInitialAttempt) (lightingruntime.Backend, error) {
	seconds := managedServiceStartTimeoutSeconds(a.controller, launch.manifest)
	if seconds <= 0 {
		seconds = 60
	}
	ctx, cancel := context.WithTimeout(ctx, tuning.ManagedServiceConfiguredTimeout(time.Duration(seconds)*time.Second))
	defer cancel()
	for {
		state, err := a.controller.observeOpenRGBInitialProcess(ctx, attempt)
		if err == nil {
			err = probeOpenRGBHeadlessSDK(ctx, launch.ready)
		}
		if err == nil {
			repeated, e := a.controller.observeOpenRGBInitialProcess(ctx, attempt)
			if e != nil {
				return lightingruntime.Backend{}, e
			}
			if !sameOpenRGBInitialState(state, repeated) {
				return lightingruntime.Backend{}, errors.New("initial OpenRGB changed during SDK readiness")
			}
			current, e := supervisor.readState()
			if e != nil && !os.IsNotExist(e) {
				return lightingruntime.Backend{}, e
			}
			if e == nil && current.StoppedAt == nil && !sameOpenRGBInitialState(current, state) {
				return lightingruntime.Backend{}, errors.New("refuse to replace a different canonical OpenRGB owner")
			}
			data, e := json.Marshal(state)
			if e != nil {
				return lightingruntime.Backend{}, e
			}
			if e = writeResourceOwnedFileDurable(supervisor.statePath, data, 0o600); e != nil {
				return lightingruntime.Backend{}, fmt.Errorf("initial OpenRGB publication needs reconciliation: %w", e)
			}
			if attempt.State != openRGBInitialServing {
				if _, e = store.change(ctx, attempt, func(a *openRGBInitialAttempt) error { a.State = openRGBInitialServing; return nil }); e != nil {
					return lightingruntime.Backend{}, e
				}
			}
			policy := launch.policy
			policy.Artifact.Path = state.ArtifactPath
			policy.PID = state.PID
			policy.Incarnation = state.Incarnation
			if a.verify == nil {
				return lightingruntime.Backend{}, ErrOpenRGBDevicePolicyUnavailable
			}
			if e = a.verify(ctx, policy); e != nil {
				return lightingruntime.Backend{}, e
			}
			return lightingruntime.Backend{Endpoint: launch.endpoint, Incarnation: state.Incarnation}, nil
		}
		if !errors.Is(err, errOpenRGBNotReady) {
			return lightingruntime.Backend{}, err
		}
		select {
		case <-ctx.Done():
			return lightingruntime.Backend{}, errors.Join(err, ctx.Err())
		case <-time.After(tuning.LifecyclePollInterval()):
		}
	}
}
