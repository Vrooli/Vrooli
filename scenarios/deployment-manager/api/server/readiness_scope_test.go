package server

import (
	"bufio"
	"context"
	"database/sql"
	"maps"
	"os/exec"
	"strings"
	"testing"
	"time"

	"deployment-manager/codesigning"
	handler "deployment-manager/handlers/readiness"
	"deployment-manager/internal/authz"
	"deployment-manager/internal/modules"
	store "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/profiles"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type scopeGoals struct{}

func (scopeGoals) Open(_ context.Context, spec readiness.GoalSpec) (string, bool, error) {
	return spec.Name, false, nil
}

func (scopeGoals) GoalClosed(context.Context, string) (bool, error) { return true, nil }

// Exercise the browser request shape through the real policy, handler, local
// commit reader and SQLite evaluation. Only external effects and producers are
// fixtures. In particular the approval decision is never stubbed.
func TestReviewScopeDefaultPolicy(t *testing.T) {
	head, err := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Skip("signed source history not available in exported source tree")
	}
	commit := strings.TrimSpace(string(head))
	policy := readiness.DefaultChecklist()
	digest, err := readiness.PolicyDigest(policy)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("source %s policy %d %s", commit, policy.Version, digest)
	for _, tc := range []struct{ scenario, kind, deliverable string }{
		{"landing-page-business-suite", "cloud", "cloud_update"},
		{"landing-page-business-suite", "lpbs-channel", "desktop_release"},
		{"web-console", "cloud-provision", "cloud_deploy"},
	} {
		t.Run(tc.scenario+"/"+tc.kind, func(t *testing.T) {
			ctx := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "reviewer", Verified: true, Scopes: []string{authz.ReadCapability, authz.WriteCapability}})
			db := testutil.OpenSQLite(t)
			if err := modules.Initialize(ctx, db); err != nil {
				t.Fatal(err)
			}
			repo := store.NewSQLRepository(db, "sqlite")
			id := cloudPreviewIdentity()
			id.Scenario, id.CandidateCommit = tc.scenario, commit
			id.ProfileID = tc.scenario + "/production"
			if tc.kind == "cloud-provision" {
				id.ProfileID, id.Channel = "web-console/staging", "staging"
			} else if tc.kind == "cloud" {
				id.Channel = "stable"
			}
			ledger := releases.NewSQLRepository(db)
			destination, err := ledger.RegisterDestinationRevision(ctx, releases.DestinationRevision{
				Kind: tc.kind, Channel: id.Channel, DestinationID: "dep-production", ConfigurationDigest: "sha256:config",
			})
			if err != nil {
				t.Fatal(err)
			}
			id.DestinationRevisionID = destination.ID
			intents := cloudPreviewIntent()
			intents.intent.DestinationRevisionID = destination.ID
			intents.intent.Scenario, intents.intent.CandidateCommit, intents.intent.ProfileID, intents.intent.Channel = tc.scenario, commit, id.ProfileID, id.Channel
			intents.intent.ProfileRevision, intents.intent.PolicyDigest = releases.CurrentProfileRevision(id.ProfileID, 3), digest
			format, err := releases.CandidateFormat(id.Scenario, id.ProfileID)
			if err != nil {
				t.Fatal(err)
			}
			intents.intent.ExpectedLinuxSignerRef = "gpg:" + fixtureSigningFingerprint
			target := releases.TargetIdentity{ID: id.Targets[0], Platform: "linux", OS: "linux", Architecture: "x64", Format: format}
			intents.intent.Targets = []releases.TargetIdentity{target}
			records := cloudPreviewIdentityRepository{
				destination: destination,
				candidate: &releases.CandidateRecord{ID: id.CandidateID, ArtifactManifestDigest: id.ArtifactDigest, Candidate: releases.Candidate{
					SourceRevision: commit, ProfileRevision: intents.intent.ProfileRevision, PolicyDigest: digest, BuildInputs: map[string]string{"desktop.license": "TEST", "desktop.notice_sha256": "sha256:" + strings.Repeat("c", 64), "linux_signer_ref": intents.intent.ExpectedLinuxSignerRef}, Artifacts: []releases.CandidateArtifact{{Target: target, ImmutableRef: "s2d-custody:review-fixture", SignatureDigest: "sha256:signature", SignerRef: "gpg:" + fixtureSigningFingerprint}},
				}},
			}
			packet := cloudPreviewFixture()
			packet.CandidateSourceRevision = commit
			preview := existingCloudUpdatePreviewProducer{identities: records, intents: intents, client: &cloudUpdatePreviewClientFake{result: packet}}
			profile := candidateProfileRepo{profile: &profiles.Profile{ID: id.ProfileID, Scenario: id.Scenario, Version: 3}}
			signing := candidateSigningRepo{config: &codesigning.SigningConfig{Enabled: true, Linux: &codesigning.LinuxSigningConfig{Managed: true, GPGKeyID: fixtureSigningFingerprint}}}
			scope := candidateScopeResolver{candidates: records, intents: intents, validateIntent: candidatePreparationPolicy{profiles: profile, signing: signing, checklist: policy, targets: profileTestTargets(nil)}.Validate}
			preparer := &readiness.Preparer{Repository: repo, Goals: scopeGoals{}, Policy: policy, Scope: scope, Producers: map[string]readiness.EvidenceProducer{existingCloudUpdatePreviewBinding: preview, "deployment-manager.policy.update": readiness.PolicyProducer{Policy: policy}}}
			preparer.Producers["test-genie.desktop.package-qualification"] = scopePackageProbe{repo}
			preparer.Producers[readiness.RampCoverageBinding] = readiness.RampEvidenceProducer{Resolver: scopeRamp{observed: time.Now().UTC()}}
			preparer.Predecessor = readinessPredecessorResolver{releases: ledger, reviews: repo}
			h := handler.NewConnectHandler(preparer, repo, scopeGoals{})
			for _, item := range policy.Items {
				if item.ProducerBinding() == "" || preparer.Producers[item.ProducerBinding()] != nil && item.ID != "desktop-package-qualified" {
					continue
				}
				err := repo.SaveObservation(ctx, readiness.EvidenceObservation{Identity: id, CriterionID: item.ID, ProducerBinding: item.ProducerBinding(), Evidence: readiness.EvidenceItem{
					Producer: item.Owner, Reference: "test-owner:" + item.ID, Status: readiness.SignalPassed, ObservedAt: time.Now().UTC(),
				}})
				if err != nil {
					t.Fatal(err)
				}
			}
			req := &pb.PrepareReviewRequest{Scenario: id.Scenario, ProfileId: id.ProfileID, CandidateCommit: commit, ArtifactDigest: id.ArtifactDigest, Targets: id.Targets, Channel: id.Channel, PolicyVersion: int32(policy.Version), CandidateId: id.CandidateID, DestinationRevisionId: id.DestinationRevisionID, AuthorizationEpoch: id.AuthorizationEpoch, Deliverable: tc.deliverable, Trigger: "operator_review"}
			if tc.kind == "cloud" {
				req.ExistingCloudUpdatePreview = &pb.ExistingCloudUpdatePreviewInput{DeploymentId: packet.DeploymentID, TargetId: packet.TargetID, CandidateReleaseDigest: cloudSourceDigest, DataCompatibility: "compatible"}
			}
			missing, err := h.PrepareReview(ctx, connect.NewRequest(req))
			if err != nil {
				t.Fatal(err)
			}
			if missing.Msg.Status != "blocked" || missing.Msg.ApprovalReady {
				t.Fatalf("missing intent did not block: %s", missing.Msg.Status)
			}
			if len(missing.Msg.Facts) != 5 || missing.Msg.Facts["commercial_release"] != "" {
				t.Fatalf("a payment decision was inferred or a product declaration was lost: %v", missing.Msg.Facts)
			}
			scopeRequest := connect.NewRequest(&pb.GetReviewScopeRequest{Identity: missing.Msg.Identity})
			initial, err := h.GetReviewScope(ctx, scopeRequest)
			if err != nil {
				t.Fatal(err)
			}
			expected := map[string]string{"declared_features": "true", "declared_enforcement": "true", "declared_meters": "true", "packaged_platform": "true", "persistent_storage": "true"}
			if tc.kind == "cloud-provision" {
				expected["packaged_platform"] = "false"
			}
			if !maps.Equal(expected, initial.Msg.Facts) || len(initial.Msg.Declarations) != 0 {
				t.Fatalf("wrong candidate declarations: %+v", initial.Msg)
			}
			req.Facts = map[string]string{"declared_meters": "false"}
			if _, err := h.PrepareReview(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Fatalf("caller suppressed a declared meter: %v", err)
			}
			req.Facts = maps.Clone(initial.Msg.Facts)
			choices := map[string]string{"commercial_release": "true", "paid_release": "true", "subscription_release": "true", "customer_facing": "true", "storefront_release": "true"}
			maps.Copy(req.Facts, choices)
			if tc.kind == "cloud" {
				typedPreview := req.ExistingCloudUpdatePreview
				req.ExistingCloudUpdatePreview = nil
				req.Facts["existing_cloud_update"] = "false"
				forged, err := h.PrepareReview(ctx, connect.NewRequest(req))
				if err != nil || forged.Msg.Status != "blocked" || forged.Msg.ApprovalReady {
					t.Fatalf("a caller was able to omit this destination’s required update preview: %v", err)
				}
				delete(req.Facts, "existing_cloud_update")
				req.ExistingCloudUpdatePreview = typedPreview
			}
			full, err := h.PrepareReview(ctx, connect.NewRequest(req))
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind == "cloud" {
				if full.Msg.Status != "blocked" || full.Msg.ApprovalReady || full.Msg.ComparisonMode != string(readiness.ComparisonUnavailable) {
					t.Fatalf("missing local history for existing deployment: status=%s comparison=%s", full.Msg.Status, full.Msg.ComparisonMode)
				}
				assertComparisonEvidence(t, repo, full.Msg.ReviewKey, readiness.SignalUnknown, readiness.SignalUnknown, readiness.SignalPassed)
				approve := connect.NewRequest(&pb.ApproveReviewRequest{Identity: full.Msg.Identity, ReviewKey: full.Msg.ReviewKey, Actor: "workspace"})
				if _, err := h.ApproveReview(ctx, approve); connect.CodeOf(err) != connect.CodeFailedPrecondition {
					t.Fatalf("unverified update admitted: %v", err)
				}
				// Exercise the complete approval path only after the local ledger
				// and both predecessor-dependent owner observations are available.
				publishPredecessor(t, db, id)
				for _, check := range []string{"compatibility-proven", "migration-upgrade-proven"} {
					preparer.Producers[policy.ByID()[check].ProducerBinding()] = &comparisonProbe{}
				}
				current := packet.CurrentReleaseDigest
				packet.CurrentReleaseDigest = "sha256:" + strings.Repeat("f", 64)
				conflict, err := h.PrepareReview(ctx, connect.NewRequest(req))
				if err != nil || conflict.Msg.ApprovalReady || conflict.Msg.Status != "blocked" || conflict.Msg.ComparisonMode != string(readiness.ComparisonUnavailable) {
					t.Fatalf("conflicting current release admitted: %v", err)
				}
				assertComparisonEvidence(t, repo, conflict.Msg.ReviewKey, readiness.SignalUnknown, readiness.SignalUnknown, readiness.SignalPassed)
				packet.CurrentReleaseDigest = current
				full, err = h.PrepareReview(ctx, connect.NewRequest(req))
				if err != nil || full.Msg.ComparisonMode != string(readiness.ComparisonComparable) || full.Msg.PredecessorReleaseId != "previous" {
					t.Fatalf("verified predecessor was not restored: %v", err)
				}
				assertComparisonEvidence(t, repo, full.Msg.ReviewKey, readiness.SignalPassed, readiness.SignalPassed, readiness.SignalPassed)
			} else {
				if full.Msg.ComparisonMode != string(readiness.ComparisonFirstRelease) {
					t.Fatalf("first publication comparison=%s", full.Msg.ComparisonMode)
				}
				assertComparisonEvidence(t, repo, full.Msg.ReviewKey, readiness.SignalNotApplicable, readiness.SignalNotApplicable, readiness.SignalNotApplicable)
			}
			if full.Msg.Status != "agent_review" || full.Msg.ApprovalReady || !maps.Equal(full.Msg.Facts, req.Facts) || len(full.Msg.Evidence) != len(policy.Items) {
				t.Fatalf("unexpected review status %s facts=%+v actions=%+v", full.Msg.Status, full.Msg.Facts, full.Msg.NextActions)
			}
			restored, err := h.GetReviewScope(ctx, scopeRequest)
			if err != nil || !maps.Equal(restored.Msg.Declarations, choices) {
				t.Fatalf("failed to restore declarations: %+v %v", restored, err)
			}
			wrong := id
			wrong.ProfileID = "another"
			if _, err := scope.ReleaseFacts(ctx, wrong); err == nil {
				t.Fatal("wrong profile admitted")
			}
			approve := connect.NewRequest(&pb.ApproveReviewRequest{Identity: full.Msg.Identity, ReviewKey: full.Msg.ReviewKey, Actor: "workspace"})
			if _, err := h.ApproveReview(ctx, approve); connect.CodeOf(err) != connect.CodeFailedPrecondition {
				t.Fatalf("open goal admitted: %v", err)
			}
			synced, err := h.SynchronizeGoalClosure(ctx, connect.NewRequest(&pb.SynchronizeGoalClosureRequest{ReviewKey: full.Msg.ReviewKey}))
			if err != nil || synced.Msg.ApprovalReady {
				t.Fatalf("missing human checks admitted: %v", err)
			}
			for _, item := range policy.Items {
				if item.HumanReview == nil {
					continue
				}
				_, err := h.RecordHumanCheck(ctx, connect.NewRequest(&pb.RecordHumanCheckRequest{ReviewKey: full.Msg.ReviewKey, CriterionId: item.ID, Verdict: "passed", Actor: "workspace", ReviewedAt: timestamppb.Now(), EvidenceReference: "review:" + item.ID}))
				if err != nil {
					t.Fatal(err)
				}
			}
			reloaded, err := h.GetReview(ctx, connect.NewRequest(&pb.GetReviewRequest{ReviewKey: full.Msg.ReviewKey}))
			if err != nil || !reloaded.Msg.ApprovalReady || !maps.Equal(reloaded.Msg.Facts, req.Facts) {
				t.Fatalf("complete review still blocked: %v", err)
			}
			if tc.kind == "cloud" {
				// Emulate a previously saved preview that named a different current
				// release. All other producer and human checks remain green.
				sql := `UPDATE readiness_evidence SET detail=json_set(detail,'$.current_release_digest',?)
					WHERE review_key=? AND criterion_id='existing-cloud-update-preview'`
				if _, err := db.Exec(sql, strings.Repeat("d", 64), full.Msg.ReviewKey); err != nil {
					t.Fatal(err)
				}
				stale, err := h.GetReview(ctx, connect.NewRequest(&pb.GetReviewRequest{ReviewKey: full.Msg.ReviewKey}))
				if err != nil || stale.Msg.ApprovalReady || !strings.Contains(strings.Join(stale.Msg.NextActions, " "), "current release") {
					t.Fatalf("conflicting preview missing from the review: %v", err)
				}
				if _, err := h.ApproveReview(ctx, approve); connect.CodeOf(err) != connect.CodeFailedPrecondition {
					t.Fatalf("conflicting preview accepted at approval: %v", err)
				}
				if _, err := db.Exec(sql, packet.CurrentReleaseDigest, full.Msg.ReviewKey); err != nil {
					t.Fatal(err)
				}
			}
			approved, err := h.ApproveReview(ctx, approve)
			if err != nil || approved.Msg.Status != "approved" {
				t.Fatalf("complete review rejected: %v", err)
			}
			if tc.kind == "cloud" {
				lookup := readinessLookup(repo, ledger, policy, preparer.Producers)
				if current, err := lookup(ctx, full.Msg.ReviewKey); err != nil || current == nil || current.CloudUpdatePreview == nil {
					t.Fatalf("verified update rejected by the release gate: %v", err)
				}
				if _, err := db.Exec(`UPDATE readiness_evidence SET detail=json_set(detail,'$.current_bundle_sha256',?)
					WHERE review_key=? AND criterion_id='existing-cloud-update-preview'`, strings.Repeat("d", 64), full.Msg.ReviewKey); err != nil {
					t.Fatal(err)
				}
				if old, err := lookup(ctx, full.Msg.ReviewKey); old != nil || err == nil || !strings.Contains(err.Error(), "current bundle") {
					t.Fatalf("release gate accepted a conflicting owner bundle: %v", err)
				}
				// Previously approved records may still have both exemptions.
				if _, err := db.Exec(`UPDATE readiness_reviews SET comparison_mode='first_release', predecessor_release_id=NULL,
					predecessor_commit=NULL, predecessor_artifact_digest=NULL WHERE review_key=?;
					UPDATE readiness_evidence SET status='not_applicable', applicability='not_applicable', applicability_reason='no deployed predecessor exists'
					WHERE review_key=? AND criterion_id IN ('compatibility-proven','migration-upgrade-proven')`, full.Msg.ReviewKey); err != nil {
					t.Fatal(err)
				}
				if old, err := lookup(ctx, full.Msg.ReviewKey); old != nil || err == nil || !strings.Contains(err.Error(), "verified predecessor") {
					t.Fatalf("release gate accepted an exempted legacy update: %v", err)
				}
			}
		})
	}
}

