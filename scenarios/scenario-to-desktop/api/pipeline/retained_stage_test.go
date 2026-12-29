package pipeline

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/candidateartifact"
	"scenario-to-desktop-api/deploy"
)

func stagingTestContext() context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Verified: true, Subject: releaseStagerSubject, Audience: CandidateArtifactAudience, Scopes: []string{releaseStagerScope}})
}

// This fixture exercises byte retention and handoff. Its inert marker cannot
// sign anything and is never presented to a real publisher or verifier.
func retainedTestCandidate(t *testing.T) (context.Context, *artifactcustody.Store, *PipelineConfig) {
	t.Helper()
	return retainedTestCandidateWithInputs(t, nil)
}

func retainedTestCandidateWithInputs(t *testing.T, mutateInputs func(map[string]string)) (context.Context, *artifactcustody.Store, *PipelineConfig) {
	t.Helper()
	ctx := stagingTestContext()
	custody, err := artifactcustody.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := artifactcustody.TargetIdentity{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}
	signer := "gpg:" + strings.Repeat("a", 40)
	h := strings.Repeat("c", 64)
	p := artifactcustody.PrebuildIdentity{CandidateIntentID: "synthetic-intent", Scenario: "demo", ProfileID: "profile-1", CandidateCommit: strings.Repeat("a", 40), Channel: "stable", PolicyVersion: 6, DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, SourceReleaseDigest: h, ProfileRevision: "demo-v2", ExpectedLinuxSignerRef: signer, PolicyDigest: "test", Targets: []artifactcustody.TargetIdentity{target}, SourceBuildIdentity: artifactcustody.BuildIdentity{DependencyLockDigest: "sha256:" + h, BuildInputs: map[string]string{
		"linux_signer_ref": signer, "desktop.license": "TEST", "desktop.notice_sha256": "sha256:" + h, "desktop.monetization": "null", "desktop.version": "1.2.3",
	}}}
	if mutateInputs != nil {
		mutateInputs(p.SourceBuildIdentity.BuildInputs)
	}
	source := artifactcustody.SourceProvenance{ReleaseDigest: h, SourceCommit: p.CandidateCommit, SourceSnapshot: "pinned-git-commit", BundleSHA256: h, SourceContentManifestSHA256: h}
	content := "qualified final candidate"
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(content)))
	sig := "-----BEGIN PGP SIGNATURE-----\nINERT TEST MARKER\n-----END PGP SIGNATURE-----\n"
	ref, err := custody.ImportPrebuild(ctx, p, source, target.ID, strings.NewReader(content), digest, sig, signer)
	if err != nil {
		t.Fatal(err)
	}
	q := artifactcustody.QualificationIdentity{CandidateID: "candidate-" + h, ArtifactManifestDigest: "artifact-manifest-" + strings.Repeat("d", 64), Target: target.ID, Scenario: p.Scenario, ProfileID: p.ProfileID, CandidateCommit: p.CandidateCommit, Channel: p.Channel, PolicyVersion: p.PolicyVersion, DestinationRevisionID: p.DestinationRevisionID, AuthorizationEpoch: p.AuthorizationEpoch}
	if _, err := custody.BindQualification(p.CandidateIntentID, ref.ObjectID, q); err != nil {
		t.Fatal(err)
	}
	binding := &CandidateQualificationBinding{Scenario: q.Scenario, ProfileID: q.ProfileID, CandidateCommit: q.CandidateCommit, ArtifactManifestDigest: q.ArtifactManifestDigest, Targets: []string{q.Target}, Channel: q.Channel, PolicyVersion: q.PolicyVersion, CandidateID: q.CandidateID, DestinationRevisionID: q.DestinationRevisionID, AuthorizationEpoch: q.AuthorizationEpoch}
	d := &DeployConfig{ScenarioName: "lpbs", RemoteProfile: "prod", AppKey: "demo-app", ReleaseID: "release-1", DeploymentManagerProfileID: q.ProfileID, CandidateID: q.CandidateID, DestinationRevisionID: q.DestinationRevisionID, AuthorizationEpoch: q.AuthorizationEpoch, ReadinessReviewKey: "review-1", Channel: q.Channel, CandidateQualification: binding,
		RetainedArtifact:   &candidateartifact.Artifact{ObjectID: ref.ObjectID, SHA256: digest, Target: target, Size: ref.Size, SignerRef: signer, SignatureDigest: ref.SignatureDigest},
		AppImageSignatures: map[string]deploy.AppImageSignatureIdentity{q.Target: {Digest: ref.SignatureDigest, SignerRef: signer}}}
	return ctx, custody, &PipelineConfig{ScenarioName: q.Scenario, Platforms: []string{q.Target}, Version: "1.2.3", Stages: []string{StageDeploy}, Sign: boolPtr(false), Publish: true, ArtifactTrustMode: "production", ArtifactManifestDigest: q.ArtifactManifestDigest, ExpectedArtifactDigests: map[string]string{q.Target: digest}, DeployConfig: d}
}

