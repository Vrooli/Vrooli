// Package adoptionfirsttouchgrant exposes one exact Compute Manager first-touch
// service-principal grant through the independent-human Onboarding workflow.
// Scenario Authenticator remains responsible for configuration and credential
// issuance; this provider only previews, applies, and reads back that owner's
// declared plan.
package adoptionfirsttouchgrant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/serviceprincipal"
	"github.com/vrooli/vrooli/internal/operatorcapability"
)

const (
	CapabilityID  = "compute-manager-adoption-first-touch-grant"
	PrincipalName = "compute-manager-adoption-first-touch"
	Resource      = "compute-manager-adoption-first-touch"
	Audience      = "scenario-authenticator:compute-manager-adoption-first-touch"
	Scope         = "compute-manager:adopt"
)

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type commandRunner func(context.Context, string, ...string) ([]byte, error)

type renderedPlan struct {
	Result      []string `json:"result"`
	Changes     []string `json:"changes"`
	NextCommand []string `json:"next_command"`
}

type Provider struct {
	root string
	run  commandRunner
	now  func() time.Time
}

func New(root string) *Provider {
	return NewWithRunner(root, runCommand)
}

func NewWithRunner(root string, runner func(context.Context, string, ...string) ([]byte, error)) *Provider {
	if runner == nil {
		runner = runCommand
	}
	return &Provider{root: strings.TrimSpace(root), run: runner, now: time.Now}
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	executable, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("%s CLI is not installed", name)
	}
	return exec.CommandContext(ctx, executable, args...).Output()
}

func (p *Provider) Descriptor() operatorcapability.Descriptor {
	plan, err := p.readPlan(context.Background())
	if err != nil {
		return p.descriptorFor(renderedPlan{})
	}
	return p.descriptorFor(plan)
}

func (p *Provider) descriptorFor(plan renderedPlan) operatorcapability.Descriptor {
	digest := planDigest(plan)
	description := "Review one exact Compute Manager first-touch principal before approval. Scenario Authenticator rechecks the plan immediately before updating its profile and issuing the dedicated credential. Existing credentials are never rotated."
	if len(plan.Changes) > 0 {
		description += " Current dry-run: " + strings.Join(withoutFingerprint(plan.Changes), "; ")
	}
	return operatorcapability.Descriptor{
		Version: operatorcapability.ContractVersion, ID: CapabilityID, Owner: "scenario-authenticator",
		Title:       "Authorize Compute Manager adopted-VPS first touch",
		Description: description,
		Scope:       "One first-touch service principal for Compute Manager adopted VPS records",
		Purpose:     "issue the exact credential used to send one transient SSH password to Compute Manager's Bridge first-touch route",
		Sensitivity: operatorcapability.SensitivityOperator, Disposition: operatorcapability.DispositionRequired,
		Provenance:  operatorcapability.PermissionProvenance{Requester: "Compute Manager", Scope: "compute-manager:adopt only", GrantSource: "independent verified human approval in Vrooli Onboarding", RevocationLimit: "Scenario Authenticator owns grant revocation; this flow does not rotate an existing credential"},
		Lifecycle:   operatorcapability.Lifecycle{Preview: true, Apply: true, Verify: true, Recovery: "refresh the owner read-back; preview again if the declared plan changed"},
		Risk:        "Applying can update one Scenario Authenticator principal profile and issue its missing credential into Credential Authority. It grants no other scope.",
		Inputs:      []operatorcapability.InputDescriptor{{ID: "plan_digest", Kind: operatorcapability.KindPath, Label: "Reviewed plan fingerprint", Description: "Pins this exact one-principal plan. A stale digest is refused before any write.", Required: true, Default: digest, Validation: "64-character lowercase SHA-256 plan fingerprint", Constraints: operatorcapability.Constraints{MinLength: 64, MaxLength: 64}}},
		Policy:      operatorcapability.Policy{RequiresConfirmation: true, Idempotent: true, Retryable: true, Remediation: "Refresh the owner plan and review the exact grant again if anything changed."},
		Evidence:    operatorcapability.EvidenceContract{Kinds: []string{"service-principal-grant"}, Stages: []operatorcapability.VerificationStage{operatorcapability.VerificationAuthorization}, RequiredFields: []string{"artifact_identity", "status", "coverage", "observed_at", "verified"}, SecretFree: true, Freshness: "read the one-principal configuration and credential state after apply"},
		Remediation: "Use the independently verified-human Onboarding capability card to review and approve this exact grant. No standalone operator command is required.",
	}
}