func TestReadinessLookupRechecksHumanObservationAge(t *testing.T) {
	ctx := t.Context()
	now := time.Now().UTC()
	const contact = "paying-customer-contact"
	policy := readiness.DefaultChecklist()
	policy.Items = []readiness.Item{policy.ByID()[contact]}
	for _, tc := range []struct {
		name               string
		prepared, reviewed time.Time
		stale              bool
	}{
		{"expired after approval", now.AddDate(0, 0, -3), now.AddDate(0, 0, -8), true},
		{"renewed on older review", now.AddDate(0, 0, -8), now.AddDate(0, 0, -3), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.OpenSQLite(t)
			if _, err := db.Exec(store.Schema()); err != nil {
				t.Fatal(err)
			}
			repo := store.NewSQLRepository(db, "sqlite")
			preparer := readiness.Preparer{Repository: repo, Goals: scopeGoals{}, Policy: policy, Now: func() time.Time { return tc.prepared }}
			id := readiness.ReviewIdentity{Scenario: "demo", ProfileID: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: policy.Version}
			result, err := preparer.Prepare(ctx, readiness.PrepareRequest{Identity: id, Facts: map[string]string{"paid_release": "true"}})
			if err != nil {
				t.Fatal(err)
			}
			key := result.Review.Key
			if err := repo.SaveHumanCheck(ctx, readiness.HumanCheck{ReviewKey: key, CriterionID: contact, Actor: "reviewer", Verdict: "passed", EvidenceReference: "contact-proof", ReviewedAt: tc.reviewed}); err != nil {
				t.Fatal(err)
			}
			// Both observations were still within seven days at approval.
			approved := now.AddDate(0, 0, -2)
			if err := repo.RecordGoalClosure(ctx, key, approved); err != nil {
				t.Fatal(err)
			}
			if err := repo.Approve(ctx, key, id, "reviewer", approved); err != nil {
				t.Fatal(err)
			}
			release, err := readinessLookup(repo, nil, policy, nil)(ctx, key)
			if tc.stale {
				if release != nil || err == nil || !strings.Contains(err.Error(), "stale") {
					t.Fatalf("expired human check at release: %+v, %v", release, err)
				}
			} else if err != nil || release == nil || release.Status != "approved" {
				t.Fatalf("fresh human check at release: %+v, %v", release, err)
			}
		})
	}
}

