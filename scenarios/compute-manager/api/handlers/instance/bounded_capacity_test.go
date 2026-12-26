package instance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"compute-manager/internal/expiry"
	"compute-manager/internal/intent"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/hetzner"
	"compute-manager/internal/reconcile"
	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

// The real provider adapter talks only to this local simulator. No provider,
// Bridge or external billing source is resolved by the test.
func TestBoundedHetznerCapacityJourney(t *testing.T) {
	runBoundedHetzner(t, "owner:verification", time.Now(), nil, nil, nil)
}

func runBoundedHetzner(t *testing.T, owner string, start time.Time, peer enrollmentPeer, boot func(*testing.T, string), inspect func(*service, *verificationBridge, string, string)) {
	svc, _, db, _ := cloudFixture(t, false, "hetzner")
	bridge, bridgeClient := fixtureBridge(t, svc, peer)
	var userData atomic.Value
	ctx := directOwnerContext(owner)
	start = start.UTC().Truncate(time.Second)
	now := start
	svc.now = func() time.Time { return now }
	svc.provisioner.Now = svc.now
	svc.provisioner.Intents.Now = svc.now
	calls := struct{ creates, pages, deletes, reads atomic.Int32 }{}
	var labels atomic.Value
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sandbox-only" {
			t.Error("missing sandbox binding")
			http.Error(w, "access", 403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /servers":
			calls.creates.Add(1)
			var body struct {
				UserData string            `json:"user_data"`
				Labels   map[string]string `json:"labels"`
				Size     string            `json:"server_type"`
				Region   string            `json:"location"`
				Image    string            `json:"image"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Region != "fsn1" || body.Size != "cx23" || body.Image != "ubuntu-24.04" || body.Labels["vrooli-intent-id"] == "" {
				t.Errorf("invalid allocation request %v", err)
			}
			labels.Store(body.Labels)
			userData.Store(body.UserData)
			// Physical create committed but the response was lost.
			http.Error(w, "outcome unavailable", http.StatusBadGateway)
		case "GET /servers":
			calls.pages.Add(1)
			if r.URL.Query().Get("page") != "2" {
				fmt.Fprint(w, `{"servers":[{"id":9001}],"meta":{"pagination":{"page":1,"next_page":2,"last_page":2}}}`)
				return
			}
			saved, _ := json.Marshal(labels.Load())
			fmt.Fprintf(w, `{"servers":[{"id":42,"status":"running","created":%q,"public_net":{"ipv4":{"ip":"192.0.2.4"}},"datacenter":{"location":{"name":"fsn1"}},"server_type":{"name":"cx23"},"image":{"name":"ubuntu-24.04"},"labels":%s}],"meta":{"pagination":{"page":2,"next_page":null,"last_page":2}}}`, start.Format(time.RFC3339Nano), saved)
		case "DELETE /servers/42":
			calls.deletes.Add(1)
			http.Error(w, "outcome unavailable", http.StatusBadGateway)
		case "GET /servers/42":
			if calls.reads.Add(1) == 1 {
				http.Error(w, "transient", 503)
				return
			}
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":{"code":"not_found"}}`)
		default:
			t.Errorf("unexpected route %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()
	cloud := &hetzner.Provider{BaseURL: mock.URL, HTTPClient: mock.Client(), Token: func(context.Context) (string, error) { return "sandbox-only", nil }, Now: svc.now}
	svc.provider = cloud
	svc.providers = provider.NewRegistry(cloud)
	svc.provisioner.Provider = cloud
	svc.provisioner.Providers = svc.providers
	svc.provisioner.Intents.Provider = cloud
	m := cloudSelection()
	m.IdempotencyKey = "private-checkout-key"
	prices := reviewFixture(svc, m)
	prices.fact.OfferID = m.Size
	prices.fact.SourceURL = "https://api.hetzner.cloud/v1/pricing"
	prices.fact.ObservedAt, prices.fact.ExpiresAt = start.Add(-time.Minute), start.Add(4*time.Minute)
	prices.fact.ServerMinor, prices.fact.IPv4Minor = 650, 60
	over, err := svc.PreviewInstance(ctx, connect.NewRequest(&v1.PreviewInstanceRequest{Selection: m}))
	if err != nil || over.Msg.PurchaseReady || over.Msg.WithinCap || over.Msg.ReviewDigest != "" || calls.creates.Load() != 0 {
		t.Fatalf("over-cap quote was not denied before allocation: %v", err)
	}
	prices.fact.ServerMinor = 649
	reviewed(t, svc, ctx, m)
	if _, err = svc.RequestInstance(ctx, connect.NewRequest(m)); err == nil {
		t.Fatal("lost create response reported as successful")
	}
	if _, err = svc.RequestInstance(ctx, connect.NewRequest(m)); err == nil || calls.creates.Load() != 1 {
		t.Fatalf("retry dispatched another create: %d", calls.creates.Load())
	}
	if bridge.keys.Load() != 1 {
		t.Fatalf("retrieved bootstrap %d times", bridge.keys.Load())
	}
	script, ok := userData.Load().(string)
	if !ok || !strings.Contains(script, bridge.key) || !strings.Contains(script, start.Add(time.Hour).Format("2006-01-02 15:04:05 UTC")) || strings.Contains(script, "private-comment") {
		t.Fatal("mismatched first boot")
	}
	if boot != nil {
		boot(t, script)
	}
	var state string
	if err := db.QueryRow("SELECT state FROM instance_intents WHERE idempotency_key=?", m.IdempotencyKey).Scan(&state); err != nil || state != "open" {
		t.Fatalf("lost response orphaned rental, state=%q err=%v", state, err)
	}
	// Rebuild durable services and use the same provider after a process loss.
	restarted := intent.Service{Store: intent.SQLStore{DB: db}, Provider: cloud, Now: svc.now}
	recovered, err := restarted.RecoverOpen(ctx)
	if err != nil || len(recovered) != 1 || calls.pages.Load() != 2 {
		t.Fatalf("inventory recovery: count=%d pages=%d error=%v", len(recovered), calls.pages.Load(), err)
	}
	raw, _ := json.Marshal(labels.Load())
	if strings.Contains(string(raw), owner) || strings.Contains(string(raw), m.IdempotencyKey) {
		t.Fatal("private owner or checkout key appeared in provider labels")
	}
	item, err := svc.repo.Get(ctx, "42")
	if err != nil || item.ReservationID == "" || item.Tenant != owner || item.SpendIdempotencyKey != m.IdempotencyKey || !item.ExpiresAt.Equal(start.Add(time.Hour)) {
		t.Fatalf("lost expiry or spend binding after recovery: %v", err)
	}
	if _, err = restarted.RecoverOpen(ctx); err != nil || calls.pages.Load() != 2 {
		t.Fatal("recovered intent was replayed")
	}
	if inspect != nil {
		inspect(svc, bridge, bridgeClient.BaseURL, "enrollment_required")
	}

	for range 2 {
		if err := RetryPendingEnrollments(ctx, db, bridgeClient, svc.provisioner.Effects, svc.now); err != nil {
			t.Fatal(err)
		}
	}
	if bridge.creates.Load() != 1 || bridge.starts.Load() != 1 {
		t.Fatalf("original enrollment missing or repeated %d/%d", bridge.creates.Load(), bridge.starts.Load())
	}
	if inspect != nil {
		inspect(svc, bridge, bridgeClient.BaseURL, "enrollment_required")
		bridge.online.Store(true)
		func() {
			// Retire the disposable peer even when checkout or guest
			// qualification aborts before the normal readback.
			defer bridge.online.Store(false)
			defer bridge.retirePeer(t)
			inspect(svc, bridge, bridgeClient.BaseURL, "eligible_for_deployment_review")
		}()
		expected := int32(3)
		if os.Getenv("VROOLI_VERIFICATION_GUEST_PAYLOAD") != "" {
			expected += 2
		} // launch refresh and live revocation
		if !time.Now().Before(item.ExpiresAt) {
			// The real guest has already powered off. The expired lease
			// closes checkout before Bridge is even consulted.
			inspect(svc, bridge, bridgeClient.BaseURL, "draining")
			expected--
		} else {
			inspect(svc, bridge, bridgeClient.BaseURL, "enrollment_required")
		}
		if os.Getenv("VROOLI_CAPACITY_OPERATOR_QUALIFICATION") == "1" {
			expected += 3
		} // CLI and two dashboard sizes
		if bridge.reads.Load() != expected {
			t.Fatalf("expected %d active binding reads, got %d", expected, bridge.reads.Load())
		}
	}
	var finalCount int
	sweep := expiry.Sweeper{DB: db, Provider: cloud, Now: svc.now, Finalize: func(ctx context.Context, id string, minutes float64) error {
		if id != item.ReservationID || minutes != 62 {
			return errors.New("missing exact provider readback timing")
		}
		finalCount++
		return svc.provisioner.FinalizeReservation(ctx, id, minutes)
	}}
	now = item.ExpiresAt.Add(-time.Second)
	if err := sweep.Run(ctx); err != nil || calls.deletes.Load() != 0 {
		t.Fatalf("early retirement %v", err)
	}
	now = item.ExpiresAt
	if err := sweep.Run(ctx); err == nil || calls.deletes.Load() != 1 || finalCount != 0 {
		t.Fatalf("ambiguous deletion should stay unresolved: %v", err)
	}
	now = now.Add(2 * time.Minute)
	if err := sweep.Run(ctx); err != nil {
		t.Fatalf("recheck: %v", err)
	}
	if err := sweep.Run(ctx); err != nil {
		t.Fatalf("repeated expiry sweep: %v", err)
	}
	var count, minutes int
	if err := db.QueryRow("SELECT COUNT(*),COALESCE(SUM(quantity),0) FROM usage_records WHERE instance_id='42'").Scan(&count, &minutes); err != nil || count != 1 || minutes != 60 || finalCount != 1 || calls.deletes.Load() != 1 || calls.reads.Load() != 2 {
		t.Fatalf("readback failed to close one lease: calls=%d deletes=%d reads=%d records=%d minutes=%d err=%v", finalCount, calls.deletes.Load(), calls.reads.Load(), count, minutes, err)
	}
	if err := svc.provisioner.FinalizeReservation(ctx, item.ReservationID, 61); err == nil {
		t.Fatal("changed provider interval accepted on replay")
	}
	if err := svc.provisioner.FinalizeReservation(ctx, item.ReservationID, 62); err != nil {
		t.Fatalf("same interval replay: %v", err)
	}
	// The invoice owner uses the same durable acquisition and the actual
	// provider interval. The illustrative two-cent line is neither a rate
	// estimate nor an authorization to post or pay a bill.
	invoices := reconcile.InvoiceReconciler{DB: db, Destination: reconcile.InvoiceDestination{BookID: "fixture-book", AccountID: "fixture-expenses"}, Now: svc.now}
	line := reconcile.InvoiceLine{Provider: "hetzner", ProviderInstanceID: item.ProviderInstanceID, InvoiceID: "synthetic-statement", LineID: "synthetic-line", Provenance: "Synthetic test data", AmountMinor: -2, Currency: "USD", OccurredAt: now, RangeFrom: start, RangeTo: now}
	sourceID, err := invoices.RecordFixtureOrSource(ctx, line)
	if err != nil {
		t.Fatalf("invoice did not link to the actual rental: %v", err)
	}
	if replay, e := invoices.RecordFixtureOrSource(ctx, line); e != nil || replay != sourceID {
		t.Fatal("invoice replay changed the accounting identity")
	}
	line.AmountMinor--
	if _, e := invoices.RecordFixtureOrSource(ctx, line); !errors.Is(e, reconcile.ErrInvoiceIdentityReuse) {
		t.Fatalf("changed amount accepted: %v", e)
	}
	var mode string
	if err = db.QueryRow("SELECT state FROM invoice_reconciliation_receipts WHERE reservation_id=? AND external_id=? AND ledger_posting_id=''", item.ReservationID, sourceID).Scan(&mode); err != nil || mode != "awaiting_confirmation" {
		t.Fatalf("unapproved expense escaped review %q %v", mode, err)
	}
	t.Log("One synthetic expense matched 62 provider minutes against 60 subscription minutes. Duplicate and changed amount guarded. Awaiting confirmation, zero postings.")
	if inspect != nil {
		inspect(svc, bridge, bridgeClient.BaseURL, "unavailable")
	}
	t.Log("710 USD cents/month refused; 709 admitted; 1 simulated create recovered from page 2; 1 delete; 2 readbacks; 60 minutes finalized once; provider cost 0")
}
