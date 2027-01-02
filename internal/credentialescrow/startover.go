package credentialescrow

import (
	"context"
	"errors"
	"fmt"

	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/securestore"
)

// StartOverCapabilityID owns the question about keys that nothing opens here.
const StartOverCapabilityID = "credential-store-start-over"

// startOver is replaced in tests.
var startOver = securestore.StartOver

// startOverProvider asks one yes, and only where the saved keys are out of
// reach: brought back from a backup of another computer, or locked with a key
// that is gone. No passphrase helps there.
type startOverProvider struct{ parent *Provider }

const outOfReachWords = "This computer can't open its saved keys: they were locked with something only the computer they come from has. If this is that computer, restart it first. Otherwise say yes, then type them in again or bring them back from a recovery file. The locked ones are kept."

// StoreQuestions is what a person is asked about a store that doesn't open by
// itself: its passphrase, or a yes to start over where no passphrase helps.
func StoreQuestions(outOfReach bool) ([]operatorcapability.Request, error) {
	if outOfReach {
		return startOverProvider{}.Descriptor().OperatorInputs()
	}
	return (&storeProvider{}).Descriptor().OperatorInputs()
}

// ForgetStoreQuestions takes them back, when the store opens or another one is
// to be asked.
func ForgetStoreQuestions() error {
	return errors.Join(
		operatorcapability.RemoveCapability(StoreCapabilityID),
		operatorcapability.RemoveCapability(StartOverCapabilityID),
	)
}

func (p startOverProvider) Descriptor() operatorcapability.Descriptor {
	return operatorcapability.Descriptor{
		Version: operatorcapability.ContractVersion, ID: StartOverCapabilityID, Owner: Owner,
		Scope: "host credential store", Purpose: "let a person type keys in again where the saved ones can't be opened",
		Sensitivity: operatorcapability.SensitivitySecret, Disposition: operatorcapability.DispositionConfigurable,
		Provenance:  operatorcapability.PermissionProvenance{Requester: "onboarding operator", Scope: "this host credential store", GrantSource: "explicit confirmation", RevocationLimit: "the locked store is kept and can be put back by hand"},
		Lifecycle:   operatorcapability.Lifecycle{Preview: true, Apply: true, Verify: true, Revoke: true, Recover: true, Recovery: "the locked store is kept in the backups folder"},
		Title:       "Start with no saved keys",
		Description: "The saved keys were locked on another computer and can't be opened here.",
		Risk:        "Apps that need a key wait until it is typed in again.",
		Inputs: []operatorcapability.InputDescriptor{
			{ID: "confirm", Kind: operatorcapability.KindConfirmation, Label: "Start with no saved keys", Description: outOfReachWords, Required: true},
		},
		Policy:      operatorcapability.Policy{RequiresConfirmation: true, Idempotent: true, Retryable: true, Remediation: "Say yes to type the keys in again."},
		Evidence:    operatorcapability.EvidenceContract{Kinds: []string{"credential-store-access"}, Stages: []operatorcapability.VerificationStage{operatorcapability.VerificationStorage}, RequiredFields: []string{"artifact_identity", "target_id", "operation", "status", "stage", "observed_at", "expires_at", "verified"}, SecretFree: true, Freshness: "credential-store availability must be current"},
		Remediation: "The locked keys are kept.",
	}
}

func (p startOverProvider) Discover(context.Context) (operatorcapability.Status, error) {
	status := operatorcapability.Status{Descriptor: p.Descriptor(), State: operatorcapability.StateReady, UpdatedAt: p.parent.now().UTC()}
	description, err := p.parent.describeStore()
	if err != nil {
		status.State = operatorcapability.StateDegraded
		status.Remediation = fmt.Sprintf("credential store diagnosis is unavailable: %v", err)
		return status, nil
	}
	if description.OutOfReach {
		status.State = operatorcapability.StateNeedsInput
		status.MissingInputs = []string{"confirm"}
		status.Remediation = outOfReachWords
	}
	return status, nil
}

func (p startOverProvider) Preview(context.Context, operatorcapability.InputSet) (operatorcapability.Preview, error) {
	return operatorcapability.Preview{
		CapabilityID: StartOverCapabilityID, PlanID: StartOverCapabilityID, State: operatorcapability.StateReadyToPreview,
		Mutations:   []operatorcapability.Mutation{{ID: "credential-store-start-over", Summary: "keep the locked keys aside and start with none", Reversible: true}},
		Remediation: "Say yes to type the keys in again.",
	}, nil
}

func (p startOverProvider) Apply(context.Context, operatorcapability.InputSet) (operatorcapability.Result, error) {
	kept, err := startOver()
	if err != nil {
		return operatorcapability.Result{CapabilityID: StartOverCapabilityID, State: operatorcapability.StateRetryableFailure, Outcome: "start_over_failed", Retryable: true, ErrorCode: "start_over_failed", Remediation: err.Error()}, nil
	}
	return operatorcapability.Result{
		CapabilityID: StartOverCapabilityID, State: operatorcapability.StateReady, Outcome: "started_over", Remediation: "The locked keys are kept in " + kept + ".",
		Evidence: []operatorcapability.EvidenceReference{{Stage: operatorcapability.VerificationStorage, Kind: "credential-store-access", ArtifactIdentity: "encrypted-credential-store", ObservedAt: p.parent.now().UTC(), Verified: true}},
	}, nil
}

// Verify is the store's own check: what counts is that it opens now.
func (p startOverProvider) Verify(ctx context.Context, request operatorcapability.VerificationRequest) ([]operatorcapability.EvidenceReference, error) {
	return (&storeProvider{parent: p.parent}).Verify(ctx, request)
}
