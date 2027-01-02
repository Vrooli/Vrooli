package moneyledgerinvoicegrant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/api-core/serviceprincipal"
	"github.com/vrooli/vrooli/internal/operatorcapability"
)

const digestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const digestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func pending(digest string) renderedPlan {
	return renderedPlan{Changes: []string{
		"configuration already matches the selected declarations; scenario-authenticator is not restarted",
		"review fingerprint: " + digest,
		"principal " + PrincipalName + ": resource " + Resource + "; audience " + Audience + "; scopes [" + Scope + "]; issuer IDs [" + IssuerID + "]; config unchanged; credential identity " + serviceprincipal.CredentialIdentity(PrincipalName, Resource),
		"credential " + PrincipalName + ": missing; would be issued (" + serviceprincipal.CredentialIdentity(PrincipalName, Resource) + ")",
		"configured outside the selected scope, left alone: other-principal",
	}, NextCommand: []string{"fixture-only command preview; never executed by this test"}}
}

func encode(t *testing.T, plan renderedPlan) []byte {
	t.Helper()
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func inputs(t *testing.T, p *Provider, digest string) operatorcapability.InputSet {
	t.Helper()
	in, err := p.Descriptor().ValidateInputs(map[string]json.RawMessage{"plan_digest": json.RawMessage(`"` + digest + `"`)})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestPreviewIsOneExactCredentialIssueBoundToOwnerFingerprint(t *testing.T) {
	plan := pending(digestA)
	p := NewWithRunner("/repo", func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name != "scenario-authenticator" || !contains(args, "--only") || !contains(args, PrincipalName) || !contains(args, "--json") {
			t.Fatalf("unexpected owner dry-run: %s %v", name, args)
		}
		return encode(t, plan), nil
	})
	d := p.Descriptor()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	preview, err := p.Preview(context.Background(), inputs(t, p, digestA))
	if err != nil {
		t.Fatal(err)
	}
	if preview.PlanID != digestA || len(preview.Mutations) != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	visible := d.Description + "\n" + d.Risk + "\n" + preview.Mutations[0].Summary
	for _, want := range []string{PrincipalName, Resource, Audience, Scope, IssuerID, serviceprincipal.CredentialIdentity(PrincipalName, Resource)} {
		if !strings.Contains(visible, want) {
			t.Fatalf("preview missing %q: %s", want, visible)
		}
	}
	if strings.Contains(preview.Mutations[0].Summary, "money-ledger:write") {
		t.Fatal("broad write scope appeared in preview")
	}
}

func TestApplyRefusesChangedFingerprintBeforeOwnerApply(t *testing.T) {
	calls := 0
	p := NewWithRunner("/repo", func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls++
		if contains(args, "--apply") {
			t.Fatalf("stale review reached credential issuer: %v", args)
		}
		return encode(t, pending(digestB)), nil
	})
	result, err := p.Apply(context.Background(), inputs(t, p, digestA))
	if err != nil {
		t.Fatal(err)
	}
	if result.Outcome != "review_stale" || calls != 2 {
		t.Fatalf("result=%+v calls=%d", result, calls)
	}
}

func TestApplyCarriesExpectedFingerprintAndReadsBackCredential(t *testing.T) {
	calls := 0
	p := NewWithRunner("/repo", func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls++
		if contains(args, "--apply") {
			if !contains(args, "--expected-plan-digest") || !contains(args, digestA) {
				t.Fatalf("apply omitted reviewed fingerprint: %v", args)
			}
			return []byte(`{"result":["fixture apply completed"]}`), nil
		}
		if calls < 4 {
			return encode(t, pending(digestA)), nil
		}
		verified := pending(digestB)
		verified.NextCommand = nil
		verified.Changes[3] = "credential " + PrincipalName + ": issued (" + serviceprincipal.CredentialIdentity(PrincipalName, Resource) + ")"
		return encode(t, verified), nil
	})
	result, err := p.Apply(context.Background(), inputs(t, p, digestA))
	if err != nil {
		t.Fatal(err)
	}
	if result.State != operatorcapability.StateReady || result.Outcome != "grant_issued_and_read_back" || len(result.Evidence) != 1 || !result.Evidence[0].Verified {
		t.Fatalf("result=%+v", result)
	}
	if calls != 4 {
		t.Fatalf("owner calls=%d, want dry-run, apply, readback sequence", calls)
	}
}

func TestPreviewRejectsAnyBroaderOrDifferentPrincipalEffect(t *testing.T) {
	plan := pending(digestA)
	plan.Changes[2] = strings.Replace(plan.Changes[2], Scope, "money-ledger:write", 1)
	p := NewWithRunner("/repo", func(context.Context, string, ...string) ([]byte, error) { return encode(t, plan), nil })
	if _, err := p.Preview(context.Background(), inputs(t, p, digestA)); err == nil {
		t.Fatal("broader principal plan was previewed")
	}
}

func TestAlreadyIssuedCredentialDoesNotProposeAnotherMutation(t *testing.T) {
	plan := pending(digestA)
	plan.NextCommand = nil
	plan.Changes[3] = "credential " + PrincipalName + ": issued (" + serviceprincipal.CredentialIdentity(PrincipalName, Resource) + ")"
	p := NewWithRunner("/repo", func(context.Context, string, ...string) ([]byte, error) { return encode(t, plan), nil })
	preview, err := p.Preview(context.Background(), operatorcapability.InputSet{})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Mutations) != 1 || preview.Mutations[0].ID != "already-configured" {
		t.Fatalf("unexpected repeat effect: %+v", preview)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
