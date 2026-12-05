// Package serviceprincipalgrant exposes the Compute Manager Notification Hub
// identities through the normal setup capability and Onboarding preview flow.
// Scenario Authenticator remains the owner of profile synchronization and
// credential issuance; this package only invokes that owner's existing CLI.
package serviceprincipalgrant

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

const CapabilityID = "compute-manager-notification-hub-principals"

var reviewedPrincipals = []principal{
	{name: "compute-manager-event-publisher", resource: "vrooli-events", audience: "scenario-authenticator:vrooli-events", scope: "vrooli-events:publish"},
	{name: "compute-manager-ask-reader", resource: "notification-hub-ask-reader", audience: "scenario-authenticator:notification-hub-ask-reader", scope: "notification-hub:ask-read"},
}

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type principal struct {
	name, resource, audience, scope string
}

type commandRunner func(context.Context, string, ...string) ([]byte, error)

type renderedPlan struct {
	Result      []string `json:"result"`
	Changes     []string `json:"changes"`
	NextCommand []string `json:"next_command"`
}

type Provider struct {
	root    string
	run     commandRunner
	now     func() time.Time
	seed    renderedPlan
	seedErr error
}

func New(root string) *Provider {
	p := &Provider{root: strings.TrimSpace(root), run: runCommand, now: time.Now}
	p.seed, p.seedErr = p.readPlan(context.Background())
	return p
}

// NewWithRunner is the deterministic owner seam used by focused contract tests.
func NewWithRunner(root string, runner func(context.Context, string, ...string) ([]byte, error)) *Provider {
	p := &Provider{root: strings.TrimSpace(root), run: runner, now: time.Now}
	p.seed, p.seedErr = p.readPlan(context.Background())
	return p
}

func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	executable, err := exec.LookPath(name)
	if err != nil {
		return nil, fmt.Errorf("%s CLI is not installed", name)
	}
	return exec.CommandContext(ctx, executable, args...).Output()
}

func (p *Provider) Descriptor() operatorcapability.Descriptor {
	return p.descriptorFor(p.seed)
}

func (p *Provider) descriptorFor(plan renderedPlan) operatorcapability.Descriptor {
	digest := planDigest(plan)
	description := "Review the exact principal, audience, scope, credential identity, and authenticator effects in Preview before approval. Only the two Compute Manager Notification Hub principals are in scope; existing credentials are never rotated."
	if len(plan.Changes) > 0 {
		description += " Current dry-run: " + strings.Join(withoutFingerprint(plan.Changes), "; ")
	}
	return operatorcapability.Descriptor{
		Version: operatorcapability.ContractVersion, ID: CapabilityID, Owner: "scenario-authenticator",
		Scope:       "Compute Manager Notification Hub service identities",
		Purpose:     "issue the two declared Compute Manager service credentials so Event Bus Ask publication and signed-resolution read-back can operate",
		Sensitivity: operatorcapability.SensitivityOperator, Disposition: operatorcapability.DispositionRequired,
		Provenance: operatorcapability.PermissionProvenance{
			Requester: "Compute Manager", Scope: "only the declared Event Bus publisher and Notification Hub Ask reader",
			GrantSource:     "independent human review of the exact Onboarding preview",
			RevocationLimit: "Scenario Authenticator owns credential issuance and revocation; this operation never rotates an existing credential",
		},
		Lifecycle:   operatorcapability.Lifecycle{Preview: true, Apply: true, Verify: true, Recovery: "refresh the preview if the declarations or credential state changed"},
		Title:       "Authorize Compute Manager phone decisions",
		Description: description,
		Risk:        "Grants only the listed machine scopes. Applying can update Scenario Authenticator's two settings, restart it once if they differ, and issue missing credentials into Credential Authority.",
		Inputs: []operatorcapability.InputDescriptor{{
			ID: "plan_digest", Kind: operatorcapability.KindPath, Label: "Reviewed plan fingerprint",
			Description: "Pins the exact dry-run state shown here. Leave the generated value unchanged; a stale review is refused before any write.",
			Required:    true, Default: digest, Validation: "64-character lowercase SHA-256 plan fingerprint",
			Constraints: operatorcapability.Constraints{MinLength: 64, MaxLength: 64},
		}},
		Policy:      operatorcapability.Policy{RequiresConfirmation: true, Idempotent: true, Retryable: true, Remediation: "Refresh the preview and review the exact grant again if the plan changed."},
		Evidence:    operatorcapability.EvidenceContract{Kinds: []string{"service-principal-grant"}, Stages: []operatorcapability.VerificationStage{operatorcapability.VerificationAuthorization}, RequiredFields: []string{"artifact_identity", "status", "coverage", "observed_at", "verified"}, SecretFree: true, Freshness: "read back the selected principal configuration and credential presence after every apply"},
		Remediation: "Use the Vrooli Onboarding capability card to review and approve the exact plan. No standalone operator command is required.",
	}
}