func (p *Provider) Discover(ctx context.Context) (operatorcapability.Status, error) {
	status := operatorcapability.Status{UpdatedAt: p.now().UTC()}
	plan, err := p.readPlan(ctx)
	if err != nil {
		status.Descriptor = p.descriptorFor(renderedPlan{})
		status.State = operatorcapability.StateDegraded
		status.Remediation = "Scenario Authenticator's first-touch plan is unavailable; refresh after the owner service is available."
		return status, nil
	}
	status.Descriptor = p.descriptorFor(plan)
	if len(plan.NextCommand) == 0 {
		status.State = operatorcapability.StateReady
		status.Remediation = "The exact first-touch principal is configured and its credential is present in Credential Authority."
	} else {
		status.State = operatorcapability.StateNeedsInput
		status.Remediation = "Review the one principal, exact audience and scope, credential identity, and owner effects before approval."
	}
	return status, nil
}

func (p *Provider) Preview(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Preview, error) {
	plan, err := p.readPlan(ctx)
	if err != nil {
		return operatorcapability.Preview{}, err
	}
	if len(plan.NextCommand) == 0 {
		return operatorcapability.Preview{CapabilityID: CapabilityID, PlanID: planDigest(plan), State: operatorcapability.StateReadyToPreview, Mutations: []operatorcapability.Mutation{{ID: "already-configured", Summary: "No change: the declared first-touch principal is configured and issued", Reversible: true}}}, nil
	}
	if err := matchingDigest(inputs, plan); err != nil {
		return operatorcapability.Preview{}, err
	}
	mutations := make([]operatorcapability.Mutation, 0, len(plan.Changes))
	for i, line := range withoutFingerprint(plan.Changes) {
		mutations = append(mutations, operatorcapability.Mutation{ID: fmt.Sprintf("first-touch-principal-%d", i+1), Summary: line})
	}
	return operatorcapability.Preview{CapabilityID: CapabilityID, PlanID: planDigest(plan), State: operatorcapability.StateReadyToPreview, Mutations: mutations, Remediation: "Scenario Authenticator rechecks this exact digest before any profile update or credential issuance."}, nil
}

func (p *Provider) Apply(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Result, error) {
	plan, err := p.readPlan(ctx)
	if err != nil {
		return retryable(err), nil
	}
	if len(plan.NextCommand) == 0 {
		return p.ready("already_configured"), nil
	}
	if matchingDigest(inputs, plan) != nil {
		return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateNeedsInput, Outcome: "review_stale", ErrorCode: "review_stale", Retryable: true, Remediation: "The exact first-touch plan changed after review; refresh and approve the new preview."}, nil
	}
	digest, _ := inputs.Text("plan_digest")
	args := p.syncArgs()
	args = append(args, "--apply", "--expected-plan-digest", digest)
	if _, err := p.run(ctx, "scenario-authenticator", args...); err != nil {
		return retryable(errors.New("Scenario Authenticator did not complete the reviewed first-touch grant; refresh status before any retry")), nil
	}
	verified, err := p.readPlan(ctx)
	if err != nil {
		return retryable(errors.New("grant apply ran but the exact owner read-back is unavailable; refresh status before any retry")), nil
	}
	if len(verified.NextCommand) != 0 {
		return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateDegraded, Outcome: "readback_incomplete", ErrorCode: "readback_incomplete", Remediation: "Scenario Authenticator still reports this principal or credential as pending; refresh its read-back."}, nil
	}
	return p.ready("grant_issued_and_read_back"), nil
}

