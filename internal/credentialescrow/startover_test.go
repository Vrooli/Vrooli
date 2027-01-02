package credentialescrow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/securestore"
)

func providersWith(t *testing.T, status securestore.StoreStatus) *operatorcapability.Registry {
	t.Helper()
	parent := NewProvider(t.TempDir(), t.TempDir())
	parent.describeStore = func() (securestore.StoreStatus, error) { return status, nil }
	registry, err := operatorcapability.NewRegistry(newStoreProvider(parent), startOverProvider{parent: parent})
	if err != nil {
		t.Fatal(err)
	}
	return registry
}

// One question at a time, and the one that can be answered.
func TestWhatIsAskedAboutTheSavedKeys(t *testing.T) {
	for name, tc := range map[string]struct {
		status securestore.StoreStatus
		want   map[string]string
	}{
		"open":         {securestore.StoreStatus{Initialized: true, Unlocked: true}, map[string]string{}},
		"a passphrase": {securestore.StoreStatus{Initialized: true}, map[string]string{StoreCapabilityID: "passphrase"}},
		"out of reach": {securestore.StoreStatus{Initialized: true, OutOfReach: true}, map[string]string{StartOverCapabilityID: "confirm"}},
	} {
		statuses, err := providersWith(t, tc.status).Discover(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		asked := map[string]string{}
		for _, status := range statuses {
			for _, input := range status.MissingInputs {
				asked[status.Descriptor.ID] += input
			}
		}
		if len(asked) != len(tc.want) {
			t.Errorf("%s: asked %v, want %v", name, asked, tc.want)
		}
		for id, input := range tc.want {
			if asked[id] != input {
				t.Errorf("%s: asked %v, want %v", name, asked, tc.want)
			}
		}
	}
}

func TestStartingOverNeedsAYes(t *testing.T) {
	calls, previous := 0, startOver
	startOver = func() (string, error) { calls++; return "/kept", nil }
	t.Cleanup(func() { startOver = previous })
	registry := providersWith(t, securestore.StoreStatus{Initialized: true, OutOfReach: true})
	for _, yes := range []bool{false, true} {
		result, err := registry.Apply(context.Background(), operatorcapability.ActionRequest{
			CapabilityID: StartOverCapabilityID, TargetID: "local", IdempotencyKey: "one", Confirm: yes,
			Inputs: map[string]json.RawMessage{"confirm": json.RawMessage(map[bool]string{true: "true", false: "false"}[yes])},
		})
		if err != nil {
			t.Fatal(err)
		}
		if done := result.State == operatorcapability.StateReady; done != yes || (calls == 1) != yes {
			t.Errorf("yes=%v: result %+v, started over %d times", yes, result, calls)
		}
	}
}

func TestAWrongPassphraseIsAskedAgain(t *testing.T) {
	previous := unlockStore
	t.Cleanup(func() { unlockStore = previous })
	for failure, want := range map[error]operatorcapability.State{
		fmt.Errorf("unlock: %w", securestore.ErrWrongPassphrase): operatorcapability.StateNeedsInput,
		securestore.ErrUnavailable:                               operatorcapability.StateRetryableFailure,
	} {
		unlockStore = func(string) (securestore.StoreStatus, error) { return securestore.StoreStatus{}, failure }
		result, err := providersWith(t, securestore.StoreStatus{Initialized: true}).Apply(context.Background(), operatorcapability.ActionRequest{
			CapabilityID: StoreCapabilityID, IdempotencyKey: "one", TargetID: "local", Inputs: map[string]json.RawMessage{"passphrase": json.RawMessage(`"words"`)},
		})
		if err != nil || result.State != want || (want == operatorcapability.StateNeedsInput) != (result.ErrorCode == "wrong_passphrase") {
			t.Errorf("%v: %+v, %v", failure, result, err)
		}
	}
}

func TestTheRightPassphraseSaysWhetherItLasts(t *testing.T) {
	previousUnlock, previousKeep, previousOwn := unlockStore, keepOpen, hasOwnKey
	t.Cleanup(func() { unlockStore, keepOpen, hasOwnKey = previousUnlock, previousKeep, previousOwn })
	unlockStore = func(string) (securestore.StoreStatus, error) { return securestore.StoreStatus{}, nil }
	const disk = "whole disk"
	for name, tc := range map[string]struct {
		kept  securestore.Kept
		own   bool
		err   error
		state operatorcapability.State
		says  string
	}{
		"own key":            {kept: securestore.KeptByThisComputer, own: true, state: operatorcapability.StateReady, says: "passphrase-only"},
		"a TPM":              {kept: securestore.KeptByThisComputer, state: operatorcapability.StateReady, says: "also after a restart"},
		"until a restart":    {kept: securestore.KeptUntilRestart, state: operatorcapability.StateReady, says: "asks for your passphrase again"},
		"forgotten at once":  {kept: securestore.KeptForThisProgram, state: operatorcapability.StateRetryableFailure, says: "still can't use them"},
		"can't be kept open": {err: securestore.ErrUnavailable, state: operatorcapability.StateRetryableFailure, says: "still can't use them"},
	} {
		t.Run(name, func(t *testing.T) {
			keepOpen = func(string) (securestore.Kept, error) { return tc.kept, tc.err }
			hasOwnKey = func() (bool, error) { return tc.own, nil }
			result, err := providersWith(t, securestore.StoreStatus{Initialized: true}).Apply(context.Background(), operatorcapability.ActionRequest{
				CapabilityID: StoreCapabilityID, IdempotencyKey: "one", TargetID: "local", Inputs: map[string]json.RawMessage{"passphrase": json.RawMessage(`"words"`)},
			})
			if err != nil || result.State != tc.state || !strings.Contains(result.Remediation, tc.says) || strings.Contains(result.Remediation, disk) != tc.own {
				t.Errorf("result = %+v, %v", result, err)
			}
		})
	}
}
