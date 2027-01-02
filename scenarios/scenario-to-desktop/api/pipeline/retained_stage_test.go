package pipeline

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/candidateartifact"
	"scenario-to-desktop-api/deploy"
)

const testRetainedLicenseNotice = "Example publisher\nExample terms for the synthetic desktop test.\n"

type retainedSourceFixture struct {
	metadata  candidateartifact.ReleaseMetadata
	archive   []byte
	downloads int
}

func (f *retainedSourceFixture) GetRelease(context.Context, string) (candidateartifact.ReleaseMetadata, error) {
	return f.metadata, nil
}

func (f *retainedSourceFixture) DownloadBundle(_ context.Context, _ string, _ candidateartifact.ReleaseMetadata, path string) error {
	f.downloads++
	return os.WriteFile(path, f.archive, 0o600)
}

func retainedSourceArchiveBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := []byte(files[name])
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func retainedTestSource(t *testing.T) *retainedSourceFixture {
	t.Helper()
	archive := retainedSourceArchiveBytes(t, map[string]string{
		"scenarios/demo/.vrooli/service.json": `{"service":{"name":"demo","license":"TEST"}}`,
		"scenarios/demo/LICENSE":              testRetainedLicenseNotice,
	})
	sum := sha256.Sum256(archive)
	return &retainedSourceFixture{
		metadata: candidateartifact.ReleaseMetadata{
			Scenario: "demo", GOOS: "linux", GOARCH: "amd64",
			ClosureDigest: "sha256:" + strings.Repeat("e", 64), ReleaseDigest: strings.Repeat("d", 64),
			Complete: true, SourceCommit: strings.Repeat("a", 40), SourceSnapshot: "pinned-git-commit",
			SourceContentManifestSHA: strings.Repeat("b", 64), BundleSHA256: hex.EncodeToString(sum[:]), BundleSize: int64(len(archive)),
		},
		archive: archive,
	}
}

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
	ctx, custody, config, _ := retainedTestCandidateWithSource(t, mutateInputs)
	return ctx, custody, config
}

func retainedTestCandidateWithSource(t *testing.T, mutateInputs func(map[string]string)) (context.Context, *artifactcustody.Store, *PipelineConfig, *retainedSourceFixture) {
	t.Helper()
	return retainedTestCandidateAtRoot(t, t.TempDir(), mutateInputs)
}

func retainedTestCandidateAtRoot(t *testing.T, root string, mutateInputs func(map[string]string)) (context.Context, *artifactcustody.Store, *PipelineConfig, *retainedSourceFixture) {
	t.Helper()
	ctx := stagingTestContext()
	custody, err := artifactcustody.New(root)
	if err != nil {
		t.Fatal(err)
	}
	fixtureSource := retainedTestSource(t)
	metadata := fixtureSource.metadata
	target := artifactcustody.TargetIdentity{ID: "linux-x64", Platform: "linux", OS: "linux", Architecture: "x64", Format: "appimage"}
	signer := "gpg:" + strings.Repeat("a", 40)
	h := strings.Repeat("c", 64)
	noticeSum := sha256.Sum256([]byte(testRetainedLicenseNotice))
	noticeDigest := "sha256:" + hex.EncodeToString(noticeSum[:])
	p := artifactcustody.PrebuildIdentity{CandidateIntentID: "synthetic-intent", Scenario: "demo", ProfileID: "profile-1", CandidateCommit: metadata.SourceCommit, Channel: "stable", PolicyVersion: 6, DestinationRevisionID: "destination-1", AuthorizationEpoch: 7, SourceReleaseDigest: metadata.ReleaseDigest, ProfileRevision: "demo-v2", ExpectedLinuxSignerRef: signer, PolicyDigest: "test", Targets: []artifactcustody.TargetIdentity{target}, SourceBuildIdentity: artifactcustody.BuildIdentity{DependencyLockDigest: "sha256:" + h, BuildInputs: map[string]string{
		"linux_signer_ref": signer, "desktop.license": "TEST", "desktop.notice_sha256": noticeDigest, "desktop.monetization": "null", "desktop.version": "1.2.3",
		"source.scenario": "demo", "source.commit": metadata.SourceCommit, "source.release_digest": metadata.ReleaseDigest, "source.bundle_sha256": metadata.BundleSHA256,
	}}}
	if mutateInputs != nil {
		mutateInputs(p.SourceBuildIdentity.BuildInputs)
	}
	source := artifactcustody.SourceProvenance{ReleaseDigest: metadata.ReleaseDigest, SourceCommit: metadata.SourceCommit, SourceSnapshot: "pinned-git-commit", BundleSHA256: metadata.BundleSHA256, SourceContentManifestSHA256: metadata.SourceContentManifestSHA}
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
	return ctx, custody, &PipelineConfig{ScenarioName: q.Scenario, Platforms: []string{q.Target}, Version: "1.2.3", Stages: []string{StageDeploy}, Sign: boolPtr(false), Publish: true, ArtifactTrustMode: "production", ArtifactManifestDigest: q.ArtifactManifestDigest, ExpectedArtifactDigests: map[string]string{q.Target: digest}, DeployConfig: d}, fixtureSource
}

