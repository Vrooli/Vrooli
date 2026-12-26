package reconcile

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/askreader"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/vrooli/scenarios/money-ledger/testledger"
)

// dropOnceTransport allows Money Ledger to commit each change before
// disconnecting the first time each operation receives a response.
type dropOnceTransport struct {
	base    http.RoundTripper
	mu      sync.Mutex
	dropped map[string]bool
}

func (t *dropOnceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	shouldDrop := response.StatusCode == http.StatusOK && !t.dropped[req.URL.Path] && (req.URL.Path == "/vrooli.money_ledger.v1.ingest.IngestService/IngestEvent" || req.URL.Path == "/vrooli.money_ledger.v1.ledger.JournalService/ReversePosting")
	if shouldDrop {
		t.dropped[req.URL.Path] = true
	}
	t.mu.Unlock()
	if shouldDrop {
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		return nil, errors.New("fixture network lost response after Money Ledger committed request")
	}
	return response, nil
}

type integrationDecisionPublisher struct{ events []eventbus.DomainEvent }

func (p *integrationDecisionPublisher) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	p.events = append(p.events, event)
	return nil
}

// Exercise the producer's verified decision, durable retries and correction
// through the isolated Money Ledger test server and its scoped writer gate.
func TestFixtureProducerPostsIntoMoneyLedgerExactlyOnceAcrossLostResponsesAndCorrection(t *testing.T) {
	ctx := context.Background()
	fixture := testledger.Start(t, "../../../../money-ledger/api")
	postingCount := func() int {
		postings, err := fixture.Postings(ctx, 100)
		require.NoError(t, err)
		return len(postings.Msg.Postings)
	}
	transport := &dropOnceTransport{base: http.DefaultTransport, dropped: make(map[string]bool)}
	httpClient := &http.Client{Transport: transport}
	destination := InvoiceDestination{BookID: fixture["book"], AccountID: fixture["compute_invoice"]}
	client, err := NewConnectInvoiceLedger(fixture["url"], destination.BookID, destination.AccountID, httpClient, func(context.Context) (string, error) { return fixture["invoice_token"], nil })
	require.NoError(t, err)
	db := invoiceFixtureDB(t) // approved reservation/quote/admission values are synthetic fixtures.
	now := time.Date(2026, 11, 24, 1, 0, 0, 0, time.UTC)
	client.Now = func() time.Time { return now }
	reconciler := InvoiceReconciler{DB: db, Ledger: client, Destination: destination, Now: func() time.Time { return now }}
	original := InvoiceLine{Provider: "digitalocean", InvoiceID: "fixture-e2e-invoice-01", LineID: "fixture-e2e-line-01", ProviderInstanceID: "provider-vm-fixture", AmountMinor: -1250, Currency: "USD", Provenance: "FIXTURE ONLY: synthetic provider invoice; no live source call", OccurredAt: now.Add(-time.Hour), RangeFrom: fixtureInvoiceRangeFrom, RangeTo: fixtureInvoiceRangeTo}
	originalID, err := reconciler.RecordFixtureOrSource(ctx, original)
	require.NoError(t, err)
	if _, err := reconciler.ConfirmAndPost(ctx, originalID); !errors.Is(err, ErrInvoiceConfirmation) {
		t.Fatalf("post before phone receipt err=%v", err)
	}
	require.Zero(t, postingCount(), "no ledger effect before verified receipt")
	approveIntegrationFixture(t, ctx, reconciler, originalID, "fixture-e2e-ask-original")
	if _, err := reconciler.ConfirmAndPost(ctx, originalID); err == nil {
		t.Fatal("expected simulated lost IngestEvent response")
	}
	require.Equal(t, 1, postingCount(), "first ingest committed before its response was dropped")
	now = now.Add(time.Minute) // a retry's fetched_at is allowed to differ by contract.
	originalPosting, err := reconciler.ConfirmAndPost(ctx, originalID)
	require.NoError(t, err)
	require.NotEmpty(t, originalPosting)
	require.Equal(t, 1, postingCount(), "lost-response retry must resolve the original posting")

	corrected := InvoiceLine{Provider: "digitalocean", InvoiceID: "fixture-e2e-invoice-02", LineID: "fixture-e2e-adjustment-01", ProviderInstanceID: "provider-vm-fixture", AmountMinor: -1100, Currency: "USD", Provenance: "FIXTURE ONLY: synthetic corrected invoice line", OccurredAt: now, RangeFrom: fixtureInvoiceRangeFrom, RangeTo: fixtureInvoiceRangeTo}
	correctionID, err := reconciler.RecordCorrection(ctx, originalID, corrected)
	require.NoError(t, err)
	approveIntegrationFixture(t, ctx, reconciler, correctionID, "fixture-e2e-ask-correction")
	if _, err := reconciler.ConfirmCorrectionAndPost(ctx, correctionID); err == nil {
		t.Fatal("expected simulated lost ReversePosting response")
	}
	require.Equal(t, 2, postingCount(), "reversal committed exactly once before its response was dropped")
	correctedPosting, err := reconciler.ConfirmCorrectionAndPost(ctx, correctionID)
	require.NoError(t, err)
	require.NotEmpty(t, correctedPosting)
	require.Equal(t, 3, postingCount(), "original, one linked reversal, and corrected line")
	var state, reversalOf, reversalPosting, storedOriginal string
	require.NoError(t, db.QueryRow(`SELECT state,reverses_external_id,reversal_posting_id,ledger_posting_id FROM invoice_reconciliation_receipts WHERE external_id=?`, correctionID).Scan(&state, &reversalOf, &reversalPosting, &storedOriginal))
	require.Equal(t, "posted", state)
	require.Equal(t, originalID, reversalOf)
	require.NotEmpty(t, reversalPosting)
	require.Equal(t, correctedPosting, storedOriginal)
	var originalState string
	require.NoError(t, db.QueryRow(`SELECT state FROM invoice_reconciliation_receipts WHERE external_id=?`, originalID).Scan(&originalState))
	require.Equal(t, "reversed", originalState)
	postings, err := fixture.Postings(ctx, 100)
	require.NoError(t, err)
	want := map[string]int64{originalPosting: -1250, reversalPosting: 1250, correctedPosting: -1100}
	for _, p := range postings.Msg.Postings {
		require.Equal(t, invoiceWriterActor, p.Actor)
		require.Equal(t, destination.AccountID, p.Event.AccountId)
		require.Equal(t, want[p.Id], p.Event.AmountMinor)
		if p.Id == reversalPosting {
			require.Equal(t, originalPosting, p.ReversalOf)
		}
		delete(want, p.Id)
	}
	require.Empty(t, want)
	t.Log("lost ingest and reversal replies recovered the original posting, one linked reversal and one corrected expense")
}

