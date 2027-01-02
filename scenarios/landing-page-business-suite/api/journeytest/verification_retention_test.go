//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"landing-page-business-suite-api/internal/commerce"
)

// These test-only administrator guards are installed only on the additional
// private listener, never on the worker or the customer qualification server.
type verificationControls struct {
	treasuryClient *http.Client
	workerURL      string
	workerClient   *http.Client
	configure      func(*commerce.ServiceOrderSandboxOptions)
}

func verificationAdmin(recent bool) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			who := r.Header.Get("X-Fixture-Operator")
			switch {
			case who != "admin" && who != "recent":
				w.WriteHeader(401)
			case recent && who != "recent":
				w.WriteHeader(403)
			default:
				next(w, r)
			}
		}
	}
}

const casePath = "/api/v1/admin/verification-orders"

type caseClient struct {
	t   *testing.T
	url string
}

func (h *verificationOrders) operator(t *testing.T, controls verificationControls) caseClient {
	srv := httptest.NewServer(h.controlled(&controls))
	t.Cleanup(srv.Close)
	return caseClient{t, srv.URL}
}

func (c caseClient) call(method, path, who string, body any, want int) checkoutResponse {
	t := c.t
	t.Helper()
	var data []byte
	kind := "application/json"
	if raw, ok := body.([]byte); ok {
		data = raw
		kind = "application/zip"
	} else if body != nil {
		var err error
		data, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.url+path, bytes.NewReader(data))
	require.NoError(t, err)
	req.Header.Set("Content-Type", kind)
	switch who {
	case "":
	case "admin", "recent":
		req.Header.Set("X-Fixture-Operator", who)
	case "forwarded":
		req.Header.Set("X-Fixture-Operator", "recent")
		req.Header.Set("Forwarded", "for=198.51.100.7")
	default:
		req.Header.Set("Authorization", "Bearer "+who)
	}
	r, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer r.Body.Close()
	data, err = io.ReadAll(r.Body)
	require.NoError(t, err)
	require.Equal(t, want, r.StatusCode, "%s %s returned %.128s", method, path, data)
	require.Equal(t, "no-store", r.Header.Get("Cache-Control"))
	if strings.HasPrefix(path, casePath) {
		for _, bad := range []string{"fixture://", "example.com", "job_input", "buyer_token", "x402_payer", "owner_header", "payment_signature", "report_zip"} {
			require.False(t, bytes.Contains(bytes.ToLower(data), []byte(bad)), "seller leaked %s", bad)
		}
	}
	return checkoutResponse{r.Header, data}
}

func (c caseClient) inspect(id string) (out commerce.VerificationCase) {
	c.t.Helper()
	require.NoError(c.t, json.Unmarshal(c.call("GET", casePath+"/"+id, "admin", nil, 200).body, &out))
	require.Equal(c.t, id, out.OrderID)
	require.Equal(c.t, "sandbox", out.Mode)
	return out
}

func (c caseClient) action(id, action string, want int) {
	c.t.Helper()
	c.call("POST", casePath+"/"+id+"/recover", "recent", map[string]string{"action": action}, want)
}

func (c caseClient) cleanup() (counts commerce.VerificationCleanup) {
	c.t.Helper()
	require.NoError(c.t, json.Unmarshal(c.call("POST", casePath+"/cleanup", "recent", nil, 200).body, &counts))
	return counts
}

// Drop precisely the response from Treasury to LPBS, after the local
// facilitator result is committed in Treasury but before LPBS sees it.
type missingSettlementReply struct {
	settles, status atomic.Int64
}

func (m *missingSettlementReply) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := http.DefaultTransport.RoundTrip(r)
	if err != nil {
		return response, err
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/settle"):
		if m.settles.Add(1) == 1 && response.StatusCode == http.StatusOK {
			response.Body.Close()
			return nil, errors.New("lost response after committed seller settlement")
		}
	case strings.HasSuffix(r.URL.Path, "/status"):
		m.status.Add(1)
	}
	return response, nil
}

type droppedRemoval struct {
	mu    sync.Mutex
	keys  []string
	owner string
}

