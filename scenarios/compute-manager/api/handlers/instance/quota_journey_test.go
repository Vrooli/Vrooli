//go:build compute_qualification

package instance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"compute-manager/internal/integration"
	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

// The fake supports exact Describe. The general managed test adapter
// intentionally omits this marker to exercise uncertain release outcomes.
type quotaJourneyProvider struct{ *managedProvider }

func (*quotaJourneyProvider) SupportsExactAbsence() {}

// The LPBS qualification parent owns the disposable subscription and
// ephemeral session. No operator credentials or cloud adapters are loaded.
func TestSubscriptionComputeAdmissionJourney(t *testing.T) {
	base := os.Getenv("VROOLI_COMPUTE_QUOTA_JOURNEY")
	if base == "" {
		t.Skip("requires the LPBS compute quota journey")
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		t.Fatal("requires an isolated numeric loopback LPBS test server")
	}
	var fixture struct{ Subject, Session string }
	if err := json.NewDecoder(os.Stdin).Decode(&fixture); err != nil || fixture.Subject == "" || fixture.Session == "" {
		t.Fatal("missing ephemeral fixture session")
	}
	const owner = "operator"
	credits := &integration.LPBSCredits{
		BaseURL:  base,
		Bindings: []authn.OwnerBinding{{Source: identity.SourceConsumerAccessToken, Subject: fixture.Subject, CanonicalSubject: owner}},
		Token:    func(context.Context) (string, error) { return fixture.Session, nil },
		Client:   &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}},
	}
	ctx := directOwnerContext(owner)
	s, fake, db, _ := managedFixture(t, false)
	selected := &quotaJourneyProvider{s.provider.(*managedProvider)}
	s.provider = selected
	s.providers = provider.NewRegistry(selected)
	s.provisioner.Provider = selected
	s.provisioner.Providers = s.providers
	s.provisioner.Billing = credits
	s.provisioner.Meter.Credits = credits
	s.provisioner.Meter.DB = db
	s.provisioner.Window = 8 * time.Second
	m := cloudSelection()
	reviewFixture(s, m)
	reviewed(t, s, ctx, m)
	created, err := s.RequestInstance(ctx, connect.NewRequest(m))
	if err != nil || fake.CreateCalls != 1 {
		t.Fatalf("admission: creates=%d err=%v", fake.CreateCalls, err)
	}
	id := created.Msg.GetInstance().GetId()
	read := func() (string, time.Time) {
		t.Helper()
		var hold, raw string
		if err := db.QueryRow("SELECT id,expires_at FROM reservations WHERE state='held' AND instance_id=? AND quantity=60", id).Scan(&hold, &raw); err != nil {
			t.Fatal(err)
		}
		expiry, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			t.Fatal(err)
		}
		return hold, expiry
	}
	first, expiry := read()
	other := cloudSelection()
	other.LifetimeSeconds = 45
	other.IdempotencyKey = "over-the-plan"
	preview, err := s.PreviewInstance(ctx, connect.NewRequest(&v1.PreviewInstanceRequest{Selection: other}))
	if err != nil || preview.Msg.PurchaseReady || preview.Msg.ReviewDigest != "" || preview.Msg.UnavailableReason == "" {
		t.Fatalf("full plan allowed more minutes: %v %v", preview, err)
	}
	if err := credits.CheckComputeMinutes(ctx, fixture.Subject, 1); !errors.Is(err, meter.ErrInsufficientCredits) {
		t.Fatalf("full plan reported spare capacity: %v", err)
	}
	// Wait for the real subscription authority to pass the midpoint.
	select {
	case <-time.After(time.Until(expiry.Add(-s.provisioner.Window/2 + 50*time.Millisecond))):
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	if err := s.provisioner.RenewReservations(ctx); err != nil {
		t.Fatal(err)
	}
	if next, deadline := read(); first != next || !deadline.Equal(expiry.Add(s.provisioner.Window/2)) {
		t.Fatalf("refresh changed the hold or deadline %q %s", next, deadline)
	}
	if err := credits.CheckComputeMinutes(ctx, fixture.Subject, 1); !errors.Is(err, meter.ErrInsufficientCredits) {
		t.Fatalf("refresh exposed spare capacity: %v", err)
	}
	for range 2 {
		released, err := s.DestroyInstance(ctx, connect.NewRequest(&v1.DestroyInstanceRequest{Id: id, IdempotencyKey: "subscription-release-1"}))
		if err != nil || released.Msg.GetReceipt().GetState() != v1.ReleaseState_RELEASE_STATE_RELEASED || fake.DestroyCalls != 1 || fake.CreateCalls != 1 {
			t.Fatalf("release creates=%d destroys=%d response=%v err=%v", fake.CreateCalls, fake.DestroyCalls, released, err)
		}
	}
	if err := credits.CheckComputeMinutes(ctx, fixture.Subject, 59); err != nil {
		t.Fatalf("missing remaining minutes: %v", err)
	}
	if err := credits.CheckComputeMinutes(ctx, fixture.Subject, 60); !errors.Is(err, meter.ErrInsufficientCredits) {
		t.Fatalf("missing settled minute: %v", err)
	}
	var used, count int64
	if err := db.QueryRow("SELECT COUNT(*),SUM(quantity) FROM usage_records WHERE tenant=? AND instance_id=?", owner, id).Scan(&count, &used); err != nil || count != 1 || used != 1 {
		t.Fatalf("local usage rows=%d minutes=%d err=%v", count, used, err)
	}
	t.Log("reviewed 60 minutes, blocked another 45 seconds, renewed same hold, settled 1 minute once, 59 remaining, fake creates 1, fake destroys 1")
}
