package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"scenario-to-cloud/computemanager"
	"scenario-to-cloud/domain"
	"scenario-to-cloud/identity"
	"scenario-to-cloud/manifest"
	"scenario-to-cloud/release"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func TestFirstReleaseBindsOnlyTheApprovedManagerTarget(t *testing.T) {
	body, err := os.ReadFile("../../web-console/api/staging_profile.json")
	if err != nil {
		t.Fatal(err)
	}
	var profile struct {
		Manifest json.RawMessage `json:"cloud_manifest_template"`
	}
	if err = json.Unmarshal(body, &profile); err != nil {
		t.Fatal(err)
	}
	raw := profile.Manifest
	var source domain.CloudManifest
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	// DM adds only the acquired instance ID to the Web Console template.
	var submitted map[string]any
	if err = json.Unmarshal(raw, &submitted); err != nil {
		t.Fatal(err)
	}
	submitted["target"].(map[string]any)["vps"].(map[string]any)["compute_manager_instance_id"] = "fixture-server"
	approved, issues, err := manifest.ValidateRaw(submitted)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.HasBlockingIssues(issues) {
		t.Fatalf("server-bound manifest invalid: %v", issues)
	}
	if approved.Edge.ManagedDNSProfile != "cloudflare-default" || approved.Edge.DNSPolicy != domain.DNSPolicyWarn || approved.Edge.Domain != "staging.vrooli.com" {
		t.Fatalf("staging DNS not ready for first deployment %+v", approved.Edge)
	}
	ref := computemanager.InstanceReference{
		ManagerInstanceID: "fixture-server", BridgeMachineID: "machine-1", Provider: "hetzner", Address: "192.0.2.17",
		State: instancev1.InstanceState_INSTANCE_STATE_RUNNING,
	}
	s := Server{computeManager: firstReleaseBridge{fixedComputeManagerRefs{ref: ref}}}
	target, err := s.resolveComputeManagerManifestTarget(context.Background(), approved)
	if err != nil || target.Transport != identity.TransportBridge || approved.Target.VPS.Host != ref.Address || target.EnrollmentGeneration != 2 {
		t.Fatalf("staging bridge = %+v %v", target, err)
	}
	source.Dependencies.ClosureDigest = "1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef"
	source, _ = manifest.ValidateAndNormalize(source)
	digest, err := release.ConfigurationDigest(source)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(source)
	got, err := firstReleaseManifest(approved, string(encoded), digest)
	if err != nil || got.Target.VPS.ComputeManagerInstanceID != "fixture-server" || got.Dependencies.ClosureDigest != source.Dependencies.ClosureDigest {
		t.Fatalf("candidate: %v %+v", err, got)
	}
	source.Target.VPS.ComputeManagerInstanceID = "another-server"
	encoded, _ = json.Marshal(source)
	if _, err = firstReleaseManifest(approved, string(encoded), digest); err == nil {
		t.Fatal("target change accepted")
	}
	source.Target.VPS.ComputeManagerInstanceID = ""
	source.Edge.Domain = "different.invalid"
	encoded, _ = json.Marshal(source)
	if _, err = firstReleaseManifest(approved, string(encoded), digest); err == nil {
		t.Fatal("domain change accepted")
	}
}

type firstReleaseBridge struct{ fixedComputeManagerRefs }

func (f firstReleaseBridge) VerifiedBridgeTarget(_ context.Context, ref computemanager.InstanceReference) (identity.TargetRef, error) {
	target, err := ref.TargetRef()
	target.NodeID = "node"
	target.EnrollmentGeneration = 2
	return target, err
}