func (p *Provider) Discover(ctx context.Context) (operatorcapability.Status, error) {
	status := operatorcapability.Status{Descriptor: p.Descriptor(), UpdatedAt: p.now().UTC()}
	plan, err := p.readPlan(ctx)
	if err != nil {
		status.State = operatorcapability.StateDegraded
		status.Remediation = "Scenario Authenticator plan could not be read; start or repair the owner service and refresh Onboarding."
		return status, nil
	}
	status.Descriptor = p.descriptorFor(plan)
	if len(plan.NextCommand) == 0 {
		status.State = operatorcapability.StateReady
		status.Remediation = "Both declared Compute Manager principals are configured and their credentials are present in Credential Authority."
		return status, nil
	}
	status.State = operatorcapability.StateNeedsInput
	status.Remediation = "Review the exact principal, audience, scopes, credential identities, and restart effect in Preview before approving."
	return status, nil
}

func (p *Provider) Preview(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Preview, error) {
	plan, err := p.readPlan(ctx)
	if err != nil {
		return operatorcapability.Preview{}, err
	}
	if len(plan.NextCommand) == 0 {
		return operatorcapability.Preview{CapabilityID: CapabilityID, PlanID: planDigest(plan), State: operatorcapability.StateReadyToPreview, Mutations: []operatorcapability.Mutation{{ID: "already-configured", Summary: "No change: both selected principals are already configured and issued", Reversible: true}}}, nil
	}
	if err := requireMatchingDigest(inputs, plan); err != nil {
		return operatorcapability.Preview{}, err
	}
	changes := mutationLines(plan.Changes)
	mutations := make([]operatorcapability.Mutation, 0, len(changes))
	for index, change := range changes {
		mutations = append(mutations, operatorcapability.Mutation{ID: fmt.Sprintf("principal-change-%d", index+1), Summary: change})
	}
	return operatorcapability.Preview{CapabilityID: CapabilityID, PlanID: planDigest(plan), State: operatorcapability.StateReadyToPreview, Mutations: mutations, Remediation: "Approval is bound to this exact SHA-256 plan. Scenario Authenticator rechecks the digest immediately before changing configuration or issuing credentials."}, nil
}

func (p *Provider) Apply(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Result, error) {
	current, err := p.readPlan(ctx)
	if err != nil {
		return retryable(err), nil
	}
	if len(current.NextCommand) == 0 {
		return p.readyResult("already_configured"), nil
	}
	if err := requireMatchingDigest(inputs, current); err != nil {
		return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateNeedsInput, Outcome: "review_stale", ErrorCode: "review_stale", Retryable: true, Remediation: "The principal plan or credential state changed; refresh Preview and review it again."}, nil
	}
	digest, _ := inputs.Text("plan_digest")
	args := p.syncArgs()
	args = append(args, "--apply", "--expected-plan-digest", digest)
	if _, err := p.run(ctx, "scenario-authenticator", args...); err != nil {
		return retryable(errors.New("Scenario Authenticator did not complete the reviewed principal plan; refresh status before retrying")), nil
	}
	verified, err := p.readPlan(ctx)
	if err != nil {
		return retryable(errors.New("principal plan applied but the owner read-back is unavailable; refresh status before retrying")), nil
	}
	if len(verified.NextCommand) != 0 {
		return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateDegraded, Outcome: "readback_incomplete", ErrorCode: "readback_incomplete", Remediation: "Scenario Authenticator still reports a pending principal change; refresh status and inspect the owner result."}, nil
	}
	return p.readyResult("grants_issued_and_read_back"), nil
}

