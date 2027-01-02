package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

func TestStartRecoversLostCloudReplyFromSQLite(t *testing.T) {
	db, repo := newAcquireSQLRepo(t)
	defer db.Close()
	ctx := context.Background()
	body := StartRequest{
		ReleaseVersion: "1.1.0", GitCommitHash: "commit", Channel: "stable", Platforms: []string{"linux-x64"},
		CandidateID: "signed", ArtifactDigest: "digest", DestinationRevisionID: "destination", AuthorizationEpoch: 2,
		ReadinessReviewKey: "review", IdempotencyKey: "same-request", CloudExistingDeploymentID: "east",
		CloudTargetID: "target", CloudReviewedPlanDigest: "plan",
	}
	orch := &mockOrch{}
	makeHandler := func() *Handler {
		return NewHandler(repo, newMockLPBSConfig(), nil, orch, nil).WithAuthorization(func(context.Context) error { return nil }).WithDurableOperations(true)
	}
	// The owner committed before the reply was lost. Retry through a new handler.
	rel, deploy := makeHandler().prepareRelease("prod", body, nil, "operator")
	_, err := db.Exec(`INSERT INTO releases(id,profile_id,git_commit_hash,artifact_digest,candidate_id,destination_revision_id,
 authorization_epoch,idempotency_key,readiness_review_key,release_version,channel,status)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,'published')`, rel.ID, rel.ProfileID, rel.GitCommitHash, rel.ArtifactDigest, rel.CandidateID, rel.DestinationRevisionID,
		rel.AuthorizationEpoch, rel.IdempotencyKey, rel.ReadinessReviewKey, rel.ReleaseVersion, rel.Channel)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO release_platforms(release_id,platform) VALUES(?,?)`, rel.ID, body.Platforms[0]); err != nil {
		t.Fatal(err)
	}
	snapshot, err := snapshotForDeployRequest(deploy)
	if err != nil {
		t.Fatal(err)
	}
	opID := operationIDForRelease(rel.ID)
	if err := repo.InsertOperation(ctx, &Operation{
		ID: opID, ReleaseID: rel.ID, ProfileID: rel.ProfileID, IdempotencyKey: body.IdempotencyKey,
		RequestSnapshot: snapshot, Status: OperationComplete,
	}); err != nil {
		t.Fatal(err)
	}
	retry := func(b StartRequest, want int) {
		t.Helper()
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/api/v1/profiles/prod/releases/start", bytes.NewReader(raw)), map[string]string{"id": rel.ProfileID})
		w := httptest.NewRecorder()
		makeHandler().Start(w, req)
		if w.Code != want {
			t.Errorf("status %d, want %d: %s", w.Code, want, w.Body.String())
			return
		}
		if want == http.StatusOK {
			var out struct {
				Operation string  `json:"operation_id"`
				Replay    bool    `json:"idempotent_replay"`
				Release   Release `json:"release"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Operation != opID || !out.Replay || out.Release.ID != rel.ID || !sameReleasePlatforms(out.Release.Platforms, body.Platforms) {
				t.Errorf("wrong replay response %s", w.Body.String())
			}
		}
	}
	retry(body, http.StatusOK)
	acquired, unlock, err := repo.AcquireProfileLock(ctx, rel.ProfileID)
	if err != nil || !acquired {
		t.Fatal(err)
	}
	retry(body, http.StatusOK)
	unlock()
	for _, change := range []func(*StartRequest){
		func(r *StartRequest) { r.Platforms = []string{"win-x64"} },
		func(r *StartRequest) { r.ReadinessReviewKey = "new-review" },
		func(r *StartRequest) { r.AuthorizationEpoch = 0 },
		func(r *StartRequest) { r.CloudExistingDeploymentID = "west" },
		func(r *StartRequest) { r.CloudTargetID = "other-target" },
		func(r *StartRequest) { r.CloudCandidateReleaseDigest = "unreviewed" },
	} {
		changed := body
		change(&changed)
		retry(changed, http.StatusConflict)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM release_operations").Scan(&count); err != nil || count != 1 || orch.called != 0 {
		t.Fatalf("operations=%d executions=%d err=%v", count, orch.called, err)
	}
}
func TestLaunchQueueFailureLeavesNoPartialRelease(t *testing.T) {
	db, repo := newAcquireSQLRepo(t)
	defer db.Close()
	ctx := context.Background()
	rel := &Release{ID: "one", ProfileID: "prod", Channel: "stable", GitCommitHash: "rev", ReleaseVersion: "1", IdempotencyKey: "same", Platforms: []ReleasePlatform{{Platform: "linux-x64"}}}
	snapshot, err := snapshotForDeployRequest(DeployRequest{ProfileID: rel.ProfileID, ReleaseID: rel.ID, IdempotencyKey: rel.IdempotencyKey})
	if err != nil {
		t.Fatal(err)
	}
	op := &Operation{ID: operationIDForRelease(rel.ID), ReleaseID: rel.ID, ProfileID: rel.ProfileID, IdempotencyKey: rel.IdempotencyKey, RequestSnapshot: snapshot}
	if _, err := db.Exec(`CREATE TRIGGER reject_queue BEFORE INSERT ON release_operations BEGIN SELECT RAISE(ABORT,'unavailable'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertWithOperation(ctx, rel, op); err == nil {
		t.Fatal("release committed without queue")
	}
	var rows int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM releases)+(SELECT count(*) FROM release_platforms)+(SELECT count(*) FROM release_operations)").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("partial launch rows=%d, err=%v", rows, err)
	}
	if _, err := db.Exec("DROP TRIGGER reject_queue"); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertWithOperation(ctx, rel, op); err != nil {
		t.Fatal(err)
	}
	found, err := repo.GetByIdempotencyKey(ctx, rel.ProfileID, rel.IdempotencyKey)
	if err != nil || found == nil || found.OperationID != op.ID || len(found.Platforms) != 1 {
		t.Fatalf("launch missing after retry: %+v err=%v", found, err)
	}
}