func TestMissingOrInvalidReviewScope(t *testing.T) {
	ctx := t.Context()
	if _, err := factsAtCommit(ctx, "demo", "HEAD"); err == nil {
		t.Fatal("branch accepted")
	}
	if _, err := factsAtCommit(ctx, "../other", strings.Repeat("a", 40)); err == nil {
		t.Fatal("wrong scenario path accepted")
	}
	service := []byte(`{"service":{"name":"demo"}}`)
	facts, err := declaredScope("demo", service, nil)
	if err != nil || len(facts) > 0 {
		t.Fatal("missing declaration became facts")
	}
	if _, err := declaredScope("demo", service, []byte(`{"version":2,"app_key":"other","meters":[{}]}`)); err == nil {
		t.Fatal("foreign declaration accepted")
	}
}

func TestReadScopeBlobRejectsMalformedDeclarations(t *testing.T) {
	for _, raw := range []string{
		"id tree 2\n{}\n", "id blob 0\n", "id blob 1048577\n", "id blob 2\n{}", "id blob 2\n{}x", strings.Repeat("a", 5000) + " blob 2\n{}\n",
	} {
		if _, err := readScopeBlob(bufio.NewReader(strings.NewReader(raw))); err == nil {
			t.Errorf("malformed blob accepted, header %.24q", raw)
		}
	}
}