func (p *Provider) readyResult(outcome string) operatorcapability.Result {
	now := p.now().UTC()
	evidence := make([]operatorcapability.EvidenceReference, 0, len(reviewedPrincipals))
	for _, item := range reviewedPrincipals {
		evidence = append(evidence, operatorcapability.EvidenceReference{
			SchemaVersion: operatorcapability.EvidenceSchemaVersion, CapabilityID: CapabilityID,
			Stage: operatorcapability.VerificationAuthorization, Kind: "service-principal-grant",
			ArtifactIdentity: serviceprincipal.CredentialIdentity(item.name, item.resource),
			Operation:        "reviewed-principal-readback", Status: "issued",
			Coverage:   []string{"principal:" + item.name, "resource:" + item.resource, "audience:" + item.audience, "scope:" + item.scope, "credential_state:issued"},
			ObservedAt: now, EffectClass: operatorcapability.EvidenceEffectReadOnly, Verified: true,
		})
	}
	return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateReady, Outcome: outcome, Evidence: evidence, CompletedAt: now}
}

func retryable(err error) operatorcapability.Result {
	return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: "owner_unavailable", Retryable: true, ErrorCode: "owner_unavailable", Remediation: err.Error()}
}

func (p *Provider) readPlan(ctx context.Context) (renderedPlan, error) {
	args := p.syncArgs()
	args = append(args, "--json")
	output, err := p.run(ctx, "scenario-authenticator", args...)
	if err != nil {
		return renderedPlan{}, err
	}
	var plan renderedPlan
	if err := json.Unmarshal(output, &plan); err != nil {
		return renderedPlan{}, fmt.Errorf("decode Scenario Authenticator metadata report: %w", err)
	}
	if _, ok := extractDigest(plan.Changes); !ok {
		return renderedPlan{}, errors.New("Scenario Authenticator did not return a reviewed plan fingerprint")
	}
	return plan, nil
}

func (p *Provider) syncArgs() []string {
	args := []string{"service-principals", "sync", "--root", p.root}
	for _, item := range reviewedPrincipals {
		args = append(args, "--only", item.name)
	}
	return args
}

func requireMatchingDigest(inputs operatorcapability.InputSet, plan renderedPlan) error {
	want, ok := inputs.Text("plan_digest")
	if !ok || !digestPattern.MatchString(strings.TrimSpace(want)) {
		return errors.New("reviewed service-principal plan fingerprint is required")
	}
	if strings.TrimSpace(want) != planDigest(plan) {
		return errors.New("service-principal plan changed after review; refresh the preview")
	}
	return nil
}

func planDigest(plan renderedPlan) string {
	value, _ := extractDigest(plan.Changes)
	return value
}

func extractDigest(changes []string) (string, bool) {
	for _, change := range changes {
		if value, ok := strings.CutPrefix(strings.TrimSpace(change), "review fingerprint: "); ok && digestPattern.MatchString(value) {
			return value, true
		}
	}
	return "", false
}

func withoutFingerprint(changes []string) []string {
	result := make([]string, 0, len(changes))
	for _, change := range changes {
		if !strings.HasPrefix(strings.TrimSpace(change), "review fingerprint: ") {
			result = append(result, change)
		}
	}
	return result
}

func mutationLines(changes []string) []string {
	result := make([]string, 0, len(changes))
	for _, change := range withoutFingerprint(changes) {
		if strings.HasPrefix(strings.TrimSpace(change), "configuration already matches ") {
			continue
		}
		result = append(result, change)
	}
	return result
}

var _ operatorcapability.Provider = (*Provider)(nil)
