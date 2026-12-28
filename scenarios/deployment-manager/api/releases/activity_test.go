package releases_test

import (
	"context"
	"testing"

	"deployment-manager/internal/modules"
	"deployment-manager/internal/testutil"
	"deployment-manager/releases"
)

func TestOutstandingDoesNotLoseUncertainReleasesOrConflateReviewChannels(t *testing.T) {
	db := testutil.OpenSQLite(t)
	ctx := context.Background()
	if err := modules.Initialize(ctx, db); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`
 INSERT INTO profiles(id,name,scenario) VALUES ('p','Aquila','web-console');
 INSERT INTO releases(id,profile_id,release_version,git_commit_hash) VALUES ('old','p','1','aaa'),('new','p','2','bbb'),('hotfix','p','3','ccc');
 INSERT INTO release_operations(id,release_id,profile_id,status) VALUES ('1','old','p','ambiguous'),('2','new','p','failed'),('3','hotfix','p','complete');
 INSERT INTO readiness_reviews(review_key,scenario,profile_id,candidate_commit,artifact_digest,targets_json,channel,policy_version,status,comparison_mode,created_at,updated_at) VALUES
 ('a','web-console','p','a','digest','["linux"]','stable',2,'blocked','first_release',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('b','web-console','p','b','digest','["linux"]','stable',2,'approved','first_release',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('c','wrong-app','p','c','digest','["linux"]','stable',2,'blocked','first_release',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP),
 ('d','web-console','p','d','digest','["linux"]','preview',2,'agent_review','first_release',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
 `)
	if err != nil {
		t.Fatal(err)
	}
	items, err := releases.NewSQLRepository(db).Outstanding(ctx)
	if err != nil || len(items) != 2 || items[0].ID != "1" || items[0].Release != "old" || items[1].ID != "d" || items[1].Updated.IsZero() {
		t.Fatalf("outstanding: %+v, %v", items, err)
	}
}
