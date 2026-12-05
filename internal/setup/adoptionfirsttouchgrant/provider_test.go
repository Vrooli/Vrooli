package adoptionfirsttouchgrant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorcapability"
)

func planJSON(pending bool) []byte {
	changes := []string{"review fingerprint: " + strings.Repeat("a", 64)}
	next := []string{}
	if pending {
		changes = append(changes,
			"principal compute-manager-adoption-first-touch: resource compute-manager-adoption-first-touch; audience scenario-authenticator:compute-manager-adoption-first-touch; scopes [compute-manager:adopt]; config unchanged",
			"credential compute-manager-adoption-first-touch: missing; would be issued",
		)
		next = []string{"scenario-authenticator service-principals sync --apply"}
	}
	result, _ := json.Marshal(map[string]any{"changes": changes, "next_command": next})
	return result
}

func TestDescriptorDeclaresOnlyExactAdoptionFirstTouchGrant(t *testing.T) {
	calls := 0
	provider := NewWithRunner("/repo", func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls++
		if name != "scenario-authenticator" || strings.Join(args, " ") != "service-principals sync --root /repo --only compute-manager-adoption-first-touch --json" {
			t.Fatalf("owner read call = %q %v", name, args)
		}
		return planJSON(true), nil
	})
	descriptor := provider.Descriptor()
	if calls != 1 || descriptor.ID != CapabilityID || descriptor.Scope != "One first-touch service principal for Compute Manager adopted VPS records" {
		t.Fatalf("descriptor/calls = %+v/%d", descriptor, calls)
	}
	if len(descriptor.Inputs) != 1 || descriptor.Inputs[0].Default != strings.Repeat("a", 64) || descriptor.Policy.RequiresConfirmation != true {
		t.Fatalf("review gate = %+v", descriptor)
	}
	for _, otherScope := range []string{"notification-hub:ask-read", "vrooli-events:publish", "money-ledger:compute-invoice", "compute-manager:provision"} {
		if strings.Contains(descriptor.Description+descriptor.Scope+descriptor.Purpose, otherScope) {
			t.Fatalf("unrelated scope %q entered descriptor", otherScope)
		}
	}
}

func TestApplyRechecksDigestAndReadsBackSinglePrincipal(t *testing.T) {
	calls := make([][]string, 0, 4)
	readCount := 0
	provider := NewWithRunner("/repo", func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "scenario-authenticator" {
			t.Fatalf("unexpected owner %q", name)
		}
		calls = append(calls, append([]string(nil), args...))
		if strings.Contains(strings.Join(args, " "), " --apply ") {
			return nil, nil
		}
		readCount++
		return planJSON(readCount < 4), nil
	})
	inputs, err := provider.Descriptor().ValidateInputs(map[string]json.RawMessage{"plan_digest": json.RawMessage(`"` + strings.Repeat("a", 64) + `"`)})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := provider.Preview(context.Background(), inputs)
	if err != nil || preview.CapabilityID != CapabilityID || len(preview.Mutations) != 2 {
		t.Fatalf("preview=%+v err=%v", preview, err)
	}
	result, err := provider.Apply(context.Background(), inputs)
	if err != nil || result.State != operatorcapability.StateReady || len(result.Evidence) != 1 {
		t.Fatalf("apply=%+v err=%v", result, err)
	}
	if result.Evidence[0].Coverage[0] != "principal:"+PrincipalName || result.Evidence[0].Coverage[3] != "scope:"+Scope {
		t.Fatalf("exact scope read-back evidence=%+v", result.Evidence[0])
	}
	applyCalls := 0
	for _, args := range calls {
		if strings.Contains(strings.Join(args, " "), " --apply ") {
			applyCalls++
			joined := strings.Join(args, " ")
			if !strings.Contains(joined, "--only "+PrincipalName) || !strings.Contains(joined, "--expected-plan-digest "+strings.Repeat("a", 64)) {
				t.Fatalf("apply escaped reviewed exact scope/digest: %v", args)
			}
		}
	}
	if applyCalls != 1 {
		t.Fatalf("owner apply calls = %d; calls=%v", applyCalls, calls)
	}
}

func TestStaleDigestRefusesBeforeOwnerApply(t *testing.T) {
	applyCalls := 0
	provider := NewWithRunner("/repo", func(_ context.Context, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), " --apply ") {
			applyCalls++
		}
		return planJSON(true), nil
	})
	inputs, err := provider.Descriptor().ValidateInputs(map[string]json.RawMessage{"plan_digest": json.RawMessage(`"` + strings.Repeat("b", 64) + `"`)})
	if err != nil {
		t.Fatal(err)
	}
	result, err := provider.Apply(context.Background(), inputs)
	if err != nil || result.Outcome != "review_stale" || applyCalls != 0 {
		t.Fatalf("stale apply=%+v err=%v owner apply calls=%d", result, err, applyCalls)
	}
}

var _ operatorcapability.Provider = (*Provider)(nil)
