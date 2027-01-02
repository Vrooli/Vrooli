package serviceprincipalgrant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorcapability"
)

const fixtureDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const secondFixtureDigest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func TestPreviewShowsOwnerDiffAndBindsTheReviewFingerprint(t *testing.T) {
	plan := pendingFixture(fixtureDigest)
	provider := NewWithRunner("/repo", func(context.Context, string, ...string) ([]byte, error) {
		return encodeFixture(t, plan), nil
	})
	descriptor := provider.Descriptor()
	if err := descriptor.Validate(); err != nil {
		t.Fatalf("descriptor.Validate: %v", err)
	}
	inputs, err := descriptor.ValidateInputs(map[string]json.RawMessage{"plan_digest": json.RawMessage(`"` + fixtureDigest + `"`)})
	if err != nil {
		t.Fatalf("ValidateInputs: %v", err)
	}
	defer inputs.Clear()
	preview, err := provider.Preview(context.Background(), inputs)
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if preview.PlanID != fixtureDigest || len(preview.Mutations) != 4 {
		t.Fatalf("preview = %+v", preview)
	}
	var summaries []string
	for _, mutation := range preview.Mutations {
		summaries = append(summaries, mutation.Summary)
	}
	joined := strings.Join(summaries, "\n")
	for _, want := range []string{"compute-manager-event-publisher", "scenario-authenticator:vrooli-events", "vrooli-events:publish", "compute-manager-ask-reader", "scenario-authenticator:notification-hub-ask-reader", "notification-hub:ask-read"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("exact owner diff missing %q in %s", want, joined)
		}
	}
	if strings.Contains(joined, fixtureDigest) {
		t.Fatalf("fingerprint leaked into mutation summary: %s", joined)
	}
}

func TestApplyRefusesStaleReviewBeforeCallingOwnerApply(t *testing.T) {
	var calls [][]string
	provider := NewWithRunner("/repo", func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string(nil), args...))
		return encodeFixture(t, pendingFixture(secondFixtureDigest)), nil
	})
	input := mustInputs(t, provider, fixtureDigest)
	defer input.Clear()
	result, err := provider.Apply(context.Background(), input)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.Outcome != "review_stale" || len(calls) != 2 {
		t.Fatalf("result=%+v calls=%v", result, calls)
	}
	for _, args := range calls {
		if containsArg(args, "--apply") {
			t.Fatalf("stale review reached owner apply: %v", args)
		}
	}
}

func TestApplyUsesOwnerScopedDigestAndReadsBackBothCredentials(t *testing.T) {
	var calls [][]string
	provider := NewWithRunner("/repo", func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string(nil), args...))
		if containsArg(args, "--apply") {
			return []byte(`{"result":["fixture applied"]}`), nil
		}
		if len(calls) == 1 || len(calls) == 2 {
			return encodeFixture(t, pendingFixture(fixtureDigest)), nil
		}
		return encodeFixture(t, renderedPlan{Changes: []string{
			"configuration already matches the selected declarations; scenario-authenticator is not restarted",
			"review fingerprint: " + secondFixtureDigest,
			"credential compute-manager-event-publisher: issued",
			"credential compute-manager-ask-reader: issued",
		}}), nil
	})
	input := mustInputs(t, provider, fixtureDigest)
	defer input.Clear()
	result, err := provider.Apply(context.Background(), input)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if result.State != operatorcapability.StateReady || result.Outcome != "grants_issued_and_read_back" || len(result.Evidence) != 2 {
		t.Fatalf("result = %+v", result)
	}
	applyArgs := calls[2]
	if !containsArg(applyArgs, "--apply") || !containsArg(applyArgs, "--expected-plan-digest") || !containsArg(applyArgs, fixtureDigest) {
		t.Fatalf("owner apply did not carry reviewed digest: %v", applyArgs)
	}
	if containsArg(applyArgs, "--rotate") || len(calls) != 4 {
		t.Fatalf("unexpected owner effects/readback calls: %v", calls)
	}
	for _, receipt := range result.Evidence {
		if !receipt.Verified || !strings.Contains(strings.Join(receipt.Coverage, " "), "credential_state:issued") {
			t.Fatalf("credential presence lacks readback evidence: %+v", receipt)
		}
	}
}

func pendingFixture(digest string) renderedPlan {
	return renderedPlan{
		Changes: []string{
			"configuration already matches the selected declarations; scenario-authenticator is not restarted",
			"review fingerprint: " + digest,
			"principal compute-manager-event-publisher: resource vrooli-events; audience scenario-authenticator:vrooli-events; scopes [vrooli-events:publish]; issuer IDs [fixture-operator]; config unchanged; credential identity scenario-authenticator/service-principal/compute-manager-event-publisher/vrooli-events",
			"credential compute-manager-event-publisher: missing; would be issued (scenario-authenticator/service-principal/compute-manager-event-publisher/vrooli-events)",
			"principal compute-manager-ask-reader: resource notification-hub-ask-reader; audience scenario-authenticator:notification-hub-ask-reader; scopes [notification-hub:ask-read]; issuer IDs [fixture-operator]; config unchanged; credential identity scenario-authenticator/service-principal/compute-manager-ask-reader/notification-hub-ask-reader",
			"credential compute-manager-ask-reader: missing; would be issued (scenario-authenticator/service-principal/compute-manager-ask-reader/notification-hub-ask-reader)",
		},
		NextCommand: []string{"fixture-only; never executed by this test"},
	}
}

func encodeFixture(t *testing.T, plan renderedPlan) []byte {
	t.Helper()
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func mustInputs(t *testing.T, provider *Provider, digest string) operatorcapability.InputSet {
	t.Helper()
	inputs, err := provider.Descriptor().ValidateInputs(map[string]json.RawMessage{"plan_digest": json.RawMessage(`"` + digest + `"`)})
	if err != nil {
		t.Fatal(err)
	}
	return inputs
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
