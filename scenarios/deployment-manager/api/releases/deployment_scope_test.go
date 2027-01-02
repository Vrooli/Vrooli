package releases_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"
	"time"

	"deployment-manager/internal/modules"
	reviewdb "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/releases"
)

// The replacement for east has a different revision but the same owner.
func deploymentFixture(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.OpenSQLite(t)
	if err := modules.Initialize(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
 INSERT INTO profiles(id,name,scenario) VALUES ('p','Production','landing-page-business-suite');
 INSERT INTO release_destination_revisions(destination_revision_id,canonical_json) VALUES
 ('a','{"kind":"cloud","destination_id":"east"}'), ('b','{"kind":"cloud","destination_id":"west"}'),
 ('a2','{"kind":"cloud","destination_id":"east","configuration_digest":"new"}'),
 ('new','{"kind":"cloud-provision","destination_id":"region"}');
 INSERT INTO releases(id,profile_id,release_version,git_commit_hash,destination_revision_id,deployment_id,readiness_review_key,status) VALUES
 ('ra','p','1','aaa','a',NULL,'one','published'),
 ('rb','p','2','bbb','b','west','two','published'),
 ('ra2','p','3','ccc','a2','east','three','published');
 INSERT INTO readiness_reviews(review_key,scenario,profile_id,candidate_commit,artifact_digest,targets_json,channel,policy_version,status,comparison_mode,created_at,updated_at)
 SELECT readiness_review_key,'landing-page-business-suite','p',git_commit_hash,'digest','["linux-x64"]','stable',2,'blocked','first_release',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP FROM releases;
 INSERT INTO readiness_review_release_bindings(review_key,candidate_id,destination_revision_id,authorization_epoch,created_at)
 SELECT readiness_review_key,'candidate',destination_revision_id,1,CURRENT_TIMESTAMP FROM releases;
 `); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestCloudDeploymentScopeActivity(t *testing.T) {
	db := deploymentFixture(t)
	if _, err := db.Exec(`
 DELETE FROM readiness_reviews WHERE review_key='three';
 UPDATE readiness_reviews SET status='approved' WHERE review_key='two';
 INSERT INTO release_operations(id,release_id,profile_id,status) VALUES ('op1','ra','p','failed'),('op2','rb','p','completed');
 `); err != nil {
		t.Fatal(err)
	}
	repo := releases.NewSQLRepository(db)
	assertIDs := func(want ...string) {
		t.Helper()
		items, err := repo.Outstanding(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, item := range items {
			if item.Deployment != "east" {
				t.Errorf("wrong server for %s: %s", item.ID, item.Deployment)
			}
			got = append(got, item.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("activity %v, want %v", got, want)
		}
	}
	assertIDs("one", "op1")
	if _, err := db.Exec(`INSERT INTO release_operations(id,release_id,profile_id,status) VALUES ('op3','ra2','p','completed')`); err != nil {
		t.Fatal(err)
	}
	assertIDs("one")
}

func TestCloudDeploymentScopeSupersession(t *testing.T) {
	db := deploymentFixture(t)
	ctx := context.Background()
	if _, err := db.Exec(`UPDATE readiness_reviews SET status=CASE WHEN review_key='three' THEN 'approved' ELSE 'promoted' END`); err != nil {
		t.Fatal(err)
	}
	if err := reviewdb.NewSQLRepository(db, "sqlite").MarkPromoted(ctx, "three", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := releases.NewSQLRepository(db).MarkSuperseded(ctx, "p", "stable", "ra2"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ id, release, review string }{
		{"ra", "superseded", "superseded"}, {"rb", "published", "promoted"}, {"ra2", "published", "promoted"},
	} {
		var release, review string
		if err := db.QueryRow(`SELECT r.status,v.status FROM releases r JOIN readiness_reviews v ON r.readiness_review_key=v.review_key WHERE r.id=?`, test.id).Scan(&release, &review); err != nil {
			t.Fatal(err)
		}
		if release != test.release || review != test.review {
			t.Errorf("%s got %s/%s, want %s/%s", test.id, release, review, test.release, test.review)
		}
	}
}

// An unassigned order cannot replace a deployment. Once a verified receipt
// supplies an ID, future revisions of that server can replace the first order.
func TestCloudDeploymentScopeFirstOrder(t *testing.T) {
	db := deploymentFixture(t)
	ctx := context.Background()
	if _, err := db.Exec(`
 UPDATE releases SET destination_revision_id='new' WHERE id='ra';
 UPDATE readiness_review_release_bindings SET destination_revision_id='new' WHERE review_key='one';
 UPDATE readiness_reviews SET status='approved' WHERE review_key<>'one';
 INSERT INTO release_operations(id,release_id,profile_id,status) VALUES ('1','ra','p','failed'),('2','ra2','p','complete');
 `); err != nil {
		t.Fatal(err)
	}
	repo := releases.NewSQLRepository(db)
	before, err := repo.Outstanding(ctx)
	if err != nil || len(before) != 2 {
		t.Fatalf("unassigned order lost: %+v, %v", before, err)
	}
	if err := repo.SetDeploymentID(ctx, "ra", "east"); err != nil {
		t.Fatal(err)
	}
	after, err := repo.Outstanding(ctx)
	if err != nil || len(after) != 0 {
		t.Fatalf("assigned order still outstanding: %+v, %v", after, err)
	}
}
