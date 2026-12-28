package main

import (
	"context"
	"errors"
	"fmt"
	"landing-page-business-suite-api/internal/delivery"
	"testing"
)

func TestTrialConcurrentInstallsAndRecovery(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	const bundle = "trial-test"
	if _, err := db.Exec("INSERT INTO download_apps(bundle_key,app_key,name) VALUES($1,'demo','Demo')", bundle); err != nil {
		t.Fatal(err)
	}
	artifact := func(version string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(`INSERT INTO download_artifacts(bundle_key,app_key,bucket,object_key,platform,release_id,release_version,sha256,sha512,original_filename,size_bytes)
  VALUES($1,'demo','bucket',$2::text,'linux','release',$2::text,'checksum',$2::text,'Demo.AppImage',64) RETURNING id`, bundle, version).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stable, trial, fix := artifact("1.0.0"), artifact("1.1.0"), artifact("1.1.1")
	catalog := delivery.NewCatalogService(db)
	if _, err := catalog.PromoteChannel(ctx, delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: "demo", VariantKey: "default", ArtifactIDs: map[string]int64{"linux": stable}}); err != nil {
		t.Fatal(err)
	}
	checkCandidate := func(version, state string, eligible bool) {
		t.Helper()
		summary, _, err := catalog.Trial(ctx, bundle, delivery.TrialRequest{App: "demo", Platform: "linux", CandidateVersion: &version}, nil)
		c := summary.Candidate
		if err != nil || summary.State != state || c == nil || c.Version != version || c.Eligible != eligible || (c.Reason == "") != eligible {
			t.Fatalf("version %q: state %s, candidate %+v, error %v", version, summary.State, c, err)
		}
	}
	checkCandidate("1.0.0", "none", false)
	checkCandidate("1.1.0", "none", true)
	req := delivery.TrialRequest{App: "demo", Platform: "linux", Action: "start", ReleaseID: "release", Revision: 1, Version: "1.1.0", Compatibility: "compatible"}
	if _, _, err := catalog.Trial(ctx, bundle, req, nil); err == nil {
		t.Fatal("missing digest accepted")
	}
	req.SHA512 = req.Version
	if _, _, err := catalog.Trial(ctx, bundle, req, nil); err != nil {
		t.Fatal(err)
	}
	checkCandidate("1.1.1", "testing", false)
	read := delivery.TrialRequest{App: "demo", Platform: "linux"}
	member := func(n int, event string, id int64) bool {
		_, o, err := catalog.Trial(ctx, bundle, read, &delivery.TrialVisit{Token: fmt.Sprintf("%064x", n), Event: event, Version: "1.0.0", ArtifactID: id})
		if err != nil {
			t.Error(err)
		}
		return o != nil
	}
	results := make(chan int, 20)
	for i := 1; i <= 20; i++ {
		go func(n int) {
			if member(n, "offer", 0) {
				results <- n
			} else {
				results <- 0
			}
		}(i)
	}
	admitted := map[int]bool{}
	for i := 0; i < 20; i++ {
		if n := <-results; n > 0 {
			admitted[n] = true
		}
	}
	if len(admitted) != 10 {
		t.Fatal(admitted)
	}
	for i := range admitted {
		if !member(i, "applying", trial) || !member(i, "failed", trial) || member(i, "offer", 0) {
			t.Fatal("failure did not stop offers")
		}
		break
	}
	checkCandidate("1.1.0", "stopped", false)
	checkCandidate("1.1.1", "stopped", true)
	if summary, _, err := catalog.Trial(ctx, bundle, read, nil); err != nil || summary.Candidate != nil || summary.StopCause != "launch_failed" || summary.StableVersion != "1.0.0" || summary.Failed != 1 {
		t.Fatal(summary, err)
	}
	revision := int64(1)
	promote := func(id int64) error {
		_, err := catalog.PromoteChannel(ctx, delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: "demo", VariantKey: "default", ExpectedRevision: revision, ArtifactIDs: map[string]int64{"linux": id}})
		return err
	}
	if promote(trial) == nil {
		t.Fatal("stopped artifact reached stable")
	}
	if err := promote(fix); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("repair bypassed the original group after a failed launch", err)
	}
	// Republishing the same stable file must preserve the stopped group.
	if err := promote(stable); err != nil {
		t.Fatal(err)
	}
	revision++
	if status, _, err := catalog.Trial(ctx, bundle, read, nil); err != nil || status.State != "stopped" || status.ArtifactID != trial || status.Revision != revision || status.Admitted != 10 {
		t.Fatal("lost stopped trial on stable refresh", status, err)
	}
	if err := promote(trial); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("stable refresh bypassed the stopped trial", err)
	}
	req.Revision = revision
	req.Action = "repair"
	req.ExpectedID = trial
	req.Version = "1.1.1"
	req.SHA512 = req.Version
	if _, _, err := catalog.Trial(ctx, bundle, req, nil); err != nil {
		t.Fatal(err)
	}
	untried := artifact("1.1.2")
	if err := promote(untried); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("new file displaced the original repair group", err)
	}
	for i := 1; i <= 20; i++ {
		if member(i, "offer", 0) != admitted[i] {
			t.Fatal("cohort changed")
		}
		if admitted[i] && (!member(i, "applying", fix) || !member(i, "opened", fix)) {
			t.Fatal("missing launch")
		}
	}
	if status, _, err := catalog.Trial(ctx, bundle, read, nil); err != nil || status.State != "ready" || status.Opened != 10 || status.StopCause != "" || status.StableVersion != "1.0.0" {
		t.Fatal(status, err)
	}
	if a, err := catalog.GetAssetByVariant(bundle, "demo", "linux", "default"); err != nil || *a.ArtifactID != stable {
		t.Fatal(a, err)
	}
	if promote(trial) == nil {
		t.Fatal("repaired trial re-enabled the failed version")
	}
	if err := promote(untried); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("another file inherited the repair result", err)
	}
	// A fresh authorization stages a distinct row. The version alone
	// cannot transfer the group's successful launch evidence.
	restage := func(key, hash string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(`INSERT INTO download_artifacts(bundle_key,app_key,bucket,object_key,platform,release_id,release_version,sha256,sha512,original_filename,size_bytes)
        VALUES($1,'demo','bucket',$2,'linux',$2,'1.1.1','checksum',$3,'Demo.AppImage',64) RETURNING id`, bundle, key, hash).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if err := promote(restage("changed", "different")); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("same version with different bytes passed", err)
	}
	if err := promote(restage("wider", req.SHA512)); err != nil {
		t.Fatal(err)
	}
	if status, _, err := catalog.Trial(ctx, bundle, read, nil); err != nil || status.State != "none" || status.Revision != revision+1 {
		t.Fatal(status, err)
	}

	revision++
	if err := promote(trial); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("promotion of the repair erased the original failure", err)
	}
	if err := promote(stable); err != nil {
		t.Fatal("earlier stable file unavailable for recovery", err)
	}
	revision++
	req.Action = "start"
	req.Revision = revision
	req.ExpectedID = 0
	req.Version = "1.1.0"
	req.SHA512 = req.Version
	checkCandidate("1.1.0", "none", false)
	if _, _, err := catalog.Trial(ctx, bundle, req, nil); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("failed trial restarted after rollback", err)
	}

	// A newer authorized release can supersede an incomplete trial. Its
	// predecessor must still be ineligible for direct promotion afterwards.
	unfinished, newer := artifact("1.2.0"), artifact("1.3.0")
	req.Version = "1.2.0"
	req.SHA512 = req.Version
	if _, _, err := catalog.Trial(ctx, bundle, req, nil); err != nil {
		t.Fatal(err)
	}
	if !member(1, "offer", 0) {
		t.Fatal("no trial offer")
	}
	if err := promote(newer); err != nil {
		t.Fatal(err)
	}
	revision++
	if err := promote(unfinished); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("superseded trial reached stable", err)
	}
	var groups int
	if err := db.QueryRow("SELECT count(*) FROM download_update_trials WHERE bundle_key=$1", bundle).Scan(&groups); err != nil || groups != 0 {
		t.Fatal("retired group still stored", groups, err)
	}

	// Legacy heads retained one stale JSON record. Startup can recover an
	// explicit stop without reactivating its group or duplicating exclusions.
	legacy := artifact("1.2.1")
	if _, err := db.Exec(`INSERT INTO download_update_trials(bundle_key,app_key,variant_key,platform,revision,trial)
 VALUES($1,'demo','default','linux',$2,'{"Offer":{"Version":"1.2.1"},"Reason":"Launch failed"}')`, bundle, revision-1); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := db.Exec(delivery.Schema()); err != nil {
			t.Fatal(err)
		}
	}
	if err := promote(legacy); !errors.Is(err, delivery.ErrTrialConflict) {
		t.Fatal("legacy failure lost on upgrade", err)
	}
}