func TestReleaseStageRefusesAmbientAuthorityAndSubstitution(t *testing.T) {
	ctx, custody, c, source := retainedTestCandidateWithSource(t, nil)
	stage := NewDeployStage(WithDeployArtifactCustody(custody), WithDeploySourceProvider(source),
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
			ctx, custody, config, source := retainedTestCandidateWithSource(t, mutate)
			stage := NewDeployStage(WithDeployArtifactCustody(custody), WithDeploySourceProvider(source),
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

func TestRetainedReleaseRejectsValidShapePublisherEvidenceNotInPinnedSource(t *testing.T) {
	for name, tc := range map[string]struct {
		mutate func(map[string]string)
		want   string
	}{
		"changed declaration":   {func(inputs map[string]string) { inputs["desktop.license"] = "OTHER" }, "license declaration differs from the pinned source release"},
		"changed notice digest": {func(inputs map[string]string) { inputs["desktop.notice_sha256"] = "sha256:" + strings.Repeat("f", 64) }, "publisher notice differs from the pinned source release"},
		"changed source digest": {func(inputs map[string]string) { inputs["source.bundle_sha256"] = strings.Repeat("f", 64) }, "source bundle differs from the pinned source release"},
		"missing source commit": {func(inputs map[string]string) { inputs["source.commit"] = "" }, "source provenance is incomplete or inconsistent"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, custody, config, source := retainedTestCandidateWithSource(t, tc.mutate)
			stage := NewDeployStage(WithDeployArtifactCustody(custody), WithDeploySourceProvider(source),
				WithDeployClientFactory(func(string, func() string) *deploy.LPBSClient {
					t.Fatal("changed publisher evidence reached the LPBS client")
					return nil
				}))
			if _, file, err := stage.retainedUpload(ctx, config); err == nil {
				if file != nil {
					file.Close()
				}
				t.Fatal("valid-shape changed publisher evidence was accepted")
			} else {
				if file != nil {
					file.Close()
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error = %q, want clean message containing %q", err, tc.want)
				}
			}
		})
	}
}

func TestRetainedReleaseIndependentReplayRechecksEvidenceAgainstPinnedSource(t *testing.T) {
	root := t.TempDir()
	ctx, custody, config, source := retainedTestCandidateAtRoot(t, root, nil)
	stage := NewDeployStage(WithDeployArtifactCustody(custody), WithDeploySourceProvider(source))
	if _, file, err := stage.retainedUpload(ctx, config); err != nil {
		t.Fatalf("legitimate retained candidate refused: %v", err)
	} else {
		file.Close()
	}

	tamperIndex := func(t *testing.T, mutate func(map[string]any)) {
		t.Helper()
		path := filepath.Join(root, "index.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var index map[string]any
		if err := json.Unmarshal(raw, &index); err != nil {
			t.Fatal(err)
		}
		artifacts, ok := index["artifacts"].(map[string]any)
		if !ok || len(artifacts) != 1 {
			t.Fatalf("unexpected custody artifacts: %#v", index["artifacts"])
		}
		for _, value := range artifacts {
			artifact, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("unexpected artifact: %#v", value)
			}
			mutate(artifact)
		}
		updated, err := json.MarshalIndent(index, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, updated, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	replayedStage := func(t *testing.T) *DeployStage {
		t.Helper()
		reopened, err := artifactcustody.New(root)
		if err != nil {
			t.Fatal(err)
		}
		return NewDeployStage(WithDeployArtifactCustody(reopened), WithDeploySourceProvider(source),
			WithDeployClientFactory(func(string, func() string) *deploy.LPBSClient {
				t.Fatal("modified replay reached the LPBS client")
				return nil
			}))
	}

	originalIndex, err := os.ReadFile(filepath.Join(root, "index.json"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("changed notice evidence", func(t *testing.T) {
		tamperIndex(t, func(artifact map[string]any) {
			prebuild := artifact["prebuild"].(map[string]any)
			identity := prebuild["source_build_identity"].(map[string]any)
			inputs := identity["build_inputs"].(map[string]any)
			inputs["desktop.notice_sha256"] = "sha256:" + strings.Repeat("f", 64)
		})
		if _, file, err := replayedStage(t).retainedUpload(ctx, config); err == nil {
			if file != nil {
				file.Close()
			}
			t.Fatal("replayed valid-shape notice evidence was accepted")
		} else {
			if file != nil {
				file.Close()
			}
			if !strings.Contains(err.Error(), "publisher notice differs from the pinned source release") {
				t.Fatalf("unexpected replay error: %v", err)
			}
		}
		if err := os.WriteFile(filepath.Join(root, "index.json"), originalIndex, 0o600); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("changed license declaration", func(t *testing.T) {
		tamperIndex(t, func(artifact map[string]any) {
			prebuild := artifact["prebuild"].(map[string]any)
			identity := prebuild["source_build_identity"].(map[string]any)
			inputs := identity["build_inputs"].(map[string]any)
			inputs["desktop.license"] = "OTHER"
		})
		if _, file, err := replayedStage(t).retainedUpload(ctx, config); err == nil {
			if file != nil {
				file.Close()
			}
			t.Fatal("replayed valid-shape license evidence was accepted")
		} else {
			if file != nil {
				file.Close()
			}
			if !strings.Contains(err.Error(), "license declaration differs from the pinned source release") {
				t.Fatalf("unexpected replay error: %v", err)
			}
		}
		if err := os.WriteFile(filepath.Join(root, "index.json"), originalIndex, 0o600); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("legitimate reopen still matches", func(t *testing.T) {
		if _, file, err := replayedStage(t).retainedUpload(ctx, config); err != nil {
			t.Fatalf("unchanged reopened candidate refused: %v", err)
		} else {
			file.Close()
		}
	})
}

func TestRetainedReleaseRejectsTamperedPinnedSourceArchiveAndMetadata(t *testing.T) {
	t.Run("archive bytes", func(t *testing.T) {
		ctx, custody, config, source := retainedTestCandidateWithSource(t, nil)
		changed := retainedSourceArchiveBytes(t, map[string]string{
			"scenarios/demo/.vrooli/service.json": `{"service":{"name":"demo","license":"TEST"}}`,
			"scenarios/demo/LICENSE":              "Changed publisher terms.\n",
		})
		source.archive = changed
		stage := NewDeployStage(WithDeployArtifactCustody(custody), WithDeploySourceProvider(source))
		if _, file, err := stage.retainedUpload(ctx, config); err == nil || !strings.Contains(err.Error(), "downloaded publisher notice source bytes do not match") {
			if file != nil {
				file.Close()
			}
			t.Fatalf("changed source archive result = %v", err)
		} else if file != nil {
			file.Close()
		}
	})
	t.Run("metadata", func(t *testing.T) {
		ctx, custody, config, source := retainedTestCandidateWithSource(t, nil)
		source.metadata.SourceCommit = strings.Repeat("b", 40)
		stage := NewDeployStage(WithDeployArtifactCustody(custody), WithDeploySourceProvider(source))
		if _, file, err := stage.retainedUpload(ctx, config); err == nil || !strings.Contains(err.Error(), "metadata does not match") {
			if file != nil {
				file.Close()
			}
			t.Fatalf("changed source metadata result = %v", err)
		} else if file != nil {
			file.Close()
		}
	})
}
