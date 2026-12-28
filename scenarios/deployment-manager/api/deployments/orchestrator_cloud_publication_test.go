package deployments

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deployment-manager/internal/modules"
	"deployment-manager/internal/testutil"
	"deployment-manager/profiles"
	"deployment-manager/releases"

	"github.com/gorilla/mux"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
)

// Exercise the real publication ledger and the saved owner's receipt envelope.
// S2C's destination digest and its deployment ID are deliberately different.
type publicationOwner struct {
	receipt         CloudDeploymentReceipt
	deploys, checks int
}

func (owner *publicationOwner) DeployCloud(_ context.Context, req *CloudDeploymentRequest) (*CloudDeploymentReceipt, error) {
	owner.deploys++
	r := owner.receipt
	payload, err := json.Marshal(map[string]any{"receipt": r, "publication": r.Publication, "evidence": r.Evidence})
	if err != nil {
		return nil, err
	}
	return &r, req.OnProgress(CloudStepProgress{State: "receipt_verified", DeploymentID: r.DeploymentID, OwnerOperationID: r.OperationID, Receipt: payload})
}

func (owner *publicationOwner) CheckDeploymentHealth(context.Context, DeploymentHealthRequest) (*CloudHealthResult, error) {
	owner.checks++
	return &CloudHealthResult{Healthy: true, DeploymentID: owner.receipt.DeploymentID, ObservedAt: time.Now().UTC(), ObservedReleaseDigest: owner.receipt.BundleSHA256}, nil
}

func cloudPublicationFixture(t *testing.T, repo *releases.SQLRepository, id, host string, provision bool) (*Orchestrator, *targetVerificationClientFake, releases.DeployRequest) {
	t.Helper()
	return cloudPublicationWithEvidence(t, repo, id, host, provision, "evidence")
}

