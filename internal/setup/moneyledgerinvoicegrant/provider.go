// Package moneyledgerinvoicegrant exposes Compute Manager's narrowly scoped
// Money Ledger invoice identity through the standard Onboarding capability.
// Scenario Authenticator remains the owner of profile synchronization and
// credential issuance; the grant requires a fresh fingerprinted human preview.
package moneyledgerinvoicegrant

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
	CapabilityID  = "compute-manager-money-ledger-invoice-writer"
	PrincipalName = "compute-manager-money-ledger-invoice-writer"
	Resource      = "money-ledger"
	Audience      = "scenario-authenticator:money-ledger"
	Scope         = "money-ledger:compute-invoice"
	IssuerID      = "9022b304-9a76-4e72-829c-1f5bc101359a"
)

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

type renderedPlan struct {
	Result      []string `json:"result"`
	Changes     []string `json:"changes"`
	NextCommand []string `json:"next_command"`
}

type commandRunner func(context.Context, string, ...string) ([]byte, error)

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
	plan := p.seed
	digest := planDigest(plan)
	return operatorcapability.Descriptor{
		Version: operatorcapability.ContractVersion, ID: CapabilityID, Owner: "scenario-authenticator",
		Scope:       "Compute Manager's Money Ledger provider-invoice posting identity",
		Purpose:     "issue only the dedicated Compute Manager invoice-writer credential after independent review of its exact scope",
		Sensitivity: operatorcapability.SensitivityOperator, Disposition: operatorcapability.DispositionRequired,
		Provenance: operatorcapability.PermissionProvenance{
			Requester: "Compute Manager CD7", Scope: "Money Ledger IngestEvent for the reserved compute-manager-provider-invoices adapter and reversal of that adapter's original postings only",
			GrantSource:     "independent human review of this exact Onboarding preview",
			RevocationLimit: "Scenario Authenticator owns credential issuance and revocation; this action never rotates an existing credential",
		},
		Lifecycle:   operatorcapability.Lifecycle{Preview: true, Apply: true, Verify: true, Recovery: "refresh the preview if the declared principal or credential state changed"},
		Title:       "Authorize Compute Manager invoice reconciliation",
		Description: fmt.Sprintf("The selected plan leaves configuration unchanged and issues only the missing credential for principal %s, resource %s, audience %s, sole scope %s, issuer %s. It does not grant money-ledger:write or post an invoice.", PrincipalName, Resource, Audience, Scope, IssuerID),
		Risk:        "The narrow token can ingest only events for the reserved compute-manager-provider-invoices adapter and reverse only that adapter's original postings. No account, book, transfer, adapter registration, general ingest, or unrelated reversal authority is granted; this exact plan changes no authenticator configuration and causes no restart.",
		Inputs: []operatorcapability.InputDescriptor{{
			ID: "plan_digest", Kind: operatorcapability.KindPath, Label: "Reviewed plan fingerprint",
			Description: "Pins the exact Scenario Authenticator dry-run shown in Preview. A stale review is refused before any write.",
			Required:    true, Default: digest, Validation: "64-character lowercase SHA-256 plan fingerprint", Constraints: operatorcapability.Constraints{MinLength: 64, MaxLength: 64},
		}},
		Policy:      operatorcapability.Policy{RequiresConfirmation: true, Idempotent: true, Retryable: true, Remediation: "Refresh the preview and review the exact principal and credential effect again."},
		Evidence:    operatorcapability.EvidenceContract{Kinds: []string{"service-principal-grant"}, Stages: []operatorcapability.VerificationStage{operatorcapability.VerificationAuthorization}, RequiredFields: []string{"artifact_identity", "status", "coverage", "observed_at", "verified"}, SecretFree: true, Freshness: "read back the selected principal profile and credential presence after each apply"},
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
		status.Remediation = "The dedicated invoice-writer principal is configured and its credential is present in Credential Authority."
		return status, nil
	}
	status.State = operatorcapability.StateNeedsInput
	status.Remediation = "Review the exact invoice-writer principal, audience, single scope, issuer and credential effect in Preview before approving."
	return status, nil
}