func TestReleaseStageRefusesAmbientAuthorityAndSubstitution(t *testing.T) {
	ctx, custody, c := retainedTestCandidate(t)
	stage := NewDeployStage(WithDeployArtifactCustody(custody),
		WithDeployClientFactory(func(string, func() string) *deploy.LPBSClient {
			t.Fatal("invalid authority or package reached the LPBS client")
			return nil
		}))
	badContext := func(subject, audience, scope string) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Verified: true, Subject: subject, Audience: audience, Scopes: []string{scope}})
	}
	for _, rejected := range []context.Context{context.Background(), badContext(CandidateArtifactCallerSubject, CandidateArtifactAudience, CandidateArtifactWriteCapability), badContext(releaseStagerSubject, "other", releaseStagerScope), badContext(releaseStagerSubject, CandidateArtifactAudience, "scenario-to-desktop:write")} {
		if err := authorizeReleaseStage(rejected, c); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("missing distinct staging authority accepted: %v", err)
		}
		if result := stage.Execute(rejected, &StageInput{Config: c}); result.Status != StatusFailed {
			t.Fatal("the deploy stage accepted missing authority")
		}
	}
	if err := authorizeReleaseStage(context.Background(), &PipelineConfig{ScenarioName: "demo", Stages: []string{StageBuild}}); err != nil {
		t.Fatalf("private build: %v", err)
	}
	for name, change := range map[string]func(*PipelineConfig){
		"rebuild":     func(c *PipelineConfig) { c.Stages = []string{StageBuild, StageDeploy} },
		"sign":        func(c *PipelineConfig) { c.Sign = boolPtr(true) },
		"publish off": func(c *PipelineConfig) { c.Publish = false },
		"digest":      func(c *PipelineConfig) { c.ExpectedArtifactDigests["linux-x64"] = "sha256:" + strings.Repeat("f", 64) },
		"source":      func(c *PipelineConfig) { c.DeployConfig.CandidateQualification.CandidateCommit = "other" },
		"version":     func(c *PipelineConfig) { c.Version = "1.2.4" },
		"object":      func(c *PipelineConfig) { c.DeployConfig.RetainedArtifact.ObjectID = "unbound" },
		"size":        func(c *PipelineConfig) { c.DeployConfig.RetainedArtifact.Size++ },
		"policy":      func(c *PipelineConfig) { c.DeployConfig.CandidateQualification.PolicyVersion++ },
		"empty app":   func(c *PipelineConfig) { c.DeployConfig.AppKey = "" },
		"stale epoch": func(c *PipelineConfig) {
			c.DeployConfig.AuthorizationEpoch--
			c.DeployConfig.CandidateQualification.AuthorizationEpoch--
		},
		"signature":    func(c *PipelineConfig) { c.DeployConfig.RetainedArtifact.SignatureDigest = "other" },
		"target":       func(c *PipelineConfig) { c.DeployConfig.RetainedArtifact.Target.Architecture = "arm64" },
		"saved target": func(c *PipelineConfig) { c.DeployConfig.TargetName = "other" },
		"manifest": func(c *PipelineConfig) {
			c.ArtifactManifestDigest = "other"
			c.DeployConfig.CandidateQualification.ArtifactManifestDigest = "other"
		},
	} {
		t.Run(name, func(t *testing.T) {
			config := cloneConfigForExecution(c)
			change(config)
			if result := stage.Execute(ctx, &StageInput{Config: config}); result.Status != StatusFailed {
				t.Fatal("changed release accepted")
			}
		})
	}
	if _, f, err := stage.retainedUpload(ctx, c); err != nil {
		t.Fatal(err)
	} else {
		f.Close()
	}
}

func TestRetainedReleaseRefusesMissingChangedOrConflictingLicenseEvidence(t *testing.T) {
	for name, mutate := range map[string]func(map[string]string){
		"absent license":    func(inputs map[string]string) { delete(inputs, "desktop.license") },
		"absent notice":     func(inputs map[string]string) { delete(inputs, "desktop.notice_sha256") },
		"blank declaration": func(inputs map[string]string) { inputs["desktop.license"] = " " },
		"malformed digest":  func(inputs map[string]string) { inputs["desktop.notice_sha256"] = "sha256:not-a-digest" },
		"empty digest":      func(inputs map[string]string) { inputs["desktop.notice_sha256"] = "" },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, custody, config := retainedTestCandidateWithInputs(t, mutate)
			stage := NewDeployStage(WithDeployArtifactCustody(custody),
				WithDeployClientFactory(func(string, func() string) *deploy.LPBSClient {
					t.Fatal("unqualified license evidence reached the LPBS client")
					return nil
				}))
			if _, file, err := stage.retainedUpload(ctx, config); err == nil {
				if file != nil {
					file.Close()
				}
				t.Fatal("release stage accepted missing or changed license evidence")
			} else if file != nil {
				file.Close()
			}
		})
	}
}
