package coreactivation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/vrooli/vrooli/internal/stateformat"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
)

const stateFormatLimit = 1 << 20

// RequireStateContractCompatEnv, set to a truthy value, requires the strict
// persistent-state compatibility gate. It is OFF by default: by operator policy
// an install may cross a schema or vocabulary change that lacks a version bump,
// so the contract-change gate does not get in the way. Discarding an
// authoritative store (unrecoverable data loss) still blocks in every case.
const RequireStateContractCompatEnv = "VROOLI_REQUIRE_STATE_CONTRACT_COMPAT"

func stateContractCompatRequired() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(RequireStateContractCompatEnv))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// compatibilityAllows is the one decision behind every persistent-state
// compatibility gate: an automatic rollback is always fine; a breaking change
// is fine when the operator has relaxed the gate (the default) UNLESS it would
// discard an authoritative store, which is unrecoverable data loss.
func compatibilityAllows(assessment stateformat.Assessment) bool {
	if assessment.AllowsAutomaticRollback() {
		return true
	}
	// An uncomparable manifest is never admitted, and the operator can require
	// the strict gate. Otherwise a declared contract change is allowed.
	if assessment.Verdict == stateformat.Unknown || stateContractCompatRequired() {
		return false
	}
	for _, change := range assessment.Changes {
		if change.Kind == stateformat.ChangeDiscardable {
			return false
		}
	}
	return true
}

// ProbeStateFormat reads an image's versioned compatibility manifest through
// its read-only `version --state-format` entrypoint. Unlike the per-owner
// identity manifest, this manifest states which formats an image writes and
// which it can read, so compatibility is a directional question rather than an
// equality test.
func ProbeStateFormat(ctx context.Context, image string) (stateformat.Manifest, error) {
	var manifest stateformat.Manifest
	if err := ValidateRootExecutableRole(image); err != nil {
		return manifest, err
	}
	data, err := probeNativeMetadata(ctx, image, []string{"version", "--state-format"}, stateFormatLimit)
	if err != nil {
		return manifest, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return manifest, fmt.Errorf("invalid state format response")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return manifest, fmt.Errorf("state format response has trailing data")
	}
	if err := manifest.Validate(); err != nil {
		return manifest, err
	}
	return manifest, nil
}

// probeStateFormat is the admission seam over ProbeStateFormat so the decision
// rules can be tested without building two real images.
var probeStateFormat = ProbeStateFormat

// QualifyRollbackImages decides whether the serving image can be kept as the
// rollback target for the candidate.
//
// Build and runtime-home layout metadata are still required of both images,
// because they govern more than persistent state. Persistent-state
// compatibility itself is decided by the versioned manifests when both images
// report one: the question is directional, and the older identity digest must
// not be able to override the answer. Images that predate the manifest fall
// back to the identity rule, which is the single transition that migration
// requires.
func QualifyRollbackImages(ctx context.Context, prior, candidate *cliv1.CliVersion, priorImage, candidateImage string) error {
	if err := qualifyRollbackMetadata(prior, candidate); err != nil {
		return err
	}
	priorFormat, priorErr := probeStateFormat(ctx, priorImage)
	candidateFormat, candidateErr := probeStateFormat(ctx, candidateImage)
	if priorErr != nil || candidateErr != nil {
		return qualifyRollbackIdentity(prior, candidate)
	}
	assessment := stateformat.Check(priorFormat, candidateFormat)
	if compatibilityAllows(assessment) {
		return nil
	}
	if assessment.Verdict == stateformat.Unknown {
		return fmt.Errorf("%w: %w: the manifests could not be compared: %s", ErrConflict, ErrStateContractChanged, strings.Join(formatChanges(assessment), "; "))
	}
	return fmt.Errorf("%w: %w: %s", ErrConflict, ErrStateContractChanged, strings.Join(formatChanges(assessment), "; "))
}

func formatChanges(assessment stateformat.Assessment) []string {
	if len(assessment.Changes) == 0 {
		return []string{"no compatible store set"}
	}
	changes := make([]string, 0, len(assessment.Changes))
	for _, change := range assessment.Changes {
		if change.Store == "" {
			changes = append(changes, change.Kind+": "+change.Detail)
			continue
		}
		changes = append(changes, change.Store+" ("+change.Kind+"): "+change.Detail)
	}
	return changes
}

// ExplainStateFormatChange names the stores behind a state-format refusal. It
// returns nil when either image reports no versioned manifest, leaving the
// per-owner explanation to speak for the identity fallback.
func ExplainStateFormatChange(ctx context.Context, servingImage, candidateImage string) []string {
	prior, err := ProbeStateFormat(ctx, servingImage)
	if err != nil {
		return nil
	}
	candidate, err := ProbeStateFormat(ctx, candidateImage)
	if err != nil {
		return nil
	}
	assessment := stateformat.Check(prior, candidate)
	if compatibilityAllows(assessment) {
		return nil
	}
	return formatChanges(assessment)
}
