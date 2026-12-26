package invoice

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/internal/rental"
	"compute-manager/internal/server"
	"compute-manager/internal/store"
	internalreconcile "compute-manager/internal/reconcile"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/askreader"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/eventbus"
	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/api-core/schedule"
	_ "modernc.org/sqlite"
)

type fixturePublisher struct{ events []eventbus.DomainEvent }

func (p *fixturePublisher) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	p.events = append(p.events, event)
	return nil
}

type fixtureLedger struct{ posts int }

func (l *fixtureLedger) PostInvoice(_ context.Context, posting internalreconcile.InvoicePosting) (string, error) {
	l.posts++
	return "fixture-posting-" + posting.ExternalID, nil
}

func (l *fixtureLedger) ReverseInvoice(context.Context, internalreconcile.InvoiceReversal) (string, error) {
	return "fixture-reversal", nil
}

type fixtureAskReader struct{ ask askreader.Ask }

func (r fixtureAskReader) ReadAsk(_ context.Context, id string) (askreader.Ask, error) {
	if id != r.ask.ID {
		return askreader.Ask{}, askreader.ErrAskNotFound
	}
	return r.ask, nil
}

func invoiceTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(store.Schema() + rental.Schema())
	require.NoError(t, err)
	_, err = db.Exec(`
	INSERT INTO rentals(id,request_key,owner,purpose,provider,payer,state,server_id,reservation_id,region,size,starts_at,ends_at,detail_json,created_at,updated_at) VALUES('instance-fixture','fixture-key','owner-fixture','deployment','hetzner',2,'on','provider-vm-fixture','reservation-fixture','fixture','fixture-cx23','2026-11-23T00:00:00Z','2026-12-01T00:00:00Z','{"price":{"currency":"EUR"}}','2026-11-23T00:00:00Z','2026-11-23T00:00:00Z');
	INSERT INTO reservations(id,intent_id,instance_id,meter_key,state,held_at,quantity) VALUES('reservation-fixture','intent-fixture','instance-fixture','compute_minutes','held','2026-11-23T00:00:00Z',60);
	INSERT INTO spend_quotes(id,idempotency_key,provider,region,size,ipv4,term,currency,server_minor,ipv4_minor,monthly_minor,tax_basis,source_version,observed_at,expires_at,state,quote_json,created_at) VALUES('quote-fixture','fixture-key','hetzner','fixture','fixture-cx23',0,'monthly','EUR',709,0,709,'fixture-only','fixture-catalogue','2026-11-23T00:00:00Z','2026-11-24T00:00:00Z','approved','{"fixture_only":true}','2026-11-23T00:00:00Z');
	INSERT INTO spend_admissions(idempotency_key,quote_id,cap_currency,cap_monthly_minor,cap_tax_basis,decision,created_at) VALUES('fixture-key','quote-fixture','EUR',709,'fixture-only','approved','2026-11-23T00:00:00Z');`)
	require.NoError(t, err)
	return db
}

