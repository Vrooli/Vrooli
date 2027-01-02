package agentaccess

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

// Catalog entries describe candidates, not a live grant or proof of installation.
type availableExtension struct {
	Scenario string `json:"scenario"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
}

func availableExtensions(backend string, profile sessionpermission.Profile) []availableExtension {
	if backend != string(sessionpermission.BackendManaged) || !profile.ExtensionInstall || !profile.ExtensionAccess {
		return nil
	}
	var result []availableExtension
	for _, ext := range browserextension.InHouseExtensions {
		permissions, ok := profile.ExtensionPermissions[ext.ID]
		if ext.BuildID == "" || !ok {
			continue
		}
		compatible := true
		for _, set := range [][]string{ext.Permissions, ext.HostPermissions} {
			for _, permission := range set {
				if !containsString(permissions, permission) {
					compatible = false
				}
			}
		}
		if compatible {
			result = append(result, availableExtension{ext.Scenario, ext.ID, ext.Name, ext.Version})
		}
	}
	return result
}

// Resolve at the browser owner. The normal verifier still fetches the exact
// digest and the session rechecks permission before the browser is touched.
func (r *installExtensionRequest) resolveRelease() error {
	if r.Scenario == "" {
		return nil
	}
	if r.ArtifactRef != "" || r.ExpectedDigest != "" {
		return errors.New("scenario and explicit build are mutually exclusive")
	}
	for _, ext := range browserextension.InHouseExtensions {
		if ext.Scenario != r.Scenario || ext.BuildID == "" {
			continue
		}
		if r.ExtensionID != "" && r.ExtensionID != ext.ID {
			return errors.New("extension ID differs from catalog release")
		}
		r.ExtensionID, r.ArtifactRef, r.ExpectedDigest = ext.ID, ext.BuildID, ext.ArtifactSHA256
		return nil
	}
	return errors.New("no pinned extension release for that scenario")
}

// The live URL is required for authorization, so provision after navigation,
// while the lease is still private. Optional releases cannot block ordinary
// browsing when their artifact owner is unavailable.
func (b *Broker) provisionExtensions(ctx context.Context, e *entry) map[string]string {
	p := e.profile
	if p.ProfileMode != "fresh" || !p.Control || p.Effect == sessionpermission.EffectObserve || p.Approval != sessionpermission.ApprovalNone || containsString(p.RequireApprovalFor, "control") {
		return nil
	}
	var status map[string]string
	for _, candidate := range availableExtensions(e.backend, p) {
		if status == nil {
			status = make(map[string]string)
		}
		req := installExtensionRequest{Scenario: candidate.Scenario, ExtensionID: candidate.ID}
		if err := req.resolveRelease(); err != nil {
			status[candidate.ID] = "release_unavailable"
			continue
		}
		if _, err := b.installVerifiedExtension(ctx, e, e.sessionID, req.ExtensionID, req.ArtifactRef, req.ExpectedDigest); err != nil {
			status[candidate.ID] = "install_unconfirmed"
			continue
		}
		status[candidate.ID] = "installed"
	}
	return status
}

// ProvisionWorkspace installs pinned releases under the private target lease.
// Agent sessions instead require the live run grant and per-action checks.
func (c *ManagedExtensionController) ProvisionWorkspace(ctx context.Context, target *session.Session, install func(context.Context, []byte) (*http.Response, error)) error {
	verifier, err := NewScenarioToExtensionArtifactVerifier(c.artifactURL, c.client)
	if err != nil {
		return err
	}
	owner, lease := target.OwnerIdentity()
	binding := ExtensionSessionBinding{SessionID: target.ID(), OwnerID: owner, LeaseID: lease, Backend: string(sessionpermission.BackendManaged)}
	approved := browserextension.InHouseExtensionPermissions()
	var failures []error
	for _, release := range browserextension.InHouseExtensions {
		if release.BuildID == "" {
			continue
		}
		artifact, err := verifier.VerifyBrowserExtensionArtifact(ctx, release.BuildID, release.ArtifactSHA256)
		if err == nil {
			err = verifyExtensionArtifactPermissions(approved, artifact, release.ID, release.BuildID, release.ArtifactSHA256)
		}
		if err == nil && artifact.Version != release.Version {
			err = errors.New("release version mismatch")
		}
		if err == nil {
			_, err = c.applyArtifact(ctx, binding, artifact, "install", install)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", release.Scenario, err))
			continue
		}
		target.RecordExtensionState(artifact.ExtensionID, artifact.Digest, artifact.Version, true)
	}
	return errors.Join(failures...)
}
