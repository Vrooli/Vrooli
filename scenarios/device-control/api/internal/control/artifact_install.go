package control

import (
	"context"
	"fmt"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (s *Service) installVerifiedAndroidArtifact(ctx context.Context, deviceID string, lease Session, adapter strategy.Strategy, step Step) (*execution.ArtifactInstallProof, error) {
	artifactRef, _ := step.Arguments["artifact_ref"].(string)
	packageName, _ := step.Arguments["package"].(string)
	versionName, _ := step.Arguments["version_name"].(string)
	proof := &execution.ArtifactInstallProof{ImmutableRef: artifactRef, PackageName: packageName, Outcome: ptrOperationOutcome(execution.NewOperationOutcome("install-artifact"))}
	if adapter.ID() != "android-adb" {
		return proof, fmt.Errorf("verified Android artifact install requires the android-adb strategy")
	}
	s.mu.Lock()
	resolver := s.androidArtifactResolver
	s.mu.Unlock()
	if resolver == nil {
		return proof, fmt.Errorf("verified Android artifact producer is unavailable")
	}
	staged, err := resolver.Resolve(ctx, artifactRef, packageName, versionName)
	if err != nil {
		return proof, err
	}
	defer staged.Close()
	if !androidartifact.ValidSigningCertificateSHA256(staged.SigningCertificateSHA256) {
		return proof, fmt.Errorf("verified Android artifact has no valid signing certificate digest")
	}
	proof.ArtifactChecksum = staged.Descriptor.Checksum
	proof.APKChecksum = staged.Descriptor.APKChecksum
	proof.SigningCertificateSHA256 = staged.SigningCertificateSHA256
	proof.PackageName = staged.Descriptor.PackageName
	proof.VersionName = staged.Descriptor.VersionName
	proof.VersionCode = staged.Descriptor.VersionCode
	if err := ctx.Err(); err != nil {
		return proof, err
	}
	if _, err := s.sessionForLease(ctx, deviceID, lease.LeaseToken); err != nil {
		return proof, fmt.Errorf("device lease is no longer valid after artifact resolution: %w", err)
	}
	actuator, ok := adapter.(strategy.InputActuator)
	if !ok {
		return proof, &strategy.UnsupportedCapabilityError{Capability: strategy.CapAppLifecycle, Operation: "install-artifact"}
	}
	lifecycle, ok := adapter.(strategy.AppLifecycle)
	if !ok {
		return proof, &strategy.UnsupportedCapabilityError{Capability: strategy.CapAppLifecycle, Operation: "package-signing-state"}
	}
	preflight, err := lifecycle.AppLifecycle(ctx, strategy.AppLifecycleRequest{Operation: "package-signing-state", Package: staged.Descriptor.PackageName})
	if err != nil {
		return proof, fmt.Errorf("pre-install package signer readback failed closed: %w", err)
	}
	if preflight.Status != strategy.StatusAvailable || preflight.Package != staged.Descriptor.PackageName {
		return proof, fmt.Errorf("pre-install package signer readback did not verify %s", staged.Descriptor.PackageName)
	}
	if preflight.Installed && (preflight.SigningCertificateSHA256 == "" || preflight.SigningCertificateSHA256 != staged.SigningCertificateSHA256) {
		proof.InstalledSigningCertificateSHA256 = preflight.SigningCertificateSHA256
		return proof, fmt.Errorf("installed package signer does not match artifact signer; refusing update")
	}
	installErr := actuator.Actuate(ctx, strategy.Actuation{Action: "install", Package: staged.Descriptor.PackageName, Value: staged.Path})
	if installErr != nil {
		proof.Outcome.DispatchStatus = "adapter_error"
	} else {
		proof.Outcome.DispatchStatus = "acknowledged"
	}
	if installErr != nil {
		// Install is effectful and must stay one-shot. A transport error can be
		// returned after Android applied the package, so capture typed state and
		// signer readback for the operator without promoting the failed command
		// to accepted or verified success.
		state, readErr := lifecycle.AppLifecycle(ctx, strategy.AppLifecycleRequest{Operation: "package-state", Package: staged.Descriptor.PackageName})
		if readErr != nil {
			proof.PostErrorReadbackStatus = "unavailable"
			proof.Outcome.ObservationStatus = "unavailable"
			proof.Outcome.ObservationSource = "AppLifecycle.package-state"
			proof.Outcome.PostconditionStatus = "unavailable"
			return proof, fmt.Errorf("install failed: %w; post-error package-state readback failed: %v", installErr, readErr)
		}
		proof.Installed = state.Status == strategy.StatusAvailable && state.Installed && state.Package == staged.Descriptor.PackageName
		proof.InstalledVersion = strings.TrimSpace(state.Version)
		proof.Outcome.ObservationSource = "AppLifecycle.package-state"
		proof.Outcome.ObservedState = state.Package + "@" + strings.TrimSpace(state.Version)
		proof.Outcome.ObservationStatus = "mismatching"
		proof.Outcome.PostconditionStatus = "failed"
		proof.InstalledVersionCode = state.VersionCode
		if !proof.Installed || state.VersionCode <= 0 || state.VersionCode != staged.Descriptor.VersionCode || proof.InstalledVersion == "" || proof.InstalledVersion != staged.Descriptor.VersionName {
			proof.PostErrorReadbackStatus = "mismatch"
			return proof, fmt.Errorf("install failed: %w; post-error package-state does not match artifact %s version %s (code %d)", installErr, staged.Descriptor.PackageName, staged.Descriptor.VersionName, staged.Descriptor.VersionCode)
		}
		proof.Outcome.ObservationStatus = "matching"
		signerState, signerErr := lifecycle.AppLifecycle(ctx, strategy.AppLifecycleRequest{Operation: "package-signing-state", Package: staged.Descriptor.PackageName})
		if signerErr != nil {
			proof.PostErrorReadbackStatus = "unavailable"
			proof.Outcome.PostconditionStatus = "unavailable"
			return proof, fmt.Errorf("install failed: %w; post-error package matches, but signer readback failed: %v", installErr, signerErr)
		}
		proof.InstalledSigningCertificateSHA256 = signerState.SigningCertificateSHA256
		if signerState.Status != strategy.StatusAvailable || !signerState.Installed || signerState.Package != staged.Descriptor.PackageName || signerState.SigningCertificateSHA256 == "" || signerState.SigningCertificateSHA256 != staged.SigningCertificateSHA256 {
			proof.PostErrorReadbackStatus = "mismatch"
			proof.Outcome.PostconditionStatus = "failed"
			return proof, fmt.Errorf("install failed: %w; post-error package matches, but signer readback does not match the artifact", installErr)
		}
		proof.PostErrorReadbackStatus = "matching"
		proof.Outcome.ObservationStatus = "matching"
		proof.Outcome.PostconditionStatus = "verified"
		return proof, fmt.Errorf("install failed: %w; post-error package and signer match the artifact, but adapter acceptance is unknown and the install was not replayed", installErr)
	}
	proof.InstallAccepted = true
	state, err := lifecycle.AppLifecycle(ctx, strategy.AppLifecycleRequest{Operation: "package-state", Package: staged.Descriptor.PackageName})
	if err != nil {
		proof.Outcome.ObservationSource = "AppLifecycle.package-state"
		proof.Outcome.ObservationStatus = "unavailable"
		proof.Outcome.PostconditionStatus = "unavailable"
		return proof, fmt.Errorf("verify installed Android package: %w", err)
	}
	proof.Installed = state.Status == strategy.StatusAvailable && state.Installed && state.Package == staged.Descriptor.PackageName
	proof.InstalledVersion = strings.TrimSpace(state.Version)
	proof.Outcome.ObservationSource = "AppLifecycle.package-state"
	proof.Outcome.ObservedState = state.Package + "@" + strings.TrimSpace(state.Version)
	proof.Outcome.ObservationStatus = "mismatching"
	proof.Outcome.PostconditionStatus = "failed"
	if !proof.Installed {
		return proof, fmt.Errorf("post-install package-state did not verify %s as installed", staged.Descriptor.PackageName)
	}
	proof.Outcome.ObservationStatus = "matching"
	proof.InstalledVersionCode = state.VersionCode
	if state.VersionCode <= 0 || state.VersionCode != staged.Descriptor.VersionCode {
		return proof, fmt.Errorf("installed package version code %d does not match artifact version code %d", state.VersionCode, staged.Descriptor.VersionCode)
	}
	if proof.InstalledVersion == "" || proof.InstalledVersion != staged.Descriptor.VersionName {
		return proof, fmt.Errorf("installed package version %q does not match artifact version %q", proof.InstalledVersion, staged.Descriptor.VersionName)
	}
	proof.Outcome.ObservationStatus = "matching"
	signerState, err := lifecycle.AppLifecycle(ctx, strategy.AppLifecycleRequest{Operation: "package-signing-state", Package: staged.Descriptor.PackageName})
	if err != nil {
		proof.Outcome.PostconditionStatus = "unavailable"
		return proof, fmt.Errorf("post-install package signer readback failed: %w", err)
	}
	proof.InstalledSigningCertificateSHA256 = signerState.SigningCertificateSHA256
	if signerState.Status != strategy.StatusAvailable || !signerState.Installed || signerState.Package != staged.Descriptor.PackageName || signerState.SigningCertificateSHA256 == "" || signerState.SigningCertificateSHA256 != staged.SigningCertificateSHA256 {
		proof.Outcome.PostconditionStatus = "failed"
		return proof, fmt.Errorf("post-install package signer does not match verified artifact signer")
	}
	proof.PostInstallVerified = true
	proof.Outcome.PostconditionStatus = "verified"
	return proof, nil
}