type externalCandidateIntents struct{ cloudPreviewIntentRepository }

func (externalCandidateIntents) CandidateIntentForCandidate(context.Context, string) (string, error) {
	return "", sql.ErrNoRows
}

func TestExternalCandidateCannotSupplyCloudPreviewIntent(t *testing.T) {
	id := cloudPreviewIdentity()
	intents := externalCandidateIntents{}
	records := cloudPreviewIdentityRepository{
		candidate:   &releases.CandidateRecord{ID: id.CandidateID, ArtifactManifestDigest: id.ArtifactDigest, Candidate: releases.Candidate{SourceRevision: id.CandidateCommit}},
		destination: &releases.DestinationRevisionRecord{ID: id.DestinationRevisionID, Revision: releases.DestinationRevision{Kind: "cloud", DestinationID: "existing"}},
	}
	scope := candidateScopeResolver{candidates: records, intents: intents}
	if facts, err := scope.ReleaseFacts(t.Context(), id); err != nil || facts != nil {
		t.Fatalf("external candidates must retain explicit scope, got %v, %v", facts, err)
	}
	client := &cloudUpdatePreviewClientFake{}
	producer := existingCloudUpdatePreviewProducer{identities: records, intents: intents, client: client}
	req := &readiness.PrepareRequest{ExistingCloudUpdatePreview: &readiness.ExistingCloudUpdatePreviewInput{DeploymentID: "existing", CandidateReleaseDigest: cloudSourceDigest}}
	if _, err := producer.CollectForPrepare(t.Context(), id, findCloudUpdatePreviewCriterion(t), req); err == nil || client.request.CandidateID != "" {
		t.Fatalf("preview accepted an unbound candidate: %v", err)
	}
}