func cloudPublicationWithEvidence(t *testing.T, repo *releases.SQLRepository, id, host string, provision bool, evidenceDigest string) (*Orchestrator, *targetVerificationClientFake, releases.DeployRequest) {
	t.Helper()
	ctx := context.Background()
	orch, fixture, client, req, receipt := targetVerificationFixture(t)
	req.ReleaseID, req.OperationID = id, "release-op-"+id
	req.ProfileID, req.Channel, req.ReadinessReviewKey = releases.CloudA2ProfileID, "staging", "review-"+id
	req.Platforms, req.GitCommitHash = []string{"linux-x64"}, "commit-"+id
	req.CloudCandidateSourceRevision, req.CloudRunPreflight = req.GitCommitHash, true
	req.CloudTargetID = "machine:" + host
	req.AuthorizationCheck = func(context.Context) error { return nil }
	revision := releases.CloudDestinationRevision(fixture.intent.ProfileRevision, "web-console", "staging", host, req.CloudTargetID, "staging.vrooli.com")
	if provision {
		revision.Kind, revision.DestinationID = "cloud-provision", "staging.vrooli.com/nbg1"
		req.CloudManifest = json.RawMessage(`{"scenario":{"id":"web-console"}}`)
		req.CloudAcquireCompute, req.CloudComputeManagerInstanceID = true, "instance-"+host
	} else {
		req.CloudManifest, req.CloudExistingDeploymentID = nil, host
		req.CloudExpectedTargetFingerprint, req.CloudReviewedPlanDigest, req.CloudExpectedDeploymentFence = "fingerprint", "plan", 1
	}
	destination, err := repo.RegisterDestinationRevision(ctx, revision)
	if err != nil {
		t.Fatal(err)
	}
	req.DestinationRevisionID = destination.ID
	intent := fixture.intent.CandidateIntent
	intent.ProfileID, intent.Channel, intent.CandidateCommit = req.ProfileID, req.Channel, req.GitCommitHash
	intent.Scenario, intent.DestinationRevisionID = "web-console", destination.ID
	candidate := orch.releaseIdentity.(*targetVerificationIdentityRepo).candidate.Candidate
	intent.Targets[0].Format = "tar.gz"
	candidate.Artifacts[0].Target = intent.Targets[0]
	candidate.Artifacts[0].Digest = req.CloudBundleSHA256
	candidate.BuildInputs["cloud_bundle_sha256"] = req.CloudBundleSHA256
	candidate.SourceRevision = req.GitCommitHash
	storedIntent, err := repo.RegisterCandidateIntent(ctx, intent)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := repo.RegisterCandidate(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	req.CandidateID, req.ArtifactDigest = stored.ID, stored.ArtifactManifestDigest
	if err := repo.BindCandidateIntent(ctx, storedIntent.ID, stored.ID); err != nil {
		t.Fatal(err)
	}
	approved := time.Now().UTC()
	_, err = repo.RegisterReview(ctx, req.ReadinessReviewKey, releases.ReviewBinding{CandidateID: stored.ID, DestinationRevisionID: destination.ID, Targets: req.Platforms, Channel: req.Channel, AuthorizationEpoch: req.AuthorizationEpoch, PolicyDigest: intent.PolicyDigest, EvidenceSetDigest: evidenceDigest}, "approved", &approved)
	if err != nil {
		t.Fatal(err)
	}
	row := &releases.Release{ID: id, ProfileID: req.ProfileID, Channel: req.Channel, CandidateID: stored.ID, DestinationRevisionID: destination.ID, ArtifactDigest: req.ArtifactDigest, AuthorizationEpoch: req.AuthorizationEpoch, GitCommitHash: req.GitCommitHash, ReadinessReviewKey: req.ReadinessReviewKey, ReleaseVersion: id, Platforms: []releases.ReleasePlatform{{Platform: "linux-x64"}}}
	if err := repo.Insert(ctx, row); err != nil {
		t.Fatal(err)
	}
	saved := map[string]any{
		"release_id": id, "profile_id": req.ProfileID, "candidate_id": stored.ID, "destination_revision_id": destination.ID,
		"readiness_review_key": req.ReadinessReviewKey, "artifact_digest": req.ArtifactDigest, "git_commit_hash": req.GitCommitHash,
		"authorization_epoch": req.AuthorizationEpoch, "channel": req.Channel, "platforms": req.Platforms,
		"cloud_existing_deployment_id": req.CloudExistingDeploymentID, "cloud_acquire_compute": provision, "cloud_acquire_region": "nbg1", "cloud_acquire_idempotency_key": "order",
		"cloud_target_id": req.CloudTargetID, "cloud_bundle_sha256": req.CloudBundleSHA256, "cloud_candidate_release_digest": req.CloudCandidateReleaseDigest,
		"cloud_expected_target_fingerprint": req.CloudExpectedTargetFingerprint, "cloud_expected_deployment_fence": req.CloudExpectedDeploymentFence,
		"cloud_reviewed_plan_digest": req.CloudReviewedPlanDigest, "cloud_candidate_source_revision": req.CloudCandidateSourceRevision, "cloud_run_preflight": req.CloudRunPreflight,
		"cloud_compute_manager_instance_id": req.CloudComputeManagerInstanceID,
	}
	if len(req.CloudManifest) > 0 {
		saved["cloud_manifest"] = req.CloudManifest
	}
	snapshot, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertOperation(ctx, &releases.Operation{ID: req.OperationID, ReleaseID: id, ProfileID: req.ProfileID, Status: releases.OperationRunning, RequestSnapshot: snapshot}); err != nil {
		t.Fatal(err)
	}
	receipt.SchemaVersion, receipt.DeploymentID, receipt.TargetKind = 1, host, "vps"
	receipt.DestinationHost, receipt.DestinationDomain, receipt.DestinationWorkdir = host, "staging.vrooli.com", "/srv/web-console"
	receipt.ScenarioID, receipt.TargetKey = intent.Scenario, req.CloudTargetID
	// scenario-to-cloud/domain.destinationIdentity signs the scenario and
	// VPS coordinates on the wire. Neither is the assigned deployment ID.
	receipt.DestinationID = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("web-console\x00"+host+"\x00/srv/web-console\x00staging.vrooli.com")))
	receipt.OperationID, receipt.ProducerRef, receipt.ExternalReceipt = "owner-"+id, "scenario-to-cloud", "scenario-to-cloud:"+host
	receipt.Outcome, receipt.Health, receipt.ObservedAt = "deployed", "healthy", time.Now().UTC()
	receipt.Evidence = passingCloudEvidence(receipt.ReleaseDigest, receipt.TargetKey)
	receipt.Publication = &CloudPublication{
		State: "published", ReviewRef: req.ReadinessReviewKey, ReleaseDigest: receipt.ReleaseDigest, ActivatedReleaseDigest: receipt.ReleaseDigest,
		DeploymentID: receipt.DeploymentID, OperationID: receipt.OperationID, TargetKey: receipt.TargetKey,
		Identity: &releases.CloudPublicationIdentity{
			ProfileID: req.ProfileID, ScenarioID: intent.Scenario, Channel: req.Channel, CandidateID: req.CandidateID,
			DestinationRevisionID: req.DestinationRevisionID, AuthorizationEpoch: req.AuthorizationEpoch, CandidateCommit: req.GitCommitHash,
			ArtifactDigest: req.ArtifactDigest, ReleaseDigest: receipt.ReleaseDigest, TargetSet: []string{receipt.TargetKey},
		},
		TargetReceipt: &CloudTargetReceipt{ActiveRelease: receipt.ReleaseDigest},
	}
	orch.releaseIdentity, orch.releasesRepo = repo, repo
	orch.profileRepo = &orchestratorProfileRepo{profile: &profiles.Profile{ID: req.ProfileID, Scenario: intent.Scenario}}
	orch.cloudClient = &publicationOwner{receipt: receipt}
	client.createReceipt = &validationv1.ValidationReceipt{ReceiptId: "journey-" + id, State: validationv1.ReceiptState_RECEIPT_STATE_RUNNING, Revision: 1}
	client.waitState = validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED
	return orch, client, req
}