func (d *droppedRemoval) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || r.Method != "DELETE" {
		return res, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.URL.Path != verification.Path || r.Header.Get(verification.OwnerHeader) == "" ||
		r.Header.Get(verification.SiteBindingHeader) != "" || r.ContentLength != 0 || res.StatusCode != 204 {
		res.Body.Close()
		return nil, errors.New("unexpected worker DELETE")
	}
	d.keys = append(d.keys, r.Header.Get("Idempotency-Key"))
	if len(d.keys) == 1 {
		d.owner = r.Header.Get(verification.OwnerHeader)
		res.Body.Close()
		return nil, errors.New("lost response after worker confirmed its deletion")
	}
	return res, nil
}

type droppedRefund struct {
	commerce.ServiceOrderLedgerWriter
	seen atomic.Int64
}

func (d *droppedRefund) IngestSandboxRefund(ctx context.Context, event *sharedpb.MoneyEvent) (commerce.ServiceOrderLedgerReceipt, error) {
	receipt, err := d.ServiceOrderLedgerWriter.(commerce.ServiceOrderRefundLedgerWriter).IngestSandboxRefund(ctx, event)
	if err == nil && d.seen.Add(1) == 1 {
		return commerce.ServiceOrderLedgerReceipt{}, errors.New("lost response after negative posting")
	}
	return receipt, err
}