func approveIntegrationFixture(t *testing.T, ctx context.Context, reconciler InvoiceReconciler, externalID, askID string) {
	t.Helper()
	publisher := &integrationDecisionPublisher{}
	eventID, err := reconciler.RequestInvoiceApproval(ctx, externalID, publisher)
	require.NoError(t, err)
	require.Len(t, publisher.events, 1)
	event := publisher.events[0]
	correlationRaw, ok := event.Payload["correlation"].(map[string]any)
	require.True(t, ok)
	correlation := make(map[string]string, len(correlationRaw))
	for key, value := range correlationRaw {
		correlation[key] = value.(string)
	}
	task := askreader.Ask{ID: askID, State: "answered", Answer: "approve", AnsweredBy: "fixture-verified-human", AnsweredByIdentityKind: "verified_human", AnsweredByIdentitySource: "fixture-human-identity-provider", AnsweredAt: "2026-11-24T01:00:00Z", ResolvedAt: "2026-11-24T01:00:00Z", Source: "compute-manager", SourceEventType: InvoiceApprovalEventType, RequesterRef: eventID, Correlation: correlation}
	resolution := operatordecision.DecisionResolution{AskID: askID, State: operatordecision.StateAnswered, Answer: "approve", AnsweredBy: task.AnsweredBy, AnsweredByIdentityKind: task.AnsweredByIdentityKind, AnsweredByIdentitySource: task.AnsweredByIdentitySource, AnsweredAt: task.AnsweredAt, ResolvedAt: task.ResolvedAt, Source: task.Source, SourceEventType: task.SourceEventType, RequesterRef: eventID, Correlation: correlation}
	reader := fixedInvoiceAskReader{ask: task}
	handled, err := (InvoiceApprovalEffect{DB: reconciler.DB, Reader: reader, Now: func() time.Time { return time.Date(2026, 11, 24, 1, 0, 0, 0, time.UTC) }}).Apply(ctx, resolution)
	require.NoError(t, err)
	require.True(t, handled)
}
