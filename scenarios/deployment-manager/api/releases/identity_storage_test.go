package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	internalreleases "deployment-manager/internal/releases"

	_ "modernc.org/sqlite"
)

func TestSQLIdentityRepositoryRoundTripAndTamperDetection(t *testing.T) {
	db, err := sql.Open("sqlite", "file:release-identity-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(internalreleases.Schema()); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO releases (id, profile_id, git_commit_hash, release_version, channel) VALUES ('release-identity-1', 'p1', 'commit-1', '1.0.0', 'stable')`); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	ctx := context.Background()
	candidate := Candidate{
		SourceRevision:       "commit-1",
		ProfileRevision:      "profile-rev-1",
		BuildInputs:          map[string]string{"go": "1.25"},
		DependencyLockDigest: "sha256:lock",
		PolicyDigest:         "sha256:policy",
		Artifacts: []CandidateArtifact{{
			Target:          TargetIdentity{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "amd64", Format: "AppImage"},
			ImmutableRef:    "object://candidate/linux",
			Digest:          "sha256:artifact",
			SizeBytes:       42,
			SignatureDigest: "sha256:signature",
			SignerRef:       "authority://desktop",
		}},
	}
	storedCandidate, err := repo.RegisterCandidate(ctx, candidate)
	if err != nil {
		t.Fatalf("register candidate: %v", err)
	}
	if storedCandidate.ID == "" || storedCandidate.ArtifactManifestDigest == "" {
		t.Fatalf("candidate identity was not stored: %#v", storedCandidate)
	}
	replayed, err := repo.RegisterCandidate(ctx, candidate)
	if err != nil || replayed.ID != storedCandidate.ID {
		t.Fatalf("candidate replay = %#v, %v", replayed, err)
	}

	destination := DestinationRevision{Kind: "object-store", DestinationID: "staging", ConfigurationDigest: "sha256:destination", Channel: "stable", ExpectedChannelRevision: "rev-1"}
	storedDestination, err := repo.RegisterDestinationRevision(ctx, destination)
	if err != nil {
		t.Fatalf("register destination: %v", err)
	}
	if _, err := db.Exec(`UPDATE releases SET candidate_id = ?, destination_revision_id = ? WHERE id = ?`, storedCandidate.ID, storedDestination.ID, "release-identity-1"); err != nil {
		t.Fatalf("bind release identities: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO release_platforms (release_id, platform, status) VALUES (?, ?, ?)`, "release-identity-1", "linux-x64", PlatformStatusPending); err != nil {
		t.Fatalf("bind release target: %v", err)
	}
	binding := ReviewBinding{
		CandidateID:           storedCandidate.ID,
		DestinationRevisionID: storedDestination.ID,
		Targets:               []string{"linux-x64"},
		Channel:               "stable",
		EvidenceSetDigest:     "sha256:evidence",
		PolicyDigest:          "sha256:policy",
		AuthorizationEpoch:    3,
	}
	approvedAt := time.Now().UTC()
	review, err := repo.RegisterReview(ctx, "review-1", binding, "approved", &approvedAt)
	if err != nil {
		t.Fatalf("register review: %v", err)
	}
	if review.Binding.CandidateID != storedCandidate.ID || review.Status != "approved" || review.ApprovedAt == nil {
		t.Fatalf("review binding was not retained: %#v", review)
	}
	if replayedReview, err := repo.RegisterReview(ctx, "review-1", binding, "approved", &approvedAt); err != nil || replayedReview.ID != review.ID {
		t.Fatalf("idempotent review replay = %#v, %v", replayedReview, err)
	}
	conflictingBinding := binding
	conflictingBinding.EvidenceSetDigest = "sha256:other-evidence"
	if _, err := repo.RegisterReview(ctx, "review-1", conflictingBinding, "approved", &approvedAt); err == nil {
		t.Fatal("review identity conflict was silently accepted")
	}
	receipt := PublicationReceipt{CandidateID: storedCandidate.ID, DestinationRevisionID: storedDestination.ID, TargetID: "linux-x64", ArtifactDigest: "sha512:artifact", DestinationObject: "lpbs://staging/stable/linux-x64/1", Producer: "test-producer", ExternalReceipt: "upload-1", Outcome: ReceiptPublished, ObservedAt: approvedAt}
	if err := repo.RecordPublicationReceipt(ctx, "release-identity-1", receipt); err != nil {
		t.Fatalf("record publication receipt: %v", err)
	}
	receipts, err := repo.ListPublicationReceipts(ctx, "release-identity-1")
	if err != nil || len(receipts) != 1 || !receipts[0].TrustedPublication() {
		t.Fatalf("publication receipts = %#v, %v", receipts, err)
	}
	update := ClientUpdateReceipt{
		CandidateID: storedCandidate.ID, PredecessorRef: "desktop-0.9.0", SuccessorDigest: "sha256:artifact",
		TargetID: "linux-x64", VerifiedVersion: "1.0.0", Outcome: ReceiptVerified, Producer: "scenario-to-desktop",
		ExternalReceipt: "update-1", ObservedAt: approvedAt,
	}
	if err := repo.RecordClientUpdateReceipt(ctx, "release-identity-1", update); err != nil {
		t.Fatalf("record client update receipt: %v", err)
	}
	updates, err := repo.ListClientUpdateReceipts(ctx, "release-identity-1")
	if err != nil || len(updates) != 1 || !updates[0].TrustedUpdate() {
		t.Fatalf("client update receipts = %#v, %v", updates, err)
	}
	if err := repo.RecordClientUpdateReceipt(ctx, "release-identity-1", update); err != nil {
		t.Fatalf("idempotent client update receipt: %v", err)
	}
	updates, err = repo.ListClientUpdateReceipts(ctx, "release-identity-1")
	if err != nil || len(updates) != 1 {
		t.Fatalf("duplicate client update receipts = %#v, %v", updates, err)
	}
	conflictingUpdate := update
	conflictingUpdate.SuccessorDigest = "sha256:other-artifact"
	if err := repo.RecordClientUpdateReceipt(ctx, "release-identity-1", conflictingUpdate); err == nil {
		t.Fatal("conflicting client update receipt was silently accepted")
	}
	conflictingPublication := receipt
	conflictingPublication.ArtifactDigest = "sha512:other-artifact"
	if err := repo.RecordPublicationReceipt(ctx, "release-identity-1", conflictingPublication); err == nil {
		t.Fatal("conflicting publication receipt was silently accepted")
	}
	recovery := RecoveryReceipt{
		ReceiptID: "recovery-1", ReleaseID: "release-identity-1", CandidateID: storedCandidate.ID,
		DestinationRevisionID: storedDestination.ID, DeploymentID: "deployment-1", Action: "rollback",
		Outcome: "rolled_back", Health: "channel_restored", BundleSHA256: "sha256:bundle", ReleaseDigest: "sha256:last-good",
		ExternalReceipt: "recovery-owner-1", ObservedAt: approvedAt,
	}
	if err := repo.RecordRecoveryReceipt(ctx, recovery); err != nil {
		t.Fatalf("record recovery receipt: %v", err)
	}
	if err := repo.RecordRecoveryReceipt(ctx, recovery); err != nil {
		t.Fatalf("idempotent recovery receipt: %v", err)
	}
	storedRecovery, err := repo.ListRecoveryReceipts(ctx, recovery.ReleaseID)
	if err != nil || len(storedRecovery) != 1 || storedRecovery[0].ReleaseDigest != recovery.ReleaseDigest {
		t.Fatalf("typed recovery release digest was not durably projected: receipts=%+v err=%v", storedRecovery, err)
	}
	if got := recovery.Proto().GetReleaseDigest(); got != recovery.ReleaseDigest {
		t.Fatalf("typed recovery release digest projection = %q, want %q", got, recovery.ReleaseDigest)
	}
	conflictingRecovery := recovery
	conflictingRecovery.BundleSHA256 = "sha256:other-bundle"
	if err := repo.RecordRecoveryReceipt(ctx, conflictingRecovery); err == nil {
		t.Fatal("conflicting recovery receipt was silently accepted")
	}
	conflictingRecovery = recovery
	conflictingRecovery.ReleaseDigest = "sha256:other-release"
	if err := repo.RecordRecoveryReceipt(ctx, conflictingRecovery); err == nil {
		t.Fatal("conflicting recovered release digest was silently accepted")
	}
	update.Outcome = ReceiptFailed
	if err := repo.RecordClientUpdateReceipt(ctx, "release-identity-1", update); err == nil {
		t.Fatal("failed client update receipt was accepted")
	}
	wrongCandidate := update
	wrongCandidate.CandidateID = "candidate-wrong"
	if err := repo.RecordClientUpdateReceipt(ctx, "release-identity-1", wrongCandidate); err == nil {
		t.Fatal("client update receipt for another candidate was accepted")
	}
	wrongPublication := receipt
	wrongPublication.DestinationRevisionID = "destination-wrong"
	if err := repo.RecordPublicationReceipt(ctx, "release-identity-1", wrongPublication); err == nil {
		t.Fatal("publication receipt for another destination was accepted")
	}
	wrongTarget := receipt
	wrongTarget.TargetID = "windows-x64"
	wrongTarget.ExternalReceipt = "upload-windows"
	if err := repo.RecordPublicationReceipt(ctx, "release-identity-1", wrongTarget); err == nil {
		t.Fatal("publication receipt for an unapproved target was accepted")
	}

	if _, err := db.Exec(`UPDATE release_candidates SET canonical_json = ? WHERE candidate_id = ?`, `{"source_revision":"tampered"}`, storedCandidate.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetCandidate(ctx, storedCandidate.ID); err == nil {
		t.Fatalf("tampered candidate error = %v", err)
	}
}

func TestSQLCandidateIntentIsImmutableAndSeparateFromFinalCandidate(t *testing.T) {
	db, err := sql.Open("sqlite", "file:candidate-intent-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(internalreleases.Schema()); err != nil {
		t.Fatalf("schema: %v", err)
	}
	repo := NewSQLRepository(db)
	destination, err := repo.RegisterDestinationRevision(context.Background(), DestinationRevision{Kind: "lpbs", DestinationID: "landing-page-business-suite", ConfigurationDigest: "sha256:destination", Channel: "stable"})
	if err != nil {
		t.Fatalf("register intent destination: %v", err)
	}
	intent := CandidateIntent{Scenario: "landing-page-business-suite", ProfileID: "desktop-prod", CandidateCommit: "commit-1", ProfileRevision: "profile-rev-1", ExpectedLinuxSignerRef: "gpg:test", PolicyDigest: "sha256:policy", Targets: []TargetIdentity{{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 3, DestinationRevisionID: destination.ID, AuthorizationEpoch: 7, SourceReleaseDigest: strings.Repeat("a", 64)}
	first, err := repo.RegisterCandidateIntent(context.Background(), intent)
	if err != nil {
		t.Fatalf("register intent: %v", err)
	}
	if first.ID == "" || first.SourceReleaseDigest != intent.SourceReleaseDigest || first.CandidateCommit != intent.CandidateCommit {
		t.Fatalf("candidate intent = %#v", first)
	}
	if _, err := repo.GetCandidate(context.Background(), first.ID); err == nil {
		t.Fatal("pre-build intent was exposed as a finalized candidate")
	}
	replay, err := repo.RegisterCandidateIntent(context.Background(), intent)
	if err != nil || replay.ID != first.ID || !replay.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("intent replay = %#v, %v", replay, err)
	}
	if _, err := repo.RegisterCandidateIntent(context.Background(), CandidateIntent{Scenario: "landing-page-business-suite", ProfileID: "desktop-prod", CandidateCommit: "commit-2", ProfileRevision: "profile-rev-1", ExpectedLinuxSignerRef: "gpg:test", PolicyDigest: "sha256:policy", Targets: []TargetIdentity{{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 3, DestinationRevisionID: destination.ID, AuthorizationEpoch: 7, SourceReleaseDigest: strings.Repeat("a", 64)}); err != nil {
		t.Fatalf("distinct candidate intent: %v", err)
	}
	cloudDestination, err := repo.RegisterDestinationRevision(context.Background(), DestinationRevision{Kind: "cloud", DestinationID: "lpbs-cloud-prod", ConfigurationDigest: "sha256:cloud-destination", Channel: "stable"})
	if err != nil {
		t.Fatalf("register cloud qualification destination: %v", err)
	}
	cloudIntent := intent
	cloudIntent.CandidateCommit = "commit-cloud"
	cloudIntent.DestinationRevisionID = cloudDestination.ID
	if _, err := repo.RegisterCandidateIntent(context.Background(), cloudIntent); err != nil {
		t.Fatalf("register cloud candidate intent: %v", err)
	}
	var raw string
	if err := db.QueryRow(`SELECT canonical_json FROM release_candidate_intents WHERE candidate_intent_id = ?`, first.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		t.Fatal(err)
	}
	if _, exists := stored["artifact_manifest_digest"]; exists {
		t.Fatal("pre-build intent contains a premature artifact manifest digest")
	}
	if stored["source_release_digest"] != strings.Repeat("a", 64) {
		t.Fatalf("S2C source release digest = %v", stored["source_release_digest"])
	}
	candidate, err := repo.RegisterCandidate(context.Background(), Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: map[string]string{"builder": "source-verified"}, DependencyLockDigest: "sha256:source-lock", PolicyDigest: intent.PolicyDigest, Artifacts: []CandidateArtifact{{Target: intent.Targets[0], ImmutableRef: "s2d-custody:object-1", Digest: "sha256:artifact", SizeBytes: 1, SignatureDigest: "sha512:signature", SignerRef: intent.ExpectedLinuxSignerRef}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.BindCandidateIntent(context.Background(), first.ID, candidate.ID); err != nil {
		t.Fatalf("bind final candidate: %v", err)
	}
	if got, err := repo.CandidateIntentCandidate(context.Background(), first.ID); err != nil || got != candidate.ID {
		t.Fatalf("intent final candidate = %q, %v", got, err)
	}
	other, err := repo.RegisterCandidate(context.Background(), Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: map[string]string{"builder": "source-verified"}, DependencyLockDigest: "sha256:source-lock", PolicyDigest: intent.PolicyDigest, Artifacts: []CandidateArtifact{{Target: intent.Targets[0], ImmutableRef: "s2d-custody:object-2", Digest: "sha256:artifact-2", SizeBytes: 1, SignatureDigest: "sha512:signature", SignerRef: intent.ExpectedLinuxSignerRef}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.BindCandidateIntent(context.Background(), first.ID, other.ID); err == nil {
		t.Fatal("candidate intent was rebound to a different final candidate")
	}
}

func TestCandidateIntentsBySourceReleaseDigestReturnsAllFinalizedMatches(t *testing.T) {
	db, err := sql.Open("sqlite", "file:candidate-intent-digest-lookup?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(internalreleases.Schema()); err != nil {
		t.Fatal(err)
	}
	var lookupPlan string
	if err := db.QueryRow(`EXPLAIN QUERY PLAN SELECT candidate_intent_id FROM release_candidate_intents WHERE json_extract(canonical_json, '$.source_release_digest') = ?`, strings.Repeat("b", 64)).Scan(new(int), new(int), new(int), &lookupPlan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lookupPlan, "idx_release_candidate_intents_source_release_digest") {
		t.Fatalf("source digest lookup does not use the canonical-field index: %s", lookupPlan)
	}
	repo := NewSQLRepository(db)
	ctx := context.Background()
	destination, err := repo.RegisterDestinationRevision(ctx, DestinationRevision{Kind: "lpbs", DestinationID: "lpbs", ConfigurationDigest: "sha256:destination", Channel: "stable"})
	if err != nil {
		t.Fatal(err)
	}
	digest := strings.Repeat("b", 64)
	base := CandidateIntent{Scenario: "lpbs", ProfileID: "desktop-prod", ProfileRevision: "profile-v1", ExpectedLinuxSignerRef: "gpg:test", PolicyDigest: "sha256:policy", Targets: []TargetIdentity{{ID: "linux-x64", Platform: "desktop", OS: "linux", Architecture: "x64", Format: "appimage"}}, Channel: "stable", PolicyVersion: 1, DestinationRevisionID: destination.ID, AuthorizationEpoch: 1, SourceReleaseDigest: digest}
	var finalized []*CandidateIntentRecord
	for i := 1; i <= 3; i++ {
		intent := base
		intent.CandidateCommit = fmt.Sprintf("commit-%d", i)
		record, err := repo.RegisterCandidateIntent(ctx, intent)
		if err != nil {
			t.Fatal(err)
		}
		if i == 3 {
			continue
		} // Same source digest, but not finalized.
		candidate, err := repo.RegisterCandidate(ctx, Candidate{SourceRevision: intent.CandidateCommit, ProfileRevision: intent.ProfileRevision, BuildInputs: map[string]string{"builder": fmt.Sprintf("builder-%d", i)}, DependencyLockDigest: "sha256:lock", PolicyDigest: intent.PolicyDigest, Artifacts: []CandidateArtifact{{Target: intent.Targets[0], ImmutableRef: fmt.Sprintf("s2d:custody-%d", i), Digest: fmt.Sprintf("sha256:artifact-%d", i), SizeBytes: 1, SignatureDigest: fmt.Sprintf("sha512:sig-%d", i), SignerRef: intent.ExpectedLinuxSignerRef}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.BindCandidateIntent(ctx, record.ID, candidate.ID); err != nil {
			t.Fatal(err)
		}
		finalized = append(finalized, record)
	}
	got, err := repo.CandidateIntentsBySourceReleaseDigest(ctx, strings.ToUpper(digest))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected both finalized matches (and no unfinalized intent), got %d", len(got))
	}
	for _, match := range got {
		if match.Intent == nil || match.Candidate == nil {
			t.Fatalf("lookup omitted verified record: %#v", match)
		}
		found := false
		for _, expected := range finalized {
			if expected.ID == match.Intent.ID {
				found = true
			}
		}
		if !found {
			t.Fatalf("unexpected intent returned: %q", match.Intent.ID)
		}
	}
	if _, err := repo.CandidateIntentsBySourceReleaseDigest(ctx, "sha256:"+digest); err == nil {
		t.Fatal("prefixed non-canonical digest was accepted")
	}
}