func publishCloudRelease(t *testing.T, repo *releases.SQLRepository, id, host string, provision bool, wantStatus string) {
	t.Helper()
	ctx := t.Context()
	orch, client, req := cloudPublicationFixture(t, repo, id, host, provision)
	if wantStatus == releases.StatusFailed {
		orch.cloudClient.(*publicationOwner).receipt.Publication.PredecessorReleaseDigest = strings.Repeat("d", 64)
		client.waitState = validationv1.ReceiptState_RECEIPT_STATE_FAILED
	}
	result, err := orch.RunDeploy(ctx, req)
	if err != nil || result == nil || result.Status != wantStatus || len(result.PublishedVersions) != 0 || client.waitCalls != 1 {
		t.Fatalf("standalone deployment %s: %+v, err=%v", id, result, err)
	}
	operationStatus := map[string]string{releases.StatusPublished: releases.OperationComplete, releases.StatusFailed: releases.OperationFailed, releases.StatusAmbiguous: releases.OperationAmbiguous}[wantStatus]
	if err := repo.UpdateOperation(ctx, req.OperationID, operationStatus, operationStatus, ""); err != nil {
		t.Fatal(err)
	}
}

func publicationLedger(t *testing.T) (*sql.DB, *releases.SQLRepository) {
	t.Helper()
	ctx := context.Background()
	db := testutil.OpenSQLite(t)
	if err := modules.Initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO profiles(id,name,scenario) VALUES (?, 'Staging','web-console')", releases.CloudA2ProfileID); err != nil {
		t.Fatal(err)
	}
	return db, releases.NewSQLRepository(db)
}

