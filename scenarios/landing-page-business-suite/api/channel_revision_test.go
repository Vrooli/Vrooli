package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"landing-page-business-suite-api/internal/delivery"
)

// Generic promotion, withdrawal and recovery use Linux artifacts. Windows
// has an additional immutable installer contract and forbids generic rollback.
// Check its rejection here and its exact predecessor in internal/delivery.
func TestWindowsChannelRefusesUnboundInstaller(t *testing.T) {
	catalog := delivery.NewCatalogService(setupTestDB(t))
	_, err := catalog.PromoteChannel(t.Context(), delivery.ChannelPromotionRequest{
		BundleKey: "private", AppKey: "desktop", VariantKey: "default", ArtifactIDs: map[string]int64{"windows": 42},
	})
	if err == nil || !strings.Contains(err.Error(), "approved successor and predecessor") {
		t.Fatalf("unbound Windows installer: %v", err)
	}
}

func TestChannelPromotionUsesPredecessorCASAndRetainsHistory(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_revision_bundle", "desktop", "stable"
	_, err := db.Exec(`
		INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')
	`, bundle, app)
	if err != nil {
		t.Fatalf("insert app: %v", err)
	}

	artifactID := func(platform, version string) int64 {
		t.Helper()
		var id int64
		err := db.QueryRow(`
			INSERT INTO download_artifacts
				(bundle_key, app_key, provider, bucket, object_key, etag, size_bytes, sha512, platform, release_version, sha256)
			VALUES ($1,$2,'s3','bucket',$3,$4,10,$5,$6,$7,$8)
			RETURNING id
		`, bundle, app, "releases/"+version+"/"+platform, version+"-etag", version+"-digest", platform, version, strings.Repeat("a", 64)).Scan(&id)
		if err != nil {
			t.Fatalf("insert artifact: %v", err)
		}
		return id
	}
	first := artifactID("linux", "1.0.0")
	second := artifactID("linux", "2.0.0")
	_, err = db.Exec(`
		INSERT INTO download_assets
			(bundle_key, app_key, platform, variant_key, artifact_source, artifact_id, release_version, release_notes, checksum)
		VALUES ($1,$2,'linux',$3,'managed',$4,'1.0.0','', '')
	`, bundle, app, variant, first)
	if err != nil {
		t.Fatalf("insert asset: %v", err)
	}

	catalog := delivery.NewCatalogService(db)
	firstRevision, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{
		BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 0,
		ArtifactIDs: map[string]int64{"linux": first},
	})
	if err != nil {
		t.Fatalf("first promotion: %v", err)
	}
	assertHead := func(id int64, version string) {
		t.Helper()
		head, err := catalog.GetChannelHead(bundle, app, variant)
		if err != nil || head == nil || head.ArtifactIDs["linux"] != id || head.ArtifactVersions["linux"] != version {
			t.Fatalf("expected linux artifact %d at %s, got %+v, %v", id, version, head, err)
		}
	}
	assertHead(first, "1.0.0")
	if firstRevision.Revision != 1 || firstRevision.PredecessorRevision != 0 {
		t.Fatalf("unexpected first revision: %+v", firstRevision)
	}

	if _, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{
		BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 0,
		ArtifactIDs: map[string]int64{"linux": second},
	}); !errors.Is(err, delivery.ErrChannelRevisionConflict) {
		t.Fatalf("expected stale promotion conflict, got %v", err)
	}

	secondRevision, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{
		BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 1,
		ArtifactIDs: map[string]int64{"linux": second},
	})
	if err != nil {
		t.Fatalf("second promotion: %v", err)
	}
	assertHead(second, "2.0.0")
	if secondRevision.Revision != 2 || secondRevision.PredecessorRevision != 1 {
		t.Fatalf("unexpected second revision: %+v", secondRevision)
	}

	asset, err := catalog.GetAssetByVariant(bundle, app, "linux", variant)
	if err != nil {
		t.Fatalf("get promoted asset: %v", err)
	}
	if asset.ArtifactID == nil || *asset.ArtifactID != second {
		t.Fatalf("lookup did not consume channel head: %+v", asset.ArtifactID)
	}

	var revisionCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM download_channel_revisions WHERE bundle_key = $1`, bundle).Scan(&revisionCount); err != nil {
		t.Fatalf("count revisions: %v", err)
	}
	if revisionCount != 2 {
		t.Fatalf("expected immutable revision history, got %d rows", revisionCount)
	}

	var current int64
	if err := db.QueryRow(`SELECT current_revision FROM download_channel_heads WHERE bundle_key = $1`, bundle).Scan(&current); err != nil {
		t.Fatalf("read channel head: %v", err)
	}
	if current != 2 {
		t.Fatalf("current revision=%d, want 2", current)
	}

	// A stale reference must never expose another app's version.
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,'other','Other')`, bundle); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE download_artifacts SET app_key='other' WHERE id=$1`, second); err != nil {
		t.Fatal(err)
	}
	head, err := catalog.GetChannelHead(bundle, app, variant)
	if err != nil || head == nil || head.ArtifactIDs["linux"] != second || head.ArtifactVersions == nil || len(head.ArtifactVersions) != 0 {
		t.Fatalf("expected retained IDs and empty version map for mismatched ownership, got %+v, %v", head, err)
	}
}

func TestChannelPromotionRejectsArtifactWithoutSHA512Identity(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_missing_digest_bundle", "desktop", "stable"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	var artifactID int64
	if err := db.QueryRow(`
		INSERT INTO download_artifacts (bundle_key, app_key, provider, bucket, object_key, platform, release_version)
		VALUES ($1,$2,'s3','bucket','missing-digest.zip','linux','1.0.0') RETURNING id
	`, bundle, app).Scan(&artifactID); err != nil {
		t.Fatalf("insert artifact: %v", err)
	}

	_, err := delivery.NewCatalogService(db).PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{
		BundleKey: bundle, AppKey: app, VariantKey: variant, ArtifactIDs: map[string]int64{"linux": artifactID},
	})
	if err == nil || !strings.Contains(err.Error(), "sha512 identity") {
		t.Fatalf("expected missing SHA512 refusal, got %v", err)
	}
}

func TestChannelPromotionRejectsArtifactWithoutSHA256Checksum(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_missing_sha256_bundle", "desktop", "stable"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	var artifactID int64
	if err := db.QueryRow(`INSERT INTO download_artifacts (bundle_key, app_key, provider, bucket, object_key, sha512, platform, release_version) VALUES ($1,$2,'s3','bucket','missing-sha256.zip','sha512-digest','linux','1.0.0') RETURNING id`, bundle, app).Scan(&artifactID); err != nil {
		t.Fatalf("insert artifact: %v", err)
	}
	_, err := delivery.NewCatalogService(db).PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ArtifactIDs: map[string]int64{"linux": artifactID}})
	if err == nil || !strings.Contains(err.Error(), "sha256 checksum identity") {
		t.Fatalf("expected missing SHA256 refusal, got %v", err)
	}
}

func TestChannelPromotionRejectsArtifactOwnedByDifferentApp(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_cross_app_bundle", "desktop", "stable"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	var artifactID int64
	if err := db.QueryRow(`INSERT INTO download_artifacts (bundle_key, app_key, provider, bucket, object_key, sha256, sha512, platform, release_version) VALUES ($1,'other','s3','bucket','other-app.zip',$2,'sha512-digest','linux','1.0.0') RETURNING id`, bundle, strings.Repeat("f", 64)).Scan(&artifactID); err != nil {
		t.Fatalf("insert artifact: %v", err)
	}
	_, err := delivery.NewCatalogService(db).PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ArtifactIDs: map[string]int64{"linux": artifactID}})
	if err == nil || !strings.Contains(err.Error(), `app_key "other" does not match "desktop"`) {
		t.Fatalf("expected cross-app refusal, got %v", err)
	}
}

func TestReleaseBoundChannelPromotionRequiresMatchingArtifactIdentity(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_release_identity_bundle", "desktop", "stable"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	var artifactID int64
	if err := db.QueryRow(`
		INSERT INTO download_artifacts
			(bundle_key, app_key, provider, bucket, object_key, release_id, sha512, platform, release_version, metadata, sha256)
		VALUES ($1,$2,'s3','bucket','release.zip','release-1','digest','linux','1.0.0',$3::jsonb,$4)
		RETURNING id
	`, bundle, app, `{"requires_entitlement":true,"bundle_key":"channel_release_identity_bundle","app_key":"desktop","release_id":"release-1","artifact_manifest_digest":"sha256:manifest","candidate_id":"candidate-1","destination_revision_id":"destination-1","authorization_epoch":7,"readiness_review_key":"review-1"}`, strings.Repeat("b", 64)).Scan(&artifactID); err != nil {
		t.Fatalf("insert artifact: %v", err)
	}
	catalog := delivery.NewCatalogService(db)
	baseRequest := delivery.ChannelPromotionRequest{
		BundleKey: bundle, AppKey: app, VariantKey: variant, ReleaseID: "release-1",
		ArtifactManifestDigest: "sha256:manifest", DestinationRevisionID: "destination-1",
		AuthorizationEpoch: 7, ReadinessReviewKey: "review-1",
		ArtifactIDs: map[string]int64{"linux": artifactID},
	}
	baseRequest.CandidateID = "candidate-2"
	if _, err := catalog.PromoteChannel(context.Background(), baseRequest); err == nil || !strings.Contains(err.Error(), "candidate_id mismatch") {
		t.Fatalf("expected candidate identity refusal, got %v", err)
	}
	baseRequest.CandidateID = "candidate-1"
	if _, err := db.Exec(`UPDATE download_artifacts SET release_id = 'release-2' WHERE id = $1`, artifactID); err != nil {
		t.Fatalf("mutate stored release identity: %v", err)
	}
	if _, err := catalog.PromoteChannel(context.Background(), baseRequest); err == nil || !strings.Contains(err.Error(), "release_id") {
		t.Fatalf("expected release column identity refusal, got %v", err)
	}
	if _, err := db.Exec(`UPDATE download_artifacts SET release_id = 'release-1' WHERE id = $1`, artifactID); err != nil {
		t.Fatalf("restore stored release identity: %v", err)
	}
	free := false
	baseRequest.RequiresEntitlement = &free
	if _, err := catalog.PromoteChannel(t.Context(), baseRequest); err == nil || !strings.Contains(err.Error(), "requires entitlement") {
		t.Fatalf("paid build accepted as free: %v", err)
	}
	baseRequest.RequiresEntitlement = nil
	if revision, err := catalog.PromoteChannel(context.Background(), baseRequest); err != nil || revision.Revision != 1 || revision.PredecessorRevision != 0 || revision.ReleaseID != "release-1" || revision.CandidateID != "candidate-1" || revision.DestinationRevisionID != "destination-1" || revision.AuthorizationEpoch != 7 || revision.ReadinessReviewKey != "review-1" {
		t.Fatalf("matching release identity promotion = %#v, err=%v", revision, err)
	}
	asset, err := catalog.GetAssetByVariant(bundle, app, "linux", variant)
	if err != nil || !asset.RequiresEntitlement {
		t.Fatalf("lost staged entitlement policy %+v err %v", asset, err)
	}

}

func TestChannelHaltBindsToCurrentRevisionAndStopsOffers(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_halt_bundle", "desktop", "default"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatalf("insert app: %v", err)
	}
	artifactID := int64(0)
	if err := db.QueryRow(`
		INSERT INTO download_artifacts (bundle_key, app_key, provider, bucket, object_key, sha512, platform, release_version, sha256)
		VALUES ($1,$2,'s3','bucket','halt.zip','digest','linux','1.0.0',$3) RETURNING id
	`, bundle, app, strings.Repeat("c", 64)).Scan(&artifactID); err != nil {
		t.Fatalf("insert artifact: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO download_assets (bundle_key, app_key, platform, variant_key, artifact_source, artifact_id, release_version)
		VALUES ($1,$2,'linux',$3,'managed',$4,'1.0.0')
	`, bundle, app, variant, artifactID); err != nil {
		t.Fatalf("insert asset: %v", err)
	}
	catalog := delivery.NewCatalogService(db)
	paid := true
	if _, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ReleaseNotes: "New: safer upload", RequiresEntitlement: &paid, ArtifactIDs: map[string]int64{"linux": artifactID}}); err != nil {
		t.Fatalf("promote channel: %v", err)
	}
	asset, err := catalog.GetAsset(bundle, app, "linux")
	if err != nil || asset.ReleaseNotes != "New: safer upload" || !asset.RequiresEntitlement {
		t.Fatalf("unexpected promotion: %+v %v", asset, err)
	}
	halt, err := catalog.SetChannelHalt(context.Background(), delivery.ChannelHaltRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 1, Halted: true, Reason: "verified regression"})
	if err != nil {
		t.Fatalf("halt channel: %v", err)
	}
	if !halt.Halted || halt.Revision != 1 {
		t.Fatalf("unexpected halt: %+v", halt)
	}
	halted, err := catalog.IsChannelHalted(bundle, app, variant)
	if err != nil || !halted {
		t.Fatalf("halt state=%t err=%v", halted, err)
	}
	if _, err := catalog.SetChannelHalt(context.Background(), delivery.ChannelHaltRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 0, Halted: false}); !errors.Is(err, delivery.ErrChannelRevisionConflict) {
		t.Fatalf("expected stale resume conflict, got %v", err)
	}
	if channels, err := catalog.ListChannels(bundle, app); err != nil {
		t.Fatalf("list channels: %v", err)
	} else if len(channels) != 0 {
		t.Fatalf("halted channel remained discoverable: %+v", channels)
	}
	if _, err := catalog.GetAsset(bundle, app, "linux"); !errors.Is(err, delivery.ErrAssetNotFound) {
		t.Fatalf("halted button: %v", err)
	}
	if _, err := catalog.GetAssetByIDContext(t.Context(), bundle, app, "linux", asset.ID); !errors.Is(err, delivery.ErrAssetNotFound) {
		t.Fatalf("halted exact ID: %v", err)
	}
	if resumed, err := catalog.SetChannelHalt(t.Context(), delivery.ChannelHaltRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 1}); err != nil || resumed.Halted || resumed.Outcome != "resumed" {
		t.Fatalf("resume: %+v %v", resumed, err)
	}
	if got, err := catalog.GetAsset(bundle, app, "linux"); err != nil || !got.RequiresEntitlement || got.ID != asset.ID {
		t.Fatalf("unexpected reopened asset: %+v %v", got, err)
	}

	accounts := NewAccountService(db, newTestPlanService(t, bundle))
	auth := delivery.NewDownloadAuthorizer(catalog, accounts, bundle)
	seed := func(user, status string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO subscriptions (subscription_id,customer_email,status,bundle_key,plan_tier,price_id) VALUES ($1,$1,$2,$3,'pro','price_test')`, user, status, bundle); err != nil {
			t.Fatal(err)
		}
	}
	seed("buyer@example.invalid", "active")
	seed("expired@example.invalid", "canceled")
	withdraw := func() {
		t.Helper()
		got, err := catalog.RecoverChannel(t.Context(), delivery.ChannelRecoveryRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 1, Action: "withdraw", Reason: "end new sales"})
		if err != nil || got.Outcome != "withdrawn" {
			t.Fatalf("withdrawal: %+v %v", got, err)
		}
	}
	withdraw()
	seed("late@example.invalid", "active")
	withdraw()
	head, err := catalog.GetChannelHead(bundle, app, variant)
	if err != nil || !head.Halted || !head.Withdrawn {
		t.Fatalf("head: %+v %v", head, err)
	}
	for _, user := range []string{"", "late@example.invalid", "expired@example.invalid", "buyer@example.invalid"} {
		for _, exact := range []bool{false, true} {
			var selected *delivery.Asset
			if exact {
				selected, err = auth.AuthorizeSelected(t.Context(), app, "linux", user, asset.ID)
			} else {
				selected, err = auth.Authorize(t.Context(), app, "linux", user)
			}
			if user == "buyer@example.invalid" {
				if err != nil || selected.ID != asset.ID {
					t.Fatalf("retained installer for %q exact %v: %v", user, exact, err)
				}
			} else if !errors.Is(err, delivery.ErrAssetNotFound) {
				t.Fatalf("unexpected withdrawal access for %q exact %v: %v", user, exact, err)
			}
		}
	}
	if _, err := catalog.SetChannelHalt(t.Context(), delivery.ChannelHaltRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 1, Halted: true, Reason: "installer unsafe"}); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authorize(t.Context(), app, "linux", "buyer@example.invalid"); !errors.Is(err, delivery.ErrAssetNotFound) {
		t.Fatalf("halt offered unsafe redownload: %v", err)
	}

}

func TestChannelRecoveryBindsPredecessorAndRefusesUnsafeRollback(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_recovery_bundle", "desktop", "stable"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatal(err)
	}
	artifact := func(name, version string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(`INSERT INTO download_artifacts (bundle_key, app_key, provider, bucket, object_key, sha512, platform, release_version, sha256) VALUES ($1,$2,'s3','bucket',$3,$4,'linux',$5,$6) RETURNING id`, bundle, app, name, name+"-digest", version, strings.Repeat("d", 64)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second, repair := artifact("first.zip", "1.0.0"), artifact("second.zip", "2.0.0"), artifact("repair.zip", "2.0.1")
	if _, err := db.Exec(`INSERT INTO download_assets (bundle_key, app_key, platform, variant_key, artifact_source, artifact_id, release_version) VALUES ($1,$2,'linux',$3,'managed',$4,'1.0.0')`, bundle, app, variant, first); err != nil {
		t.Fatal(err)
	}
	catalog := delivery.NewCatalogService(db)
	if _, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ArtifactIDs: map[string]int64{"linux": first}}); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 1, ArtifactIDs: map[string]int64{"linux": second}}); err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.RecoverChannel(context.Background(), delivery.ChannelRecoveryRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 2, ExpectedPredecessor: 1, Action: "rollback", DataCompatibility: "incompatible", Reason: "migration pending"}); err == nil {
		t.Fatal("unsafe rollback was accepted")
	}
	recovery, err := catalog.RecoverChannel(context.Background(), delivery.ChannelRecoveryRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 2, ExpectedPredecessor: 1, Action: "rollback", DataCompatibility: "compatible", Reason: "verified compatible schema"})
	if err != nil || recovery.Outcome != "rolled_back" || recovery.PredecessorRevision != 2 {
		t.Fatalf("rollback = %#v err=%v", recovery, err)
	}
	if _, err := catalog.RecoverChannel(context.Background(), delivery.ChannelRecoveryRequest{BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: recovery.Revision, Action: "forward_repair", DataCompatibility: "compatible", ArtifactIDs: map[string]int64{"linux": repair}, Reason: "forward migration repair"}); err != nil {
		t.Fatalf("forward repair: %v", err)
	}
}

func TestChannelPromotionNormalizesArchitectureQualifiedTargets(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_platform_projection_bundle", "desktop", "stable"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatal(err)
	}
	var artifactID int64
	if err := db.QueryRow(`
		INSERT INTO download_artifacts
			(bundle_key, app_key, provider, bucket, object_key, sha512, platform, release_version, metadata, sha256)
		VALUES ($1,$2,'s3','bucket','releases/1.0.0/web-console-x64','digest','linux','1.0.0',$3::jsonb,$4)
		RETURNING id
	`, bundle, app, `{"platform":"linux","architecture":"amd64","target_id":"linux-x64"}`, strings.Repeat("e", 64)).Scan(&artifactID); err != nil {
		t.Fatal(err)
	}
	catalog := delivery.NewCatalogService(db)
	if _, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{
		BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 0,
		ArtifactIDs: map[string]int64{"linux-x64": artifactID},
	}); err != nil {
		t.Fatalf("promote architecture-qualified target: %v", err)
	}

	// The catalog is operating-system scoped: the stored platform must be the
	// canonical OS key, and an OS-addressed lookup must resolve it.
	asset, err := catalog.GetAssetByVariant(bundle, app, "linux", variant)
	if err != nil {
		t.Fatalf("lookup by canonical platform: %v", err)
	}
	if asset.Platform != "linux" {
		t.Fatalf("stored platform = %q, want linux", asset.Platform)
	}
	if asset.ArtifactID == nil || *asset.ArtifactID != artifactID {
		t.Fatalf("asset artifact_id = %v, want %d", asset.ArtifactID, artifactID)
	}
	// A lookup using the producer's target id must also resolve, because the
	// owner normalizes at the boundary.
	if _, err := catalog.GetAssetByVariant(bundle, app, "linux-x64", variant); err != nil {
		t.Fatalf("lookup by producer target id: %v", err)
	}
	if asset.Metadata["architecture"] != "amd64" {
		t.Fatalf("asset metadata architecture = %v, want amd64", asset.Metadata["architecture"])
	}
	if asset.Metadata["target_id"] != "linux-x64" {
		t.Fatalf("asset metadata target_id = %v, want linux-x64", asset.Metadata["target_id"])
	}

	var headSet []byte
	if err := db.QueryRow(`SELECT artifact_set FROM download_channel_heads WHERE bundle_key = $1`, bundle).Scan(&headSet); err != nil {
		t.Fatalf("read head: %v", err)
	}
	var ids map[string]int64
	if err := json.Unmarshal(headSet, &ids); err != nil {
		t.Fatalf("decode head: %v", err)
	}
	if _, ok := ids["linux"]; !ok {
		t.Fatalf("channel head keys = %v, want canonical linux", ids)
	}
}

func TestChannelPromotionRefusesTwoTargetsOnOnePlatform(t *testing.T) {
	db := setupTestDB(t)
	const bundle, app, variant = "channel_platform_collision_bundle", "desktop", "stable"
	if _, err := db.Exec(`INSERT INTO download_apps (bundle_key, app_key, name) VALUES ($1,$2,'Desktop')`, bundle, app); err != nil {
		t.Fatal(err)
	}
	catalog := delivery.NewCatalogService(db)
	_, err := catalog.PromoteChannel(context.Background(), delivery.ChannelPromotionRequest{
		BundleKey: bundle, AppKey: app, VariantKey: variant, ExpectedRevision: 0,
		ArtifactIDs: map[string]int64{"darwin-x64": 1, "darwin-arm64": 2},
	})
	if err == nil || !strings.Contains(err.Error(), "one architecture per platform") {
		t.Fatalf("expected one-architecture-per-platform refusal, got %v", err)
	}
}
