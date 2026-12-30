//go:build lpbs_qualification

package journeytest

import (
	"errors"
	"testing"

	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/delivery"
)

// Use the checkout account for delivery and command billing in one private
// database. These catalog rows identify synthetic artifacts, not signed files.
func TestAquilaPlusInstallerAndCommand(t *testing.T) {
	c, plan, stripe := subscriptionCheckout(t, "Aquila Plus", 1000, 7000000, monthly)
	db := c.s.db
	if _, err := db.Exec(delivery.Schema()); err != nil {
		t.Fatal(err)
	}
	bundle := c.plans.BundleKey()
	const email = "actor@example.invalid"
	const app = "web-console"
	if _, err := db.Exec("INSERT INTO download_apps(bundle_key,app_key,name) VALUES($1,$2,'Aquila')", bundle, app); err != nil {
		t.Fatal(err)
	}
	catalog := delivery.NewCatalogService(db)
	account := commerce.NewService(db, c.plans, commerce.Runtime{})
	access := delivery.NewDownloadAuthorizer(catalog, account, bundle)
	ids := map[string]int64{}
	for _, platform := range []string{"linux", "windows", "mac"} {
		var asset, artifact int64
		err := db.QueryRow(`WITH added AS (
    INSERT INTO download_artifacts(bundle_key,app_key,platform,bucket,object_key,release_version)
    VALUES($1,$2,$3::text,'journey',$3::text,'0.0.3') RETURNING id)
    INSERT INTO download_assets(bundle_key,app_key,platform,artifact_source,artifact_id,release_version,checksum,requires_entitlement)
    SELECT $1,$2,$3,'managed',id,'0.0.3',repeat('a',64),true FROM added RETURNING id,artifact_id`, bundle, app, platform).Scan(&asset, &artifact)
		if err != nil {
			t.Fatal(err)
		}
		ids[platform] = asset
		for user, want := range map[string]error{"": delivery.ErrIdentityRequired, "other@example.invalid": delivery.ErrRequiresActiveSubscription} {
			got, err := access.AuthorizeSelected(t.Context(), app, platform, user, asset)
			if got != nil || !errors.Is(err, want) {
				t.Fatalf("%s: expected %v, got %v", platform, want, err)
			}
		}
		got, err := access.AuthorizeSelected(t.Context(), app, platform, email, asset)
		if err != nil || got == nil || got.ArtifactID == nil || *got.ArtifactID != artifact || got.Platform != platform || got.ReleaseNotes != "" || len(got.Checksum) != 64 || got.ReleaseVersion != "0.0.3" || !got.RequiresEntitlement {
			t.Fatalf("%s: wrong delivery for paid customer: %+v %v", platform, got, err)
		}
		t.Logf("%s: paid identity matched exact gated asset, signed-out and unrelated identities denied", platform)
	}
	if got, err := access.AuthorizeSelected(t.Context(), app, "linux", email, ids["windows"]); err == nil || got != nil {
		t.Fatal("cross-platform selection succeeded")
	}
	assertCommandThroughRefund(t, c, plan.MonthlyIncludedCredits, plan.AmountCents, "pi_fixture")
	stripe.status = "canceled"
	if err := c.reversal(t, "deleted", "customer.subscription.deleted", map[string]any{"id": "sub_fixture", "customer": "cus_fixture", "status": "canceled"}); err != nil {
		t.Fatal(err)
	}
	for platform, id := range ids {
		if got, err := access.AuthorizeSelected(t.Context(), app, platform, email, id); got != nil || !errors.Is(err, delivery.ErrRequiresActiveSubscription) {
			t.Fatalf("%s: expected no access after cancellation: %v", platform, err)
		}
	}
	t.Log("cancellation stopped all three installer selections")
}