func TestStandaloneCloudPublication(t *testing.T) {
	ctx := context.Background()
	db, repo := publicationLedger(t)
	handler := releases.NewHandler(repo, nil, nil, nil, nil).WithIdentityRepository(repo).WithReadAuthorization(func(context.Context) error { return nil })
	dossier := func(id string) releases.ReleaseDossier {
		t.Helper()
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/dossier", nil), map[string]string{"release_id": id})
		handler.Dossier(w, r)
		var result releases.ReleaseDossier
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Release == nil {
			t.Fatalf("dossier: %d %s", w.Code, w.Body.String())
		}
		return result
	}
	assertHealthy := func(id string) {
		t.Helper()
		d := dossier(id)
		if d.Release.Status != releases.StatusPublished || !d.Health.PublicationVerified || d.Health.Status != "healthy" || len(d.Health.Alerts) > 0 || d.Health.ClientUpdatesHealthy || len(d.MissingProof) > 0 {
			t.Errorf("cloud %s: status=%s health=%+v missing=%v", id, d.Release.Status, d.Health, d.MissingProof)
		}
		if len(d.Release.Platforms) != 1 || d.Release.Platforms[0].Status != releases.PlatformStatusPending || len(d.Release.PublicationReceipts) != 1 || d.Release.PublicationReceipts[0].TargetID != "cloud:web-console" {
			t.Fatalf("candidate and publication identities conflated: %+v", d.Release)
		}
	}
	publishCloudRelease(t, repo, "first", "east", true, releases.StatusPublished)
	assertHealthy("first")
	publishCloudRelease(t, repo, "sibling", "west", false, releases.StatusPublished)
	publishCloudRelease(t, repo, "next", "east", false, releases.StatusPublished)
	assertHealthy("sibling")
	assertHealthy("next")
	if previous := dossier("first"); previous.Release.Status != releases.StatusSuperseded || previous.Health.PublicationVerified {
		t.Errorf("prior deployment release still current: %+v", previous)
	}
	for name, change := range map[string]func(*releases.PublicationReceipt){
		"publication target":      func(p *releases.PublicationReceipt) { p.TargetID = "cloud:unrelated" },
		"publication owner":       func(p *releases.PublicationReceipt) { p.Producer = "another-owner" },
		"publication candidate":   func(p *releases.PublicationReceipt) { p.CandidateID = "sibling" },
		"publication destination": func(p *releases.PublicationReceipt) { p.DestinationObject = "sha256:destination-west" },
		"publication review":      func(p *releases.PublicationReceipt) { p.ReviewKey = "review-sibling" },
	} {
		t.Run(name, func(t *testing.T) {
			receipt := dossier("next").Release.PublicationReceipts[0]
			change(&receipt)
			if err := repo.RecordPublicationReceipt(ctx, "next", receipt); err == nil {
				t.Fatal("accepted another publication identity")
			}
		})
	}
	step, err := repo.GetCloudStep(ctx, "release-op-next")
	if err != nil || step == nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*releases.CloudStep){
		"deployment": func(s *releases.CloudStep) { s.DeploymentID = "west" },
		"owner evidence": func(s *releases.CloudStep) {
			s.Receipt = json.RawMessage(strings.ReplaceAll(string(s.Receipt), `"passed":true`, `"passed":false`))
		},
		"owner": func(s *releases.CloudStep) {
			s.Receipt = json.RawMessage(strings.ReplaceAll(string(s.Receipt), "scenario-to-cloud", "another-owner"))
		},
		"service": func(s *releases.CloudStep) {
			s.VerificationReceipt = json.RawMessage(strings.ReplaceAll(string(s.VerificationReceipt), "east", "west"))
		},
		"journey": func(s *releases.CloudStep) {
			s.TargetVerificationReceipt = json.RawMessage(strings.ReplaceAll(string(s.TargetVerificationReceipt), "east", "west"))
		},
		"absent journey": func(s *releases.CloudStep) { s.TargetVerificationReceipt = json.RawMessage("{}") },
	} {
		t.Run(name, func(t *testing.T) {
			changed := *step
			change(&changed)
			if err := repo.RecordCloudStep(ctx, changed); err != nil {
				t.Fatal(err)
			}
			if err := releases.VerifyCloudPublication(ctx, repo, "next"); err == nil {
				t.Error("mismatched evidence would retire the previous release")
			}
			if h := dossier("next").Health; h.PublicationVerified || h.Status != "attention" || len(h.Alerts) == 0 {
				t.Errorf("incomplete cloud proof accepted: %+v", h)
			}
			if err := repo.RecordCloudStep(ctx, *step); err != nil {
				t.Fatal(err)
			}
		})
	}
	assertHealthy("next")
	t.Run("supersession failure", func(t *testing.T) {
		if _, err := db.Exec(`CREATE TRIGGER reject_previous BEFORE UPDATE OF status ON releases WHEN OLD.id = 'next' AND NEW.status = 'superseded' BEGIN SELECT RAISE(ABORT, 'write failed'); END`); err != nil {
			t.Fatal(err)
		}
		publishCloudRelease(t, repo, "uncertain", "east", false, releases.StatusAmbiguous)
		if d := dossier("uncertain"); d.Release.Status != releases.StatusAmbiguous || d.Health.PublicationVerified {
			t.Fatalf("lost supersession reported success: %+v", d.Health)
		}
		assertHealthy("next")
		assertHealthy("sibling")
	})
}

type publicationRecoveryReader struct {
	*Orchestrator
	deployment string
	key        string
	calls      int
}

func (r *publicationRecoveryReader) FindCloudRecoveryOperation(_ context.Context, deployment, key string) (*releases.CloudRecoveryOperation, error) {
	r.deployment, r.key = deployment, key
	r.calls++
	return nil, nil
}