func (p *Provider) Preview(ctx context.Context, inputs operatorcapability.InputSet) (operatorcapability.Preview, error) {
	plan, err := p.readPlan(ctx)
	if err != nil {
		return operatorcapability.Preview{}, err
	}
	if len(plan.NextCommand) == 0 {
		return operatorcapability.Preview{CapabilityID: CapabilityID, PlanID: planDigest(plan), State: operatorcapability.StateReadyToPreview, Mutations: []operatorcapability.Mutation{{ID: "already-configured", Summary: "No change: the dedicated invoice-writer principal and credential are already present", Reversible: true}}}, nil
	}
	if err := requireMatchingDigest(inputs, plan); err != nil {
		return operatorcapability.Preview{}, err
	}
	mutations := make([]operatorcapability.Mutation, 0, len(plan.Changes))
	for index, change := range mutationLines(plan.Changes) {
		mutations = append(mutations, operatorcapability.Mutation{ID: fmt.Sprintf("invoice-writer-change-%d", index+1), Summary: change})
	}
	return operatorcapability.Preview{CapabilityID: CapabilityID, PlanID: planDigest(plan), State: operatorcapability.StateReadyToPreview, Mutations: mutations, Remediation: "Approval is bound to this exact SHA-256 plan. Scenario Authenticator rechecks it before changing the selected profile or issuing the credential."}, nil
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
		return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateNeedsInput, Outcome: "review_stale", ErrorCode: "review_stale", Retryable: true, Remediation: "The invoice-writer principal or credential state changed; refresh Preview and review it again."}, nil
	}
	digest, _ := inputs.Text("plan_digest")
	args := p.syncArgs()
	args = append(args, "--apply", "--expected-plan-digest", digest)
	if _, err := p.run(ctx, "scenario-authenticator", args...); err != nil {
		return retryable(errors.New("Scenario Authenticator did not complete the reviewed invoice-writer plan; refresh status before retrying")), nil
	}
	verified, err := p.readPlan(ctx)
	if err != nil {
		return retryable(errors.New("principal plan applied but owner read-back is unavailable; refresh status before retrying")), nil
	}
	if len(verified.NextCommand) != 0 {
		return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateDegraded, Outcome: "readback_incomplete", ErrorCode: "readback_incomplete", Remediation: "Scenario Authenticator still reports a pending invoice-writer grant; refresh status and inspect the owner result."}, nil
	}
	return p.readyResult("grant_issued_and_read_back"), nil
}

func (p *Provider) Verify(ctx context.Context, request operatorcapability.VerificationRequest) ([]operatorcapability.EvidenceReference, error) {
	if err := request.Validate(); err != nil {
		return nil, err
	}
	plan, err := p.readPlan(ctx)
	if err != nil {
		return nil, err
	}
	if len(plan.NextCommand) != 0 {
		return nil, fmt.Errorf("invoice-writer credential is not present")
	}
	return p.evidence(), nil
}

