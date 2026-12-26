package entitlement

import (
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	client "github.com/vrooli/vrooli/packages/entitlementclient-go"
)

func TestRestoreWithoutNetworkReleaseBoundaryAndRefund(t *testing.T) {
	signer, err := consumeridentity.GenerateSigner("fixture", "https://shop.test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	through := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	sign := func(app, receipt, status string) string {
		t.Helper()
		features := []string{Batch, Teach}
		if status == "refunded" {
			features = nil
		}
		p := client.Payload{
			UserIdentity: "household:" + receipt, PlanTier: "household", Status: status,
			Resource: app, Audience: "vrooli.desktop.household", Scopes: []string{"household-license"},
			AppEntitlements: []client.AppEntitlement{{AppKey: app, Status: status, Features: features, Limits: []client.Limit{{Key: "updates_through", Value: through.Unix()}}}},
			NotAfter:        time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
		}
		token, err := client.Sign(p, signer.KeyID, signer.Private)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	active := sign("image-tools", "first", "active")
	first := Store{Path: t.TempDir(), Keys: keys, Release: through}
	if _, err = first.Load(); !errors.Is(err, client.ErrLeaseUnavailable) {
		t.Fatal("missing purchase", err)
	}
	for _, invalid := range []string{"", active + "p", sign("another-app", "first", "active"), sign("image-tools", "first", "other")} {
		if _, err = first.Import(invalid); err == nil {
			t.Fatal("invalid purchase was accepted")
		}
	}
	l, err := first.Import(active)
	if err != nil || !l.Allows(Batch) || l.Allows(OtherComputers) || !l.UpdatesThrough.Equal(through) {
		t.Fatal(l, err)
	}
	second := Store{Path: t.TempDir(), Release: through}
	if _, err = second.Import(active); !errors.Is(err, client.ErrLeaseTrustUnavailable) {
		t.Fatal(err)
	}
	second.Keys = keys
	if _, err = second.Import(active); err != nil {
		t.Fatal(err)
	}
	restart := Store{Path: second.Path, Keys: keys, Release: through.Add(time.Second)}
	if l, err = restart.Load(); err != nil || l.Allows(Batch) {
		t.Fatal("newer build must not unlock", l, err)
	}
	restart.Release = through
	if l, err = restart.Load(); err != nil || !l.Allows(Teach) {
		t.Fatal("existing build after update window", l, err)
	}
	if _, err = restart.Import(sign("image-tools", "first", "refunded")); err != nil {
		t.Fatal(err)
	}
	if l, err = second.Load(); err != nil || l.Allows(Batch) || l.Status != "refunded" {
		t.Fatal(l, err)
	}
	if _, err = second.Import(active); !errors.Is(err, ErrRefunded) {
		t.Fatal("replayed an earlier grant", err)
	}
	if l, err = second.Import(sign("image-tools", "second", "active")); err != nil || !l.Allows(Batch) {
		t.Fatal(l, err)
	}
	if l, err = first.Load(); err != nil || !l.Allows(Teach) {
		t.Fatal("first computer has not received the refund yet", l, err)
	}
}
