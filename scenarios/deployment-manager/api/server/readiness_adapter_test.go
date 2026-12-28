package server

import (
	"context"
	"testing"

	"deployment-manager/internal/modules"
	store "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/readiness"
	"deployment-manager/releases"
)

func TestPredecessorUsesLatestPublishedReleaseForExactTargetsAndChannel(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenSQLite(t)
	if err := modules.Initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := releases.NewSQLRepository(db)
	register := func(revision string) string {
		t.Helper()
		d, err := repo.RegisterDestinationRevision(ctx, releases.CloudDestinationRevision(revision, "demo", "production", "dep-production", "compute-manager:instance-9", "example.invalid"))
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	reviews := store.NewSQLRepository(db, "sqlite")
	id := cloudPreviewIdentity()
	id.Scenario, id.ProfileID, id.Channel, id.DestinationRevisionID = "demo", "p1", "stable", register("rev1")
	publishPredecessor(t, db, id)
	_, err := db.Exec(`
	INSERT INTO releases(id,profile_id,channel,status,git_commit_hash,artifact_digest,readiness_review_key,release_version,deployment_id,destination_revision_id)
	VALUES ('two','p1','stable','published','old2','sha256:newer',NULL,'2','west',NULL),
	       ('three','p1','stable','published','old3','sha256:newer',NULL,'3','dep-production',NULL),
	       ('four','p1','beta','published','old4','sha256:newer',NULL,'4','dep-production',NULL),
	       ('five','p1','stable','failed','old5','sha256:newer',NULL,'5','dep-production',NULL),
	       ('six','p1','stable','published','old6','sha256:newer',NULL,'6',NULL,NULL);
	INSERT INTO release_platforms(release_id,platform) SELECT id,'linux-x64' FROM releases WHERE id<>'previous';
	INSERT INTO release_platforms(release_id,platform) VALUES ('three','win-x64');
	`)
	if err != nil {
		t.Fatal(err)
	}
	// A busy sibling server must not hide the selected deployment.
	_, err = db.Exec(`WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<101)
	INSERT INTO releases(id,profile_id,status,git_commit_hash,release_version,deployment_id)
	SELECT 'west-'||n,'p1','published','newer','1','west' FROM seq;
	INSERT INTO release_platforms(release_id,platform) SELECT id,'linux-x64' FROM releases WHERE id LIKE 'west-%';`)
	if err != nil {
		t.Fatal(err)
	}
	resolver := readinessPredecessorResolver{releases: repo, reviews: reviews}
	id.DestinationRevisionID = register("rev2")
	preview, err := (existingCloudUpdatePreviewProducer{}).previewEvidence(id, findCloudUpdatePreviewCriterion(t), cloudPreviewFixture())
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolver.LatestDeployed(ctx, id, []readiness.EvidenceItem{preview})
	if err != nil || got == nil || got.ReleaseID != "previous" || got.PolicyVersion != id.PolicyVersion {
		t.Fatalf("predecessor=%+v err=%v", got, err)
	}
	if _, err := db.Exec("UPDATE readiness_reviews SET artifact_digest='sha256:other' WHERE candidate_commit='old'"); err != nil {
		t.Fatal(err)
	}
	if got, err = resolver.LatestDeployed(ctx, id, []readiness.EvidenceItem{preview}); err != nil || got == nil || got.PolicyVersion != 0 {
		t.Fatalf("mismatched history supplied a verified policy: %+v, %v", got, err)
	}
	id.DestinationRevisionID = ""
	got, err = resolver.LatestDeployed(ctx, id, nil)
	if err != nil || got == nil || got.ReleaseID != "six" {
		t.Fatalf("unbound predecessor=%+v err=%v", got, err)
	}
	id.DestinationRevisionID = "missing"
	if _, err := resolver.LatestDeployed(ctx, id, nil); err == nil {
		t.Fatal("unknown destination was treated as first release")
	}
}