func TestProviderInvoiceIngestApproveAndPost(t *testing.T) {
	db := invoiceTestDB(t)
	publisher := &fixturePublisher{}
	ledger := &fixtureLedger{}
	reconciler := internalreconcile.InvoiceReconciler{
		DB: db, Ledger: ledger, Now: time.Now,
		Destination: internalreconcile.InvoiceDestination{BookID: "fixture-book", AccountID: "fixture-compute-expense"},
	}
	mod, err := NewModule(db, reconciler, publisher)
	require.NoError(t, err)
	provider := authn.NewPersonalLocalProviderWithSessionToken("fixture")
	handler := server.New(server.Deps{Auth: authn.Config{Providers: []authn.Provider{provider}}, Clock: schedule.System(), Logger: log.New(io.Discard, "", 0)}, mod).Handler()

	body := `{"provider":"hetzner","invoice_id":"fixture-invoice-01","line_id":"fixture-line-01","provider_instance_id":"provider-vm-fixture","amount_minor":-709,"currency":"eur","provenance":"FIXTURE ONLY: operator-uploaded Hetzner invoice line","occurred_at":"2026-11-23T12:00:00Z","range_from":"2026-11-01T00:00:00Z","range_to":"2026-12-01T00:00:00Z"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/provider-invoices", bytes.NewBufferString(body))
	req.RemoteAddr = "127.0.0.1:4000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Vrooli-Local-Session", "fixture")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var created struct {
		ExternalID string `json:"external_id"`
		State      string `json:"state"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.Equal(t, "awaiting_confirmation", created.State)
	require.Len(t, publisher.events, 1)

	// Simulate a verified human approval through the same webhook effect the
	// runtime mounts; the confirmation receipt is the only posting authority.
	var digest, reservationID, quoteID, bookID, accountID string
	require.NoError(t, db.QueryRow(`SELECT invoice_digest,reservation_id,quote_id,ledger_book_id,ledger_account_id FROM invoice_reconciliation_receipts WHERE external_id=?`, created.ExternalID).Scan(&digest, &reservationID, &quoteID, &bookID, &accountID))
	_, err = db.Exec(`UPDATE invoice_reconciliation_receipts SET confirmation_event_id='fixture-requester' WHERE external_id=?`, created.ExternalID)
	require.NoError(t, err)
	corr := map[string]string{"invoice_external_id": created.ExternalID, "invoice_digest": digest, "reservation_id": reservationID, "quote_id": quoteID, "ledger_book_id": bookID, "ledger_account_id": accountID}
	task := askreader.Ask{ID: "fixture-ask", State: "answered", Answer: "approve", AnsweredBy: "fixture-human", AnsweredByIdentityKind: "verified_human", AnsweredByIdentitySource: "fixture-local", AnsweredAt: "2026-11-23T13:00:00Z", ResolvedAt: "2026-11-23T13:00:00Z", Source: "compute-manager", SourceEventType: internalreconcile.InvoiceApprovalEventType, RequesterRef: "fixture-requester", Correlation: corr}
	claim := operatordecision.DecisionResolution{AskID: task.ID, State: task.State, Answer: task.Answer, AnsweredBy: task.AnsweredBy, AnsweredByIdentityKind: task.AnsweredByIdentityKind, AnsweredByIdentitySource: task.AnsweredByIdentitySource, AnsweredAt: task.AnsweredAt, ResolvedAt: task.ResolvedAt, Source: task.Source, SourceEventType: task.SourceEventType, RequesterRef: "fixture-requester", Correlation: corr}
	handled, err := (internalreconcile.InvoiceApprovalEffect{DB: db, Reader: fixtureAskReader{ask: task}}).Apply(context.Background(), claim)
	require.NoError(t, err)
	require.True(t, handled)

	status := httptest.NewRequest(http.MethodGet, "/api/v1/provider-invoices/"+created.ExternalID, nil)
	status.RemoteAddr = "127.0.0.1:4000"
	status.Header.Set("X-Vrooli-Local-Session", "fixture")
	statusRec := httptest.NewRecorder()
	handler.ServeHTTP(statusRec, status)
	require.Equal(t, http.StatusOK, statusRec.Code, statusRec.Body.String())
	require.Contains(t, statusRec.Body.String(), `"state":"confirmed"`)

	post := func(contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/provider-invoices/"+created.ExternalID+"/post", nil)
		r.RemoteAddr = "127.0.0.1:4000"
		r.Header.Set("X-Vrooli-Local-Session", "fixture")
		r.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		return rec
	}
	// What a form on another page can send with the owner's sign-in.
	for _, form := range []string{"", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x", "text/plain"} {
		require.Equal(t, http.StatusUnsupportedMediaType, post(form).Code, form)
	}
	require.Zero(t, ledger.posts)
	postRec := post("application/json")
	require.Equal(t, http.StatusOK, postRec.Code, postRec.Body.String())
	require.Equal(t, 1, ledger.posts)
	require.Contains(t, postRec.Body.String(), `"state":"posted"`)
}