func TestWebsiteVerificationRetention(t *testing.T) {
	h := newVerificationOrders(t)
	var now atomic.Int64
	start := time.Now().UTC().Truncate(time.Microsecond)
	set := func(instant time.Time) { now.Store(instant.UnixMicro()) }
	set(start)
	lost := &droppedRemoval{}
	refund := &droppedRefund{}
	seller := h.operator(t, verificationControls{
		workerClient: &http.Client{Transport: lost},
		configure: func(o *commerce.ServiceOrderSandboxOptions) {
			o.Now = func() time.Time { return time.UnixMicro(now.Load()).UTC() }
			refund.ServiceOrderLedgerWriter = o.Ledger
			o.Ledger = refund
		},
	})
	var replacementCalls atomic.Int64
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replacementCalls.Add(1)
		w.WriteHeader(204)
	}))
	t.Cleanup(other.Close)
	replacement := h.operator(t, verificationControls{workerURL: other.URL, configure: func(o *commerce.ServiceOrderSandboxOptions) {
		o.Now = func() time.Time { return time.UnixMicro(now.Load()).UTC() }
	}})
	admin := seller.call
	proof := strings.Repeat("4", 64)
	admin("GET", casePath, "", nil, 401)
	admin("GET", casePath, "forwarded", nil, 403)
	admin("GET", casePath, proof, nil, 400)
	admin("GET", casePath+"?after=bad", "admin", nil, 400)
	admin("POST", casePath+"/cleanup", "admin", nil, 403)
	admin("POST", casePath+"/cleanup", "recent", map[string]string{"force": "yes"}, 400)
	open := func(key, buyer string) commerce.ServiceOrder {
		return admin("POST", ordersPath, buyer, map[string]any{"offer_id": "website-verification", "offer_version": 1, "door": "browser", "idempotency_key": key,
			"job_input": verification.Input{URL: "fixture://healthy", Profile: "quick", ExpectText: "Ready"}}, 200).order(t, commerce.ServiceOrderAuthorized)
	}
	order := open("early-removal", proof)
	// The standalone listener has no analytics middleware. Supply a real
	// linkage row so the subsequent absence cannot be a vacuous assertion.
	_, linkErr := h.db.ExecContext(t.Context(), `INSERT INTO service_order_acquisition(order_id,site_key,visit_id)
        VALUES($1,'verification-fixture',$2)`, order.ID, order.JobID)
	require.NoError(t, linkErr)
	path := ordersPath + "/" + order.ID
	owner := casePath + "/" + order.ID
	admin("DELETE", path+"/result", proof, nil, 409)
	admin("DELETE", owner+"/result", "recent", nil, 409)
	seller.action(order.ID, "retry_capture", 409)
	replacement.call("POST", path+"/verify-capture", proof, nil, 503)
	require.Zero(t, replacementCalls.Load(), "replacement worker received the original job")
	admin("POST", path+"/verify-capture", proof, nil, 200).order(t, commerce.ServiceOrderLedgerPending)
	admin("DELETE", path+"/result", proof, nil, 409)
	admin("POST", path+"/reconcile", proof, nil, 200).order(t, commerce.ServiceOrderReconciled)
	zip := admin("GET", path+"/result", proof, nil, 200)
	digest := verification.Digest(zip.body)
	accept := map[string]string{"result_sha256": digest}
	admin("POST", path+"/accept", proof, accept, 200)
	pending := seller.inspect(order.ID)
	require.Equal(t, 1, pending.WorkerAttempts)
	require.Equal(t, "intact", pending.Archive)
	require.True(t, pending.Issued && pending.Accepted)
	require.NotNil(t, pending.WorkerRetryAt)
	require.Nil(t, pending.WorkerErasedAt)
	require.Equal(t, start.Add(time.Minute), pending.WorkerRetryAt.UTC())
	admin("DELETE", path+"/result", strings.Repeat("5", 64), nil, 403)
	admin("DELETE", owner+"/result", "admin", nil, 403)
	admin("DELETE", path+"/result?force=true", proof, nil, 400)
	replies := raceVerificationRequest(t, http.MethodDelete, seller.url+path+"/result", proof, http.StatusAccepted)
	closure := replies[0]
	for _, reply := range replies[1:] {
		require.JSONEq(t, string(closure.body), string(reply.body))
	}
	t.Logf("%d concurrent buyer deletions returned the same seller receipt with worker cleanup pending.", len(replies))
	var removal commerce.EvidenceRemoval
	require.NoError(t, json.Unmarshal(closure.body, &removal))
	require.Equal(t, "worker_pending", removal.Status)
	require.Equal(t, "buyer", removal.Reason)
	admin("GET", path, proof, nil, 410)
	admin("GET", path+"/result", proof, nil, 410)
	admin("POST", path+"/accept", proof, accept, 410)
	admin("POST", ordersPath+"/recover", proof, map[string]string{"idempotency_key": "early-removal"}, 410)
	replay := admin("POST", ordersPath, proof, map[string]any{"offer_id": "website-verification", "offer_version": 1, "door": "browser", "idempotency_key": "early-removal",
		"job_input": verification.Input{URL: "fixture://healthy", Profile: "quick", ExpectText: "Ready"}}, 410)
	require.Empty(t, replay.Get("Payment-Required"))
	admin("PUT", owner+"/result", "recent", zip.body, 410)
	set(start.Add(time.Minute - time.Microsecond))
	require.Zero(t, seller.cleanup().Examined)
	set(start.Add(time.Minute))
	require.Equal(t, "original_worker_unavailable", replacement.inspect(order.ID).WorkerState)
	require.Zero(t, replacement.cleanup().Confirmed)
	replacement.call("DELETE", path+"/result", proof, nil, 202)
	require.Zero(t, replacementCalls.Load(), "a new worker cannot acknowledge the old worker's erasure")
	t.Log("Replacement listener received no original job or cleanup request even when prepared to return a false 204.")
	require.Equal(t, 1, seller.cleanup().Confirmed)
	closure = admin("DELETE", path+"/result", proof, nil, 200)
	require.NoError(t, json.Unmarshal(closure.body, &removal))
	require.Equal(t, "erased", removal.Status)
	require.True(t, removal.WorkerConfirmed)
	require.Equal(t, start, removal.ErasedAt)
	expected := "service-order:" + order.ID + ":job:" + order.JobID
	require.Equal(t, []string{expected, expected}, lost.keys)
	ownerBinding, err := verification.OwnerFor(verification.Digest([]byte(proof)))
	require.NoError(t, err)
	require.Equal(t, ownerBinding, lost.owner)
	after := seller.inspect(order.ID)
	require.Equal(t, "removed", after.Archive)
	require.Equal(t, digest, after.SHA256)
	require.Equal(t, pending.DurationMS, after.DurationMS)
	require.Equal(t, pending.ProviderCost, after.ProviderCost)
	require.Equal(t, pending.ReceiptID, after.ReceiptID)
	require.Equal(t, pending.PostingID, after.PostingID)
	require.True(t, after.Accepted && after.Issued)
	require.Zero(t, seller.cleanup().Examined)
	t.Log("Lost worker acknowledgment. Buyer revocation immediate. Same owner and job replayed exactly at retry deadline. No restored access or lost receipts.")

	abandoned := open("abandoned", strings.Repeat("8", 64))
	replacement.action(abandoned.ID, "void_unverified", 200)
	replacement.action(abandoned.ID, "void_unverified", 200)
	canceled := replacement.inspect(abandoned.ID)
	require.Equal(t, commerce.ServiceOrderVoided, canceled.State)
	require.Empty(t, canceled.CaptureID)
	require.Zero(t, replacementCalls.Load())
	require.Equal(t, 1, seller.cleanup().Erased)
	require.Equal(t, "undelivered", seller.inspect(abandoned.ID).Reason)
	t.Log("An unverified authorization on an unavailable worker was voided through the original provider key, without starting a job.")
	buyer := strings.Repeat("6", 64)
	refundOrder := open("refund", buyer)
	path = ordersPath + "/" + refundOrder.ID
	admin("POST", path+"/verify-capture", buyer, nil, 200)
	seller.action(refundOrder.ID, "reconcile", 200)
	seller.action(refundOrder.ID, "resume_refund", 409)
	admin("POST", path+"/refund", buyer, nil, 503)
	require.Equal(t, commerce.ServiceOrderRefundPending, seller.inspect(refundOrder.ID).State)
	admin("DELETE", casePath+"/"+refundOrder.ID+"/result", "recent", nil, 200)
	admin("GET", path, buyer, nil, 410)
	seller.action(refundOrder.ID, "resume_refund", 200)
	seller.action(refundOrder.ID, "resume_refund", 200)
	refunded := seller.inspect(refundOrder.ID)
	require.Equal(t, "operator", refunded.Reason)
	require.Equal(t, commerce.ServiceOrderRefunded, refunded.State)
	require.NotEmpty(t, refunded.RefundPostingID)
	require.NotEmpty(t, refunded.RefundReceiptID)
	require.EqualValues(t, 2, refund.seen.Load())
	postings, err := listJourneyLedgerPostings(t.Context(), h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 3)
	t.Log("Original local refund posting recovered after seller erasure and lost reply. Two captures and one negative posting. No duplicate refund.")

	proof = strings.Repeat("7", 64)
	expiring := open("expires", proof)
	path = ordersPath + "/" + expiring.ID
	admin("POST", path+"/verify-capture", proof, nil, 200)
	set(start.Add(2 * time.Hour))
	require.Zero(t, seller.cleanup().Erased, "retain evidence while receipt is unresolved")
	admin("POST", path+"/reconcile", proof, nil, 200)
	expiry := start.Add(26 * time.Hour)
	require.Equal(t, expiry, seller.inspect(expiring.ID).ExpiresAt.UTC())
	data := admin("GET", path+"/result", proof, nil, 200)
	require.Equal(t, expiry.Format(time.RFC3339Nano), data.Get("X-Verification-Expires-At"))
	set(expiry.Add(-time.Microsecond))
	require.Zero(t, seller.cleanup().Erased)
	require.Equal(t, data.body, admin("GET", path+"/result", proof, nil, 200).body)
	set(expiry)
	admin("GET", path, proof, nil, 410)
	admin("GET", path+"/result", proof, nil, 410)
	admin("POST", path+"/accept", proof, map[string]string{"result_sha256": verification.Digest(data.body)}, 410)
	admin("POST", ordersPath+"/recover", proof, map[string]string{"idempotency_key": "expires"}, 410)
	require.Equal(t, "expired", seller.inspect(expiring.ID).Archive)
	require.Equal(t, 1, seller.cleanup().Erased)
	require.Zero(t, seller.cleanup().Examined)
	expired := seller.inspect(expiring.ID)
	require.Equal(t, "expired", expired.Reason)
	require.Equal(t, "removed", expired.Archive)
	require.NotNil(t, expired.WorkerErasedAt)
	require.NotEmpty(t, expired.ReceiptID)
	require.NotEmpty(t, expired.PostingID)
	var count int
	require.NoError(t, h.db.QueryRowContext(t.Context(), `SELECT count(*) FROM service_orders o
        WHERE o.job_payload<>'{}'::jsonb OR EXISTS(SELECT 1 FROM service_order_verification_reports WHERE order_id=o.id)
        OR EXISTS(SELECT 1 FROM service_order_acquisition WHERE order_id=o.id)`).Scan(&count))
	require.Zero(t, count)
	t.Log("Retrieved at 24 hours minus 1 microsecond from reconciliation. At 24 hours order, ZIP, acceptance and recovery returned 410 before cleanup. No ZIP, input or visit link remained after cleanup.")
}