func assertComparisonEvidence(t *testing.T, repo *store.SQLRepository, key string, compatibility, migration, preview readiness.SignalStatus) {
	t.Helper()
	evidence, _, err := repo.ListEvaluation(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]readiness.SignalStatus{}
	for _, item := range evidence {
		got[item.CriterionID] = item.Status
	}
	for criterion, want := range map[string]readiness.SignalStatus{
		"compatibility-proven": compatibility, "migration-upgrade-proven": migration, existingCloudUpdatePreviewCriterion: preview,
	} {
		if got[criterion] != want {
			t.Errorf("%s = %s, want %s", criterion, got[criterion], want)
		}
	}
}

type scopeRamp struct{ observed time.Time }

func (r scopeRamp) ListRampEvidence(_ context.Context, id readiness.ReviewIdentity) ([]readiness.RampEvidence, error) {
	var rows []readiness.RampEvidence
	for _, target := range id.Targets {
		rows = append(rows, readiness.RampEvidence{Target: target, Disposition: "passed", RunID: "fixture-" + target, CandidateID: id.CandidateID, ArtifactManifestDigest: id.ArtifactDigest, ObservedAt: r.observed})
	}
	return rows, nil
}

type scopePackageProbe struct{ repo readiness.ReviewRepository }

func (p scopePackageProbe) Collect(ctx context.Context, id readiness.ReviewIdentity, item readiness.Item) (readiness.EvidenceItem, error) {
	observed, err := p.repo.FindObservation(ctx, id, item.ID, item.ProducerBinding())
	if err != nil {
		return readiness.EvidenceItem{}, err
	}
	return *observed, nil
}