func TestCloudPublicationRecoveryUsesOwnerDestinationDigest(t *testing.T) {
	ctx := context.Background()
	db, repo := publicationLedger(t)
	publishCloudRelease(t, repo, "failure", "east", false, releases.StatusFailed)
	reader := &publicationRecoveryReader{Orchestrator: &Orchestrator{}}
	handler := releases.NewHandler(repo, nil, nil, reader, nil).WithIdentityRepository(repo).WithReadAuthorization(func(context.Context) error { return nil })
	const operationID = "release-op-failure"
	reconcile := func() *httptest.ResponseRecorder {
		r := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/reconcile", nil), map[string]string{"operation_id": operationID})
		w := httptest.NewRecorder()
		handler.ReconcileCloudRecoveryOperation(w, r)
		return w
	}
	if w := reconcile(); w.Code != http.StatusOK || reader.calls != 1 || reader.deployment != "east" || reader.key != releases.CloudRecoveryIdempotencyKey(operationID) {
		t.Fatalf("valid publication did not reach exact recovery read: status=%d calls=%d body=%s", w.Code, reader.calls, w.Body.String())
	}
	step, err := repo.GetCloudStep(ctx, operationID)
	if err != nil || step == nil || step.RecoveryState != "awaiting_human_recovery" {
		t.Fatalf("missing stable human handoff: %v %v", step, err)
	}
	original, journey := string(step.Receipt), string(step.TargetVerificationReceipt)
	saveEvidence := func(t *testing.T, deployment, target string) {
		t.Helper()
		current, err := repo.GetCloudStep(ctx, operationID)
		if err != nil || current == nil {
			t.Fatal(err)
		}
		current.Receipt, current.TargetVerificationReceipt = json.RawMessage(deployment), json.RawMessage(target)
		if err := repo.RecordCloudStep(ctx, *current); err != nil {
			t.Fatal(err)
		}
	}
	assertRefused := func(t *testing.T) {
		t.Helper()
		if w := reconcile(); w.Code != http.StatusConflict || reader.calls != 1 {
			t.Errorf("drift reached owner: status=%d calls=%d", w.Code, reader.calls)
		}
	}
	for path, other := range map[string]string{
		"receipt.deployment_id":                     "west",
		"receipt.target_key":                        "machine:west",
		"receipt.destination_domain":                "another.example",
		"receipt.destination_id":                    "east",
		"receipt.operation_id":                      "owner-other",
		"receipt.external_receipt":                  "scenario-to-cloud:west",
		"publication.deployment_id":                 "west",
		"publication.identity.profile_id":           "web-console/production",
		"publication.identity.candidate_id":         "other-candidate",
		"publication.predecessor_release_digest":    strings.Repeat("e", 64),
		"publication.review_ref":                    "review-other",
		"publication.target_receipt.active_release": strings.Repeat("e", 64),
	} {
		t.Run(path, func(t *testing.T) {
			var envelope map[string]any
			if err := json.Unmarshal(step.Receipt, &envelope); err != nil {
				t.Fatal(err)
			}
			fields := strings.Split(path, ".")
			parent := envelope
			for _, part := range fields[:len(fields)-1] {
				parent = parent[part].(map[string]any)
			}
			key := fields[len(fields)-1]
			if parent[key] == nil || parent[key] == other {
				t.Fatalf("expected original value for %s", path)
			}
			parent[key] = other
			changed, err := json.Marshal(envelope)
			if err != nil {
				t.Fatal(err)
			}
			saveEvidence(t, string(changed), journey)
			assertRefused(t)
		})
	}
	for _, bad := range []struct{ name, old, new string }{
		{"journey profile", "web-console/staging", "web-console/production"},
		{"journey origin", "https://staging.vrooli.com", "https://other.example"},
	} {
		t.Run(bad.name, func(t *testing.T) {
			changed := strings.ReplaceAll(journey, bad.old, bad.new)
			if changed == journey {
				t.Fatal("expected journey field absent")
			}
			saveEvidence(t, original, changed)
			assertRefused(t)
		})
	}
	t.Run("deployment ID substituted for destination digest", func(t *testing.T) {
		saveEvidence(t, original, journey)
		if _, err := db.Exec("UPDATE release_publication_receipts SET destination_object='east' WHERE release_id='failure'"); err != nil {
			t.Fatal(err)
		}
		assertRefused(t)
	})
}