func (p *Provider) Verify(ctx context.Context, _ operatorcapability.VerificationRequest) ([]operatorcapability.EvidenceReference, error) {
	plan, err := p.readPlan(ctx)
	if err != nil {
		return nil, &operatorcapability.VerificationError{Code: "owner_readback_unavailable", Retryable: true, NextAction: "Refresh after Scenario Authenticator is available."}
	}
	if len(plan.NextCommand) != 0 {
		return nil, &operatorcapability.VerificationError{Code: "grant_pending", Retryable: true, NextAction: "Review and approve the exact grant plan in Onboarding."}
	}
	return p.evidence(), nil
}

func (p *Provider) ready(outcome string) operatorcapability.Result {
	now := p.now().UTC()
	return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateReady, Outcome: outcome, Evidence: p.evidence(), CompletedAt: now}
}

func (p *Provider) evidence() []operatorcapability.EvidenceReference {
	return []operatorcapability.EvidenceReference{{SchemaVersion: operatorcapability.EvidenceSchemaVersion, CapabilityID: CapabilityID, Stage: operatorcapability.VerificationAuthorization, Kind: "service-principal-grant", ArtifactIdentity: serviceprincipal.CredentialIdentity(PrincipalName, Resource), Operation: "reviewed-one-principal-readback", Status: "issued", Coverage: []string{"principal:" + PrincipalName, "resource:" + Resource, "audience:" + Audience, "scope:" + Scope, "credential_state:issued"}, ObservedAt: p.now().UTC(), EffectClass: operatorcapability.EvidenceEffectReadOnly, Verified: true}}
}

func (p *Provider) readPlan(ctx context.Context) (renderedPlan, error) {
	output, err := p.run(ctx, "scenario-authenticator", p.syncArgsWithJSON()...)
	if err != nil {
		return renderedPlan{}, err
	}
	var plan renderedPlan
	if err := json.Unmarshal(output, &plan); err != nil {
		return renderedPlan{}, fmt.Errorf("decode Scenario Authenticator plan: %w", err)
	}
	if _, ok := planFingerprint(plan); !ok {
		return renderedPlan{}, errors.New("Scenario Authenticator did not return the reviewed plan fingerprint")
	}
	return plan, nil
}

func (p *Provider) syncArgs() []string {
	return []string{"service-principals", "sync", "--root", p.root, "--only", PrincipalName}
}
func (p *Provider) syncArgsWithJSON() []string { return append(p.syncArgs(), "--json") }

func matchingDigest(inputs operatorcapability.InputSet, plan renderedPlan) error {
	want, ok := inputs.Text("plan_digest")
	if !ok || !digestPattern.MatchString(strings.TrimSpace(want)) || strings.TrimSpace(want) != planDigest(plan) {
		return errors.New("reviewed first-touch plan fingerprint is missing or stale")
	}
	return nil
}

func planFingerprint(plan renderedPlan) (string, bool) {
	for _, line := range plan.Changes {
		if digest, ok := strings.CutPrefix(strings.TrimSpace(line), "review fingerprint: "); ok && digestPattern.MatchString(digest) {
			return digest, true
		}
	}
	return "", false
}

func planDigest(plan renderedPlan) string { digest, _ := planFingerprint(plan); return digest }
func withoutFingerprint(lines []string) []string {
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "review fingerprint: ") {
			result = append(result, strings.TrimSpace(line))
		}
	}
	return result
}
func retryable(err error) operatorcapability.Result {
	_ = err // owner stdout/stderr must not enter operator-facing errors
	return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: "owner_unavailable", Retryable: true, ErrorCode: "owner_unavailable", Remediation: "Scenario Authenticator did not confirm the exact grant operation; refresh its read-back before retrying."}
}

var _ operatorcapability.Provider = (*Provider)(nil)
