package releases_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	internalreadiness "deployment-manager/internal/readiness"
	ledger "deployment-manager/internal/releases"
	"deployment-manager/releases"
	"github.com/vrooli/api-core/desktopupdate"

	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

// Only synthetic, in-memory history. No approval, promotion or service call.
func TestWindowsReadbackChecksApprovedTransitionAtWriteAndRead(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	run(ledger.Schema())
	run(internalreadiness.Schema())
	ctx := context.Background()
	repo := releases.NewSQLRepository(db)
	observed := time.Now().UTC().Add(-time.Minute)
	sha := func(value string) string { return "sha256:" + strings.Repeat(value, 64) }
	const target = "win-x64"
	digest := func(n int) string { return fmt.Sprintf("sha512:%0128x", n) }
	type version struct{ candidateID, commit, manifest string }
	installed := func(id, v, s string, n int) version {
		t.Helper()
		signer := "authenticode:" + strings.Repeat("C", 40)
		commit := strings.Repeat(s, 40)
		c, err := repo.RegisterCandidate(ctx, releases.Candidate{
			SourceRevision: commit, ProfileRevision: "profile", DependencyLockDigest: sha("d"), PolicyDigest: sha("e"),
			BuildInputs: map[string]string{
				"desktop.version": v, "desktop.monetization": "null", "source.commit": commit, "signer_ref": signer,
				"delivery.target_id": target, "delivery.platform": "windows", "delivery.architecture": "x64", "delivery.format": "nsis",
				"windows.signature_digest": digest(n + 8), "windows.inventory_sha256": sha("1"), "windows.payload_sha256": sha("2"),
				"windows.executable_sha256": sha(s), "windows.uninstaller_sha256": sha("4"), "windows.payload_files": "5", "windows.payload_bytes": "512",
			},
			Artifacts: []releases.CandidateArtifact{{Target: releases.TargetIdentity{ID: target, Platform: "windows", OS: "windows", Architecture: "x64", Format: "nsis"},
				ImmutableRef: "s2d-custody:ac:" + sha(s), Digest: sha(fmt.Sprint(n + 4)), SizeBytes: 128, SignatureDigest: digest(n + 8), SignerRef: signer}},
		})
		if err != nil {
			t.Fatal(err)
		}
		at := observed.Add(time.Duration(n-3) * time.Hour)
		binding, err := json.Marshal(releases.ReviewBinding{
			CandidateID: c.ID, DestinationRevisionID: "website", Targets: []string{target}, Channel: "stable", AuthorizationEpoch: 7,
			EvidenceSetDigest: sha("f"), PolicyDigest: sha("e"),
		})
		if err != nil {
			t.Fatal(err)
		}
		run(`INSERT INTO release_review_bindings(review_id,canonical_json,candidate_id,destination_revision_id,status,approved_at)
			VALUES(?,?,?,'website','approved',?)`, "review-"+id, string(binding), c.ID, at.Add(-time.Minute))
		run(`INSERT INTO releases(id,profile_id,git_commit_hash,artifact_digest,candidate_id,destination_revision_id,authorization_epoch,
			readiness_review_key,release_version,channel,status,published_at) VALUES(?,'p',?,?,?,'website',7,?,?,'stable','published',?)`,
			id, commit, c.ArtifactManifestDigest, c.ID, "review-"+id, v, at)
		run(`INSERT INTO release_platforms(release_id,platform,status) VALUES(?,?,'published')`, id, target)
		if err := repo.RecordPublicationReceipt(ctx, id, releases.PublicationReceipt{
			CandidateID: c.ID, DestinationRevisionID: "website", TargetID: target, ArtifactDigest: digest(n), DestinationObject: "website/" + v,
			Producer: "deployment-manager/website", ExternalReceipt: "publish-" + id, ObservedAt: at, Outcome: releases.ReceiptPublished,
		}); err != nil {
			t.Fatal(err)
		}
		return version{c.ID, commit, c.ArtifactManifestDigest}
	}
	previous := installed("previous", "1.0.0", "a", 1)
	current := installed("current", "1.1.0", "b", 2)
	run(`UPDATE releases SET status='pending' WHERE id='current'`)
	run(`INSERT INTO readiness_reviews(review_key,scenario,profile_id,candidate_commit,artifact_digest,targets_json,channel,policy_version,status,comparison_mode,
		predecessor_release_id,predecessor_commit,predecessor_artifact_digest,approved_at,approved_by,created_at,updated_at)
		VALUES('review-current','example','p',?,?,'["win-x64"]','stable',1,'approved','comparable','previous',?,?,CURRENT_TIMESTAMP,'test-only',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)`,
		current.commit, current.manifest, previous.commit, previous.manifest)
	run(`INSERT INTO readiness_review_release_bindings VALUES('review-current',?,'website',7,CURRENT_TIMESTAMP)`, current.candidateID)
	source, err := repo.GetCandidate(ctx, previous.candidateID)
	if err != nil {
		t.Fatal(err)
	}
	want, err := source.Candidate.WindowsPackageDigest(target, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	checkSource := func(valid bool) {
		t.Helper()
		got, err := repo.WindowsPromotionPredecessor(ctx, "current", target)
		if (err == nil) != valid || valid && got != want {
			t.Fatalf("unexpected staging predecessor %q, %v", got, err)
		}
	}
	checkSource(true)
	run(`UPDATE releases SET release_version='0.9.0' WHERE id='current'`)
	checkSource(false)
	run(`UPDATE releases SET release_version='1.1.0' WHERE id='current'`)
	run(`UPDATE readiness_review_release_bindings SET authorization_epoch=6`)
	checkSource(false)
	run(`UPDATE readiness_review_release_bindings SET authorization_epoch=7`)
	run(`UPDATE release_review_bindings SET revoked_at=CURRENT_TIMESTAMP WHERE review_id='review-current'`)
	checkSource(false)
	run(`UPDATE release_review_bindings SET revoked_at=NULL WHERE review_id='review-current'`)
	checkSource(true)
	run(`UPDATE releases SET status='superseded' WHERE id='previous'`)
	checkSource(false)
	run(`UPDATE releases SET status='published' WHERE id='current'`)
	run(`UPDATE readiness_reviews SET status='promoted'`)
	checkSource(false)
	download, err := desktopupdate.ElectronSHA512(digest(2))
	if err != nil {
		t.Fatal(err)
	}
	inventory := desktopupdate.WindowsInventory{
		Download: "sha512:" + download, Installer: sha("6"), InstallerBytes: 128, Executable: sha("b"), Uninstaller: sha("4"),
		Payload: sha("2"), Files: 5, Bytes: 512,
	}
	release, err := repo.Get(ctx, "current")
	if err != nil {
		t.Fatal(err)
	}
	receipt := releases.ClientUpdateReceipt{CandidateID: current.candidateID, TargetID: target, Producer: "scenario-to-desktop", ObservedAt: observed, Outcome: releases.ReceiptVerified,
		VerifiedVersion: "1.1.0", ExternalReceipt: "update:example:1.0.0:1.1.0:win-x64", PredecessorRef: sha("a"), SuccessorDigest: inventory.Installer,
		Windows: &releases.WindowsClientReadback{WindowsInventory: inventory, FromVersion: "1.0.0", SavedTask: sha("8"), ReopenedTask: sha("8")},
	}
	release.PublicationReceipts, err = repo.ListPublicationReceipts(ctx, release.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Website deep verification describes public downloads only.
	release.VerificationEvidence = []releases.VerificationItem{{Platform: target, Match: true, SHA512Match: true}}
	healthy := func(want bool) {
		t.Helper()
		h := releases.AssessHealth(release, time.Now().UTC())
		if !h.PublicationVerified || h.ClientUpdatesHealthy != want || (h.Status == "healthy") != want {
			t.Fatalf("want healthy=%v, got %+v", want, h)
		}
	}
	healthy(false)
	release.ClientUpdateReceipts = []releases.ClientUpdateReceipt{receipt}
	healthy(false)
	for name, change := range map[string]func(*releases.ClientUpdateReceipt){
		"missing":                func(r *releases.ClientUpdateReceipt) { r.Windows = nil },
		"version":                func(r *releases.ClientUpdateReceipt) { r.VerifiedVersion = "1.0.1" },
		"predecessor version":    func(r *releases.ClientUpdateReceipt) { r.Windows.FromVersion = "0.9.0" },
		"predecessor executable": func(r *releases.ClientUpdateReceipt) { r.PredecessorRef = inventory.Executable },
		"target alias":           func(r *releases.ClientUpdateReceipt) { r.TargetID = "windows-x64" },
		"target whitespace":      func(r *releases.ClientUpdateReceipt) { r.TargetID += " " },
		"owner":                  func(r *releases.ClientUpdateReceipt) { r.Producer = "test-genie" },
		"stale":                  func(r *releases.ClientUpdateReceipt) { r.ObservedAt = observed.Add(-2 * time.Hour) },
		"future":                 func(r *releases.ClientUpdateReceipt) { r.ObservedAt = observed.Add(time.Hour) },
		"installer":              func(r *releases.ClientUpdateReceipt) { r.SuccessorDigest = r.Windows.Download },
		"installer substitution": func(r *releases.ClientUpdateReceipt) { r.Windows.Installer = sha("7"); r.SuccessorDigest = sha("7") },
		"download":               func(r *releases.ClientUpdateReceipt) { r.Windows.Download = digest(1) },
		"payload":                func(r *releases.ClientUpdateReceipt) { r.Windows.Payload = r.Windows.Installer },
		"binary":                 func(r *releases.ClientUpdateReceipt) { r.Windows.Executable = sha("a") },
		"inventory":              func(r *releases.ClientUpdateReceipt) { r.Windows.Files++ },
		"substituted task":       func(r *releases.ClientUpdateReceipt) { r.Windows.ReopenedTask = sha("9") },
		"raw task":               func(r *releases.ClientUpdateReceipt) { r.Windows.ReopenedTask = "raw"; r.Windows.SavedTask = "raw" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := releases.ClientUpdateReceiptFromProto(receipt.Proto())
			change(&bad)
			if err := repo.RecordClientUpdateReceipt(ctx, release.ID, bad); err == nil {
				t.Fatal("accepted an unrelated Windows update")
			}
		})
	}
	for range 2 {
		if err := repo.RecordClientUpdateReceipt(ctx, release.ID, releases.ClientUpdateReceiptFromProto(receipt.Proto())); err != nil {
			t.Fatal(err)
		}
	}
	load := func() {
		t.Helper()
		updates, err := repo.ListClientUpdateReceipts(ctx, release.ID)
		if err != nil || len(updates) != 1 || !proto.Equal(updates[0].Proto(), receipt.Proto()) {
			t.Fatal(err, updates)
		}
		release.ClientUpdateReceipts = updates
	}
	load()
	healthy(true)
	release.ClientUpdateReceipts[0].Windows.Bytes++
	healthy(false)
	run(`UPDATE release_review_bindings SET revoked_at=CURRENT_TIMESTAMP WHERE review_id='review-current'`)
	load()
	healthy(false)
	run(`UPDATE release_review_bindings SET revoked_at=NULL WHERE review_id='review-current'`)
	run(`UPDATE readiness_review_release_bindings SET authorization_epoch=6`)
	load()
	healthy(false)
	if err := repo.RecordClientUpdateReceipt(ctx, release.ID, receipt); err == nil {
		t.Fatal("accepted obsolete authority")
	}
	run(`UPDATE readiness_review_release_bindings SET authorization_epoch=7`)
	run(`UPDATE release_publication_receipts SET artifact_digest=? WHERE release_id='current'`, digest(1))
	load()
	healthy(false)
}