func (p *Provider) descriptorFor(plan renderedPlan) operatorcapability.Descriptor {
	d := p.Descriptor()
	if digest := planDigest(plan); digest != "" && len(d.Inputs) > 0 {
		d.Inputs[0].Default = digest
	}
	return d
}
func (p *Provider) syncArgs() []string {
	return []string{"service-principals", "sync", "--root", p.root, "--only", PrincipalName}
}
func (p *Provider) readPlan(ctx context.Context) (renderedPlan, error) {
	out, err := p.run(ctx, "scenario-authenticator", append(p.syncArgs(), "--json")...)
	if err != nil {
		return renderedPlan{}, err
	}
	var plan renderedPlan
	if err := json.Unmarshal(out, &plan); err != nil {
		return renderedPlan{}, fmt.Errorf("decode Scenario Authenticator metadata report: %w", err)
	}
	if planDigest(plan) == "" {
		return renderedPlan{}, errors.New("Scenario Authenticator did not return a reviewed plan fingerprint")
	}
	if err := validatePlan(plan); err != nil {
		return renderedPlan{}, err
	}
	return plan, nil
}
func (p *Provider) evidence() []operatorcapability.EvidenceReference {
	return []operatorcapability.EvidenceReference{{SchemaVersion: operatorcapability.EvidenceSchemaVersion, CapabilityID: CapabilityID, Stage: operatorcapability.VerificationAuthorization, Kind: "service-principal-grant", ArtifactIdentity: serviceprincipal.CredentialIdentity(PrincipalName, Resource), Operation: "reviewed-principal-readback", Status: "issued", Coverage: []string{"principal:" + PrincipalName, "resource:" + Resource, "audience:" + Audience, "scope:" + Scope, "credential_state:issued"}, ObservedAt: p.now().UTC(), EffectClass: operatorcapability.EvidenceEffectReadOnly, Verified: true}}
}
func (p *Provider) readyResult(outcome string) operatorcapability.Result {
	now := p.now().UTC()
	return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateReady, Outcome: outcome, Evidence: p.evidence(), CompletedAt: now}
}
func retryable(err error) operatorcapability.Result {
	return operatorcapability.Result{CapabilityID: CapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: "owner_unavailable", Retryable: true, ErrorCode: "owner_unavailable", Remediation: err.Error()}
}
func planDigest(plan renderedPlan) string {
	for _, change := range plan.Changes {
		if value, ok := strings.CutPrefix(strings.TrimSpace(change), "review fingerprint: "); ok && digestPattern.MatchString(value) {
			return value
		}
	}
	return ""
}
func validatePlan(plan renderedPlan) error {
	principalLine := fmt.Sprintf("principal %s: resource %s; audience %s; scopes [%s]; issuer IDs [%s]; config unchanged; credential identity %s", PrincipalName, Resource, Audience, Scope, IssuerID, serviceprincipal.CredentialIdentity(PrincipalName, Resource))
	principalCount, credentialCount := 0, 0
	for _, raw := range plan.Changes {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "principal ") {
			principalCount++
			if line != principalLine {
				return fmt.Errorf("selected principal preview does not match the exact invoice-writer contract")
			}
		}
		if strings.HasPrefix(line, "credential ") {
			credentialCount++
			if line != fmt.Sprintf("credential %s: missing; would be issued (%s)", PrincipalName, serviceprincipal.CredentialIdentity(PrincipalName, Resource)) && line != fmt.Sprintf("credential %s: issued (%s)", PrincipalName, serviceprincipal.CredentialIdentity(PrincipalName, Resource)) {
				return fmt.Errorf("selected credential preview is not the exact invoice-writer credential")
			}
		}
		if strings.HasPrefix(line, "configuration ") && line != "configuration already matches the selected declarations; scenario-authenticator is not restarted" {
			return fmt.Errorf("invoice-writer preview includes an unexpected authenticator configuration change")
		}
	}
	if principalCount != 1 || credentialCount != 1 {
		return fmt.Errorf("invoice-writer preview must contain exactly one selected principal and credential")
	}
	return nil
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
func mutationLines(changes []string) []string {
	out := make([]string, 0, len(changes))
	for _, change := range changes {
		change = strings.TrimSpace(change)
		if strings.HasPrefix(change, "review fingerprint: ") || strings.HasPrefix(change, "configuration already matches ") || strings.HasPrefix(change, "configured outside the selected scope") || change == "" {
			continue
		}
		if strings.HasPrefix(change, "principal ") && strings.Contains(change, "; config unchanged;") {
			continue
		}
		out = append(out, change)
	}
	return out
}

var _ operatorcapability.Provider = (*Provider)(nil)
