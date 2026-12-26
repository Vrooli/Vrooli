//go:build lpbs_qualification

package journeytest

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"

	"landing-page-business-suite-api/internal/commerce"
)

const ordersPath = "/api/v1/service-orders"

type checkoutResponse struct {
	http.Header
	body []byte
}

func (r checkoutResponse) order(t *testing.T, wantState string) commerce.ServiceOrder {
	t.Helper()
	var value commerce.ServiceOrder
	require.NoError(t, json.Unmarshal(r.body, &value))
	require.NotEmpty(t, value.ID)
	require.NotEmpty(t, value.JobID)
	require.Equal(t, "sandbox", value.Mode)
	require.Equal(t, wantState, value.State)
	return value
}

func (r checkoutResponse) payment(t *testing.T, nonce, origin string, price int64) string {
	t.Helper()
	decoded, err := base64.StdEncoding.DecodeString(r.Get("Payment-Required"))
	require.NoError(t, err)
	var challenge struct {
		Version  int `json:"x402Version"`
		Resource struct {
			URL string `json:"url"`
		} `json:"resource"`
		Accepts []json.RawMessage `json:"accepts"`
	}
	require.NoError(t, json.Unmarshal(decoded, &challenge))
	require.Equal(t, 2, challenge.Version)
	require.Equal(t, origin+ordersPath, challenge.Resource.URL)
	require.Len(t, challenge.Accepts, 1)
	var terms struct{ Amount, Network, Scheme, PayTo string }
	require.NoError(t, json.Unmarshal(challenge.Accepts[0], &terms))
	require.Equal(t, strconv.FormatInt(price*10000, 10), terms.Amount)
	require.Equal(t, "eip155:8453", terms.Network)
	require.Equal(t, "exact", terms.Scheme)
	body, err := json.Marshal(map[string]any{"x402Version": 2, "accepted": challenge.Accepts[0], "resource": challenge.Resource,
		"payload": map[string]any{"signature": "verification-test", "authorization": map[string]string{"nonce": fmt.Sprintf("0x%x", sha256.Sum256([]byte(nonce))), "from": "0x4444444444444444444444444444444444444444", "to": terms.PayTo, "value": terms.Amount}}})
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(body)
}

func (r checkoutResponse) verifyZIP(t *testing.T, input verification.Input, status string) verification.Report {
	t.Helper()
	require.Equal(t, "application/zip", r.Get("Content-Type"))
	require.Equal(t, verification.Digest(r.body), r.Get("X-Content-SHA256"))
	files, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
	require.NoError(t, err)
	require.Len(t, files.File, len(input.Viewports())+1)
	data := map[string][]byte{}
	for _, file := range files.File {
		require.NotContains(t, data, file.Name)
		f, err := file.Open()
		require.NoError(t, err)
		data[file.Name], err = io.ReadAll(f)
		require.NoError(t, err)
		require.NoError(t, f.Close())
	}
	var report verification.Report
	require.NoError(t, json.Unmarshal(data["report.json"], &report))
	require.True(t, report.ValidFor(input, ""))
	require.Equal(t, status, report.Status)
	passed := 0
	for _, check := range report.Checks {
		if check.Status == verification.Passed {
			passed++
		}
	}
	require.Equal(t, fmt.Sprintf("%d/%d", passed, len(report.Checks)), r.Get("X-Verification-Checks"))
	require.Greater(t, report.DurationMS, int64(0))
	require.Zero(t, report.ProviderCostMicros)
	require.NotContains(t, string(data["report.json"]), "verification-journey-only")
	require.NotContains(t, string(data["report.json"]), "private fixture diagnostic")
	for _, e := range report.Evidence {
		require.True(t, e.ValidJPEG(data[e.Path]), e.Path)
	}
	t.Logf("%s delivery passed %d receipt checks for %d viewport images, website=%s browser_ms=%d provider_cost_usd_micros=%d ZIP_bytes=%d", input.URL, len(report.Checks), len(report.Evidence), status, report.DurationMS, report.ProviderCostMicros, len(r.body))
	return report
}

// All contenders start on the same barrier and present the original proof.
func raceVerificationRequest(t *testing.T, method, endpoint, proof string, expected int) []checkoutResponse {
	t.Helper()
	const clients = 6
	responses := make(chan *http.Response, clients)
	failures := make(chan error, clients)
	start := make(chan struct{})
	for range clients {
		req, err := http.NewRequestWithContext(t.Context(), method, endpoint, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+proof)
		go func() {
			<-start
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				failures <- err
				return
			}
			responses <- resp
		}()
	}
	close(start)
	var replies []checkoutResponse
	for range clients {
		select {
		case err := <-failures:
			t.Errorf("concurrent order request: %v", err)
		case response := <-responses:
			data, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil || response.StatusCode != expected {
				t.Errorf("order request status %d: %.200s, err %v", response.StatusCode, data, err)
				continue
			}
			replies = append(replies, checkoutResponse{response.Header, data})
		}
	}
	require.Len(t, replies, clients)
	return replies
}

// Concurrent acknowledgments must converge on one posting and receipt.
func raceReconciliation(t *testing.T, endpoint, proof string) commerce.ServiceOrder {
	t.Helper()
	var first commerce.ServiceOrder
	for _, reply := range raceVerificationRequest(t, http.MethodPost, endpoint, proof, http.StatusOK) {
		order := reply.order(t, commerce.ServiceOrderReconciled)
		if first.ID == "" {
			first = order
		}
		require.Equal(t, first.LedgerPostingID, order.LedgerPostingID)
		require.Equal(t, first.LedgerReceiptID, order.LedgerReceiptID)
	}
	require.NotEmpty(t, first.LedgerPostingID)
	require.NotEmpty(t, first.LedgerReceiptID)
	return first
}

func TestWebsiteVerificationPaidJourney(t *testing.T) {
	siteDir := t.TempDir()
	t.Setenv("VROOLI_VERIFICATION_JOURNEY_TLS_SITE", "1")
	t.Setenv("VROOLI_VERIFICATION_JOURNEY_SITE_DIR", siteDir)
	h := newVerificationOrders(t)
	ctx := t.Context()
	base := h.server.URL
	call := func(method, path, proof, signature string, body any, want int) checkoutResponse {
		t.Helper()
		var payload []byte
		if body != nil {
			var err error
			payload, err = json.Marshal(body)
			require.NoError(t, err)
		}
		request, err := http.NewRequestWithContext(ctx, method, base+ordersPath+path, bytes.NewReader(payload))
		require.NoError(t, err)
		request.Header.Set("Content-Type", "application/json")
		if proof != "" {
			request.Header.Set("Authorization", "Bearer "+proof)
		}
		if signature != "" {
			request.Header.Set("Payment-Signature", signature)
		}
		resp, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		if resp.StatusCode != want {
			t.Fatalf("%s %s expected %d, got %d: %.300s", method, path, want, resp.StatusCode, data)
		}
		require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
		return checkoutResponse{resp.Header, data}
	}
	var quote struct {
		Amount   int64  `json:"amount_minor"`
		Currency string `json:"currency"`
	}
	call("GET", "/offer?offer_id=company-market-scan&offer_version=1", "", "", nil, 404)
	quoted := call("GET", "/offer?offer_id=website-verification&offer_version=1", "", "", nil, 200)
	require.Equal(t, "24", quoted.Get("X-Verification-Retention-Hours"))
	require.NoError(t, json.Unmarshal(quoted.body, &quote))
	require.Equal(t, "USD", quote.Currency)
	require.Positive(t, quote.Amount)
	snapshot := call("GET", "/availability?offer_id=website-verification&offer_version=1", "", "", nil, 200)
	var availability struct {
		Mode     string                `json:"mode"`
		Capacity verification.Capacity `json:"capacity"`
		Amount   int64                 `json:"amount_minor"`
	}
	require.Equal(t, "24", snapshot.Get("X-Verification-Retention-Hours"))
	require.NoError(t, json.Unmarshal(snapshot.body, &availability))
	require.Equal(t, "sandbox", availability.Mode)
	require.Equal(t, quote.Amount, availability.Amount)
	require.True(t, availability.Capacity.Valid())
	require.Equal(t, "ready", availability.Capacity.Status)
	require.Positive(t, availability.Capacity.Available)
	if os.Getenv(verification.WorkerSlotsEnv) != "" {
		require.Equal(t, verification.LeasedWorkerSlots, availability.Capacity.Slots)
		require.Equal(t, verification.LeasedWorkerSlots, availability.Capacity.Available)
	}
	t.Logf("read-only sandbox quote %d USD minor units with %d/%d verification slots available", availability.Amount, availability.Capacity.Available, availability.Capacity.Slots)
	input := verification.Input{URL: "fixture://healthy", Profile: "standard", ExpectText: "Ready", Interaction: &verification.Interaction{Click: "Show details", ExpectText: "Details"}}
	request := func(key string, job verification.Input) map[string]any {
		return map[string]any{"offer_id": "website-verification", "offer_version": 1, "idempotency_key": key, "job_input": job,
			"door": "agent_manager_x402", "agent_manager_run_id": "2b468291-73d0-4fb4-8fd5-38afeaa21c03"}
	}
	proof := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	body := request("healthy", input)
	call("POST", "", "", "", body, 403)
	bad := request("unsafe", verification.Input{URL: "http://127.0.0.1/private", Profile: "quick"})
	call("POST", "", proof, "", bad, 422)
	override := request("override", input)
	override["amount_minor"] = 1
	call("POST", "", proof, "", override, 400)
	lookup := map[string]string{"idempotency_key": "healthy"}
	miss := call("POST", "/recover", proof, "", lookup, 404)
	call("POST", "/recover", "", "", lookup, 403)
	call("POST", "/recover", "not-a-proof", "", lookup, 403)
	call("POST", "/recover", proof, "payment", lookup, 400)
	call("POST", "/recover", proof, "", body, 400)
	unpaid := call("POST", "", proof, "", body, 402)
	payment := unpaid.payment(t, "healthy", h.server.URL, quote.Amount)
	var count int
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM service_orders").Scan(&count))
	require.Zero(t, count, "challenges must not create work or reserve an order")
	authorized := call("POST", "", proof, payment, body, 200).order(t, commerce.ServiceOrderAuthorized)
	require.Equal(t, quote.Amount, authorized.AmountMinor)
	require.Equal(t, miss.body, call("POST", "/recover", other, "", lookup, 404).body)
	recovered := call("POST", "/recover", proof, "", lookup, 200)
	require.NotContains(t, string(recovered.body), proof)
	require.NotContains(t, string(recovered.body), payment)
	require.Equal(t, authorized.ID, recovered.order(t, commerce.ServiceOrderAuthorized).ID)
	require.Equal(t, authorized.ID, call("POST", "", proof, payment, body, 200).order(t, commerce.ServiceOrderAuthorized).ID)
	call("POST", "", other, payment, body, 409)
	path := "/" + authorized.ID
	call("GET", path, other, "", nil, 403)
	call("POST", path+"/verify-capture", other, "", nil, 403)
	call("GET", path+"/result", proof, "", nil, 409)
	h.facilitator.mu.Lock()
	before := h.facilitator.attempts
	h.facilitator.loseReply = true
	h.facilitator.mu.Unlock()
	require.Zero(t, before)
	pending := call("POST", path+"/verify-capture", proof, "", nil, 503)
	require.Equal(t, "2", pending.Get("Retry-After"))
	order := call("GET", path, proof, "", nil, 200).order(t, commerce.ServiceOrderCapturePending)
	require.Empty(t, order.CaptureID)
	call("POST", path+"/cancel", proof, "", nil, 409)
	call("POST", path+"/refund-review", proof, "", nil, 409)
	require.NotEmpty(t, order.VerificationID)
	var runtimeMS, cost int64
	var verifiedDigest string
	require.NoError(t, h.db.QueryRowContext(ctx, `SELECT duration_ms,provider_cost_micros,verified_result_sha256
		FROM service_order_verification_reports JOIN service_order_private_results USING(order_id) WHERE order_id=$1`, order.ID).Scan(&runtimeMS, &cost, &verifiedDigest))
	require.Zero(t, cost)
	require.Positive(t, runtimeMS)
	require.Len(t, verifiedDigest, 64)
	call("GET", path+"/result", proof, "", nil, 409)
	// A damaged delivery blocks a second settlement call, even after a
	// previous reply was lost. Restore the exact fixture and replay it.
	var verifiedZIP []byte
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT report_zip FROM service_order_verification_reports WHERE order_id=$1", order.ID).Scan(&verifiedZIP))
	seller := h.operator(t, verificationControls{})
	support := casePath + path
	require.Equal(t, commerce.ServiceOrderCapturePending, seller.inspect(order.ID).State)
	seller.call("DELETE", support+"/result", "recent", nil, 409)
	call("DELETE", path+"/result", proof, "", nil, 409)
	seller.action(order.ID, "manual_return_required", 409)
	seller.action(order.ID, "reconcile", 409)
	seller.action(order.ID, "void_unverified", 409)
	_, err := h.db.ExecContext(ctx, "UPDATE service_order_verification_reports SET report_zip=$1 WHERE order_id=$2", []byte("corrupt"), order.ID)
	require.NoError(t, err)
	require.Equal(t, "damaged", seller.inspect(order.ID).Archive)
	call("POST", path+"/verify-capture", proof, "", nil, 422)
	seller.action(order.ID, "retry_capture", 422)
	// Treasury itself is still uncertain here. Observation cannot dispatch.
	seller.action(order.ID, "observe_capture", 503)
	require.Equal(t, commerce.ServiceOrderCapturePending, seller.inspect(order.ID).State)
	seller.call("PUT", support+"/result", "admin", verifiedZIP, 403)
	seller.call("PUT", support+"/result", "forwarded", verifiedZIP, 403)
	seller.call("PUT", support+"/result", "recent", []byte("unrelated"), 422)
	seller.call("PUT", support+"/result", "recent", map[string]string{"path": "/tmp/not-a-file"}, 415)
	// A replacement ZIP plus matching mutable digest still disagrees with
	// the original verification event. Only the original can be restored.
	_, err = h.db.ExecContext(ctx, "UPDATE service_order_private_results SET verified_result_sha256=$1 WHERE order_id=$2", verification.Digest([]byte("corrupt")), order.ID)
	require.NoError(t, err)
	seller.action(order.ID, "retry_capture", 422)
	seller.call("PUT", support+"/result", "recent", []byte("corrupt"), 422)
	seller.call("PUT", support+"/result", "recent", verifiedZIP, 200)
	seller.call("PUT", support+"/result", "recent", verifiedZIP, 200)
	require.Equal(t, verifiedDigest, seller.inspect(order.ID).SHA256)
	// Recompose every LPBS client after losing the first settle response.
	// Seller recovery may retry the same authorization only.
	restarted := httptest.NewServer(h.compose())
	t.Cleanup(restarted.Close)
	base = restarted.URL
	seller = h.operator(t, verificationControls{})
	seller.action(order.ID, "retry_capture", 200)
	seller.action(order.ID, "retry_capture", 409)
	require.Equal(t, commerce.ServiceOrderLedgerPending, seller.inspect(order.ID).State)
	seller.action(order.ID, "reconcile", 503)
	t.Log("Damaged delivery blocked buyer and administrator settlement retries. Original archive restored against the immutable verification event. Seller resumed the existing capture only.")
	paid := call("POST", path+"/verify-capture", proof, "", nil, 200).order(t, commerce.ServiceOrderLedgerPending)
	require.Equal(t, order.VerificationID, paid.VerificationID)
	require.Equal(t, "treasury-x402-inflow:"+paid.CaptureID, paid.TreasuryExternalID)
	require.Equal(t, paid.CaptureID, call("POST", path+"/verify-capture", proof, "", nil, 200).order(t, commerce.ServiceOrderLedgerPending).CaptureID)
	call("GET", path+"/result", proof, "", nil, 409)
	call("POST", path+"/reconcile", proof, "", nil, 503)
	postTreasury := func() {
		t.Helper()
		delivery, err := http.Post(h.treasury+"/__journey/drain", "application/json", nil)
		require.NoError(t, err)
		result, _ := io.ReadAll(delivery.Body)
		delivery.Body.Close()
		require.Equal(t, 204, delivery.StatusCode, string(result))
	}
	postTreasury()
	postTreasury()
	first := raceReconciliation(t, base+ordersPath+path+"/reconcile", proof)
	require.NotEmpty(t, first.LedgerPostingID)
	require.NotEmpty(t, first.LedgerReceiptID)
	require.Equal(t, first.LedgerReceiptID, call("POST", path+"/reconcile", proof, "", nil, 200).order(t, commerce.ServiceOrderReconciled).LedgerReceiptID)
	require.Empty(t, call("GET", path+"/result", other, "", nil, 403).Get("X-Verification-Checks"))
	call("POST", path+"/accept", proof, "", map[string]string{"result_sha256": verifiedDigest}, 409)
	zipResult := call("GET", path+"/result", proof, "", nil, 200)
	report := zipResult.verifyZIP(t, input, verification.Passed)
	require.Equal(t, runtimeMS, report.DurationMS)
	require.Equal(t, verifiedDigest, zipResult.Get("X-Content-SHA256"))
	require.Equal(t, zipResult.body, call("GET", path+"/result", proof, "", nil, 200).body)
	call("POST", path+"/accept", proof, "", map[string]string{"result_sha256": strings.Repeat("0", 64)}, 422)
	accept := map[string]string{"result_sha256": verifiedDigest}
	receipt := call("POST", path+"/accept", proof, "", accept, 200)
	require.JSONEq(t, string(receipt.body), string(call("POST", path+"/accept", proof, "", accept, 200).body))
	postings, err := listJourneyLedgerPostings(ctx, h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 1)
	posting := postings.Msg.Postings[0]
	require.Equal(t, first.LedgerPostingID, posting.Id)
	require.Equal(t, "treasury", posting.Actor)
	require.Equal(t, "treasury", posting.Event.AdapterId)
	require.Equal(t, first.TreasuryExternalID, posting.Event.ExternalId)
	require.Equal(t, quote.Amount, posting.Event.AmountMinor)
	require.Equal(t, quote.Currency, posting.Event.Currency)
	require.Equal(t, "test.service_order.treasury_x402", posting.Event.Category)
	require.Equal(t, sharedpb.Basis_BASIS_DERIVED, posting.Event.Basis)
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT count(*) FROM service_order_ledger_outbox WHERE order_id=$1", first.ID).Scan(&count))
	require.Zero(t, count, "LPBS must not emit a second seller posting")
	_, err = h.db.ExecContext(ctx, "UPDATE service_order_verification_reports SET report_zip=$1 WHERE order_id=$2", []byte("tampered"), first.ID)
	require.NoError(t, err)
	call("GET", path+"/result", proof, "", nil, 422)
	removed, err := h.db.ExecContext(ctx, "DELETE FROM service_order_verification_reports WHERE order_id=$1", first.ID)
	require.NoError(t, err)
	countRemoved, err := removed.RowsAffected()
	require.NoError(t, err)
	require.EqualValues(t, 1, countRemoved)
	require.Equal(t, "missing", seller.inspect(first.ID).Archive)
	seller.call("PUT", support+"/result", "recent", verifiedZIP, 200)
	restoredZIP := call("GET", path+"/result", proof, "", nil, 200)
	require.Equal(t, zipResult.body, restoredZIP.body)
	require.Equal(t, zipResult.Get("X-Verification-Expires-At"), restoredZIP.Get("X-Verification-Expires-At"))
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT count(*) FROM service_order_events WHERE order_id=$1 AND event_kind='verification_restored'", first.ID).Scan(&count))
	require.Equal(t, 1, count)
	base = h.server.URL
	// Refuse an unapproved site before issuing a payment challenge.
	blocked := request("denied", verification.Input{URL: "https://unapproved.example/private", Profile: "quick"})
	denied := call("POST", "", other, "", blocked, 403)
	require.Empty(t, denied.Get("Payment-Required"))
	hosted := input
	hosted.URL = "https://example.com/release"
	check := func(job verification.Input) map[string]any {
		return map[string]any{"offer_id": "website-verification", "offer_version": 1, "job_input": job}
	}
	checkOwnership := func(token string, job verification.Input, status string) {
		t.Helper()
		response := call("POST", "/preflight", token, "", check(job), 200)
		var result verification.Preflight
		require.NoError(t, json.Unmarshal(response.body, &result))
		require.True(t, result.Valid())
		require.Equal(t, status, result.Status)
	}
	publish := func(token string) (verification.SiteGrant, string) {
		t.Helper()
		response := call("POST", "/site-challenge", token, "", check(hosted), 200)
		var challenge struct {
			Mode  string                 `json:"mode"`
			Path  string                 `json:"path"`
			Grant verification.SiteGrant `json:"grant"`
		}
		require.NoError(t, json.Unmarshal(response.body, &challenge))
		require.Equal(t, "sandbox", challenge.Mode)
		expectedDigest := verification.Digest([]byte(token))
		expected, err := verification.SiteBinding(expectedDigest, hosted)
		require.NoError(t, err)
		require.Equal(t, expected, challenge.Grant.Binding)
		require.Equal(t, challenge.Grant.Path(), challenge.Path)
		require.NotContains(t, string(response.body), token)
		require.NotContains(t, string(response.body), expectedDigest)
		path := filepath.Join(siteDir, challenge.Path)
		data, err := json.Marshal(challenge.Grant)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
		require.NoError(t, os.WriteFile(path, data, 0600))
		return challenge.Grant, path
	}
	call("POST", "/site-challenge", "", "", check(hosted), 403)
	call("POST", "/site-challenge", other, "", check(input), 400)
	call("POST", "/site-challenge", other, "fake", check(hosted), 400)
	checkOwnership(other, hosted, "denied")
	noAuthority := request("ungranted", hosted)
	call("POST", "", other, "fake-signature", noAuthority, 403)
	_, grantPath := publish(other)
	checkOwnership(other, hosted, "ready")
	changed := hosted
	changed.ExpectText = "different site content"
	checkOwnership(other, changed, "denied")
	checkOwnership(strings.Repeat("d", 64), hosted, "denied")
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT count(*) FROM service_orders").Scan(&count))
	require.Equal(t, 1, count, "site checks must not insert an order")
	revoked := request("revoked", hosted)
	revokedSig := call("POST", "", other, "", revoked, 402).payment(t, "revoked", base, quote.Amount)
	refused := call("POST", "", other, revokedSig, revoked, 200).order(t, commerce.ServiceOrderAuthorized)
	require.NoError(t, os.Rename(grantPath, grantPath+".revoked"))
	require.Equal(t, refused.ID, call("POST", "", other, revokedSig, revoked, 200).order(t, commerce.ServiceOrderAuthorized).ID)
	for range 2 {
		released := call("POST", "/"+refused.ID+"/verify-capture", other, "", nil, 200).order(t, commerce.ServiceOrderVoided)
		require.Empty(t, released.CaptureID)
	}
	call("GET", "/"+refused.ID+"/result", other, "", nil, 409)
	h.facilitator.mu.Lock()
	attempts, transfers := h.facilitator.attempts, len(h.facilitator.transfers)
	h.facilitator.mu.Unlock()
	require.Equal(t, 2, attempts)
	require.Equal(t, 1, transfers)
	t.Logf("simulated x402 replay after lost reply: %d attempts, %d effective transfer, %d %s minor units, 1 Treasury posting, 0 LPBS copies", attempts, transfers, quote.Amount, quote.Currency)
	// A site defect is the buyer's answer and remains deliverable on the MCP door.
	broken := input
	broken.URL = "fixture://broken"
	mcpBody := request("healthy", broken)
	mcpBody["door"] = "mcp"
	delete(mcpBody, "agent_manager_run_id")
	mcpProof := strings.Repeat("c", 64)
	mcp := call("POST", "", mcpProof, "", mcpBody, 200).order(t, commerce.ServiceOrderAuthorized)
	require.NotEqual(t, mcp.ID, first.ID)
	require.Equal(t, mcp.ID, call("POST", "/recover", mcpProof, "", lookup, 200).order(t, commerce.ServiceOrderAuthorized).ID)
	require.Equal(t, first.ID, call("POST", "/recover", proof, "", lookup, 200).order(t, commerce.ServiceOrderReconciled).ID)
	t.Log("independent buyers reused one CI label without sharing a job, payment or result")
	path = "/" + mcp.ID
	call("POST", path+"/verify-capture", mcpProof, "", nil, 200).order(t, commerce.ServiceOrderLedgerPending)
	// A modified outbox row cannot be used to change the accepted quote.
	_, err = h.db.ExecContext(ctx, "UPDATE service_order_ledger_outbox SET amount_minor=amount_minor+1 WHERE order_id=$1", mcp.ID)
	require.NoError(t, err)
	call("POST", path+"/reconcile", mcpProof, "", nil, 422)
	_, err = h.db.ExecContext(ctx, "UPDATE service_order_ledger_outbox SET amount_minor=$1 WHERE order_id=$2", quote.Amount, mcp.ID)
	require.NoError(t, err)
	reconciled := raceReconciliation(t, base+ordersPath+path+"/reconcile", mcpProof)
	require.Equal(t, reconciled.LedgerReceiptID, call("POST", path+"/reconcile", mcpProof, "", nil, 200).order(t, commerce.ServiceOrderReconciled).LedgerReceiptID)
	call("GET", path+"/result", mcpProof, "", nil, 200).verifyZIP(t, broken, verification.Failed)
	postings, err = listJourneyLedgerPostings(ctx, h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 2)
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT count(*) FROM service_order_verification_reports").Scan(&count))
	require.Equal(t, 2, count)
	siteProof := strings.Repeat("d", 64)
	grant, hostedGrantPath := publish(siteProof)
	siteOrder := request("hosted", hosted)
	siteSignature := call("POST", "", siteProof, "", siteOrder, 402).payment(t, "hosted", base, quote.Amount)
	sale := call("POST", "", siteProof, siteSignature, siteOrder, 200).order(t, commerce.ServiceOrderAuthorized)
	path = "/" + sale.ID
	call("POST", path+"/verify-capture", siteProof, "", nil, 200).order(t, commerce.ServiceOrderLedgerPending)
	call("POST", path+"/reconcile", siteProof, "", nil, 503)
	postTreasury()
	call("POST", path+"/reconcile", siteProof, "", nil, 200).order(t, commerce.ServiceOrderReconciled)
	observed := call("GET", path+"/result", siteProof, "", nil, 200).verifyZIP(t, hosted, verification.Passed)
	require.NotNil(t, observed.SiteGrant)
	require.Equal(t, grant.Binding, observed.SiteGrant.Binding)
	require.NoError(t, os.Rename(hostedGrantPath, hostedGrantPath+".revoked"))
	restored := call("POST", "/recover", siteProof, "", map[string]string{"idempotency_key": "hosted"}, 200).order(t, commerce.ServiceOrderReconciled)
	require.Equal(t, sale.ID, restored.ID)
	expect, err := json.Marshal(hosted)
	require.NoError(t, err)
	require.JSONEq(t, string(expect), string(restored.JobInput))
	t.Log("a buyer with a lost response recovered the original job by key after grant revocation, unknown and wrong buyer looked identical")
	postings, err = listJourneyLedgerPostings(ctx, h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 3)
	t.Log("verified three private reports, three seller postings, one pre-payment denial and a revoked authorization voided without transfer")

	// A completed token transfer can only open a seller review. Never
	// simulate that a payer received a refund, or withhold their result.
	call("POST", path+"/refund", siteProof, "", nil, 409)
	call("POST", path+"/refund-review", proof, "", nil, 403)
	call("POST", path+"/refund-review", siteProof, "", map[string]string{"address": "attacker"}, 400)
	reviewReply := call("POST", path+"/refund-review", siteProof, "", nil, 202)
	require.JSONEq(t, string(reviewReply.body), string(call("POST", path+"/refund-review", siteProof, "", nil, 202).body))
	var review commerce.X402RefundReview
	require.NoError(t, json.Unmarshal(reviewReply.body, &review))
	require.Equal(t, restored.CaptureID, review.CaptureID)
	require.Equal(t, quote.Amount, review.AmountMinor)
	require.Equal(t, "requested", review.Status)
	require.Equal(t, "sandbox", review.Mode)
	require.NotEmpty(t, review.RequestedAt)
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT count(*) FROM service_order_events WHERE order_id=$1 AND event_kind='refund_review_requested'", sale.ID).Scan(&count))
	require.Equal(t, 1, count)
	call("GET", path+"/result", siteProof, "", nil, 200).verifyZIP(t, hosted, verification.Passed)

	require.Equal(t, "requested", seller.inspect(sale.ID).RefundReview)
	seller.action(sale.ID, "resume_refund", 409)
	seller.action(sale.ID, "manual_return_required", 200)
	seller.action(sale.ID, "manual_return_required", 200)
	seller.action(sale.ID, "declined", 409)
	require.NoError(t, json.Unmarshal(call("POST", path+"/refund-review", siteProof, "", nil, 200).body, &review))
	require.Equal(t, "manual_return_required", review.Status)
	require.NotNil(t, review.DecidedAt)
	require.Empty(t, seller.inspect(sale.ID).RefundPostingID)
	require.Equal(t, "manual_return_required", seller.inspect(sale.ID).RefundReview)
	seller.call("GET", casePath, "admin", nil, 200)
	call("DELETE", path+"/result", siteProof, "", nil, 200)
	require.Equal(t, "manual_return_required", seller.inspect(sale.ID).RefundReview)
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT count(*) FROM service_orders WHERE id=$1 AND job_payload::text LIKE '%example.com%'", sale.ID).Scan(&count))
	require.Zero(t, count, "hosted target retained after removal")
	t.Log("Admin-only x402 review disposition survived report deletion. No reversal or booking was represented as completed.")
	// A pre-capture buyer cancellation is terminal, including a lost reply.
	cancelProof := strings.Repeat("e", 64)
	cancelBody := request("cancel", input)
	cancelSig := call("POST", "", cancelProof, "", cancelBody, 402).payment(t, "cancel", base, quote.Amount)
	cancelOrder := call("POST", "", cancelProof, cancelSig, cancelBody, 200).order(t, commerce.ServiceOrderAuthorized)
	path = "/" + cancelOrder.ID
	call("POST", path+"/cancel", other, "", nil, 403)
	call("POST", path+"/cancel", cancelProof, "", map[string]any{"amount_minor": 1}, 400)
	for _, action := range []string{"/cancel", "/cancel", "/verify-capture"} {
		canceled := call("POST", path+action, cancelProof, "", nil, 200).order(t, commerce.ServiceOrderVoided)
		require.Empty(t, canceled.CaptureID)
		require.Empty(t, canceled.VerificationID)
	}
	call("GET", path+"/result", cancelProof, "", nil, 409)
	h.facilitator.mu.Lock()
	transfers = len(h.facilitator.transfers)
	h.facilitator.mu.Unlock()
	require.Equal(t, 2, transfers)

	// A simulated local test capture uses the existing separate negative
	// posting. Replay cannot turn this into a second offset.
	path = "/" + mcp.ID
	call("POST", path+"/refund-review", mcpProof, "", nil, 409)
	call("POST", path+"/refund", other, "", nil, 403)
	refund := call("POST", path+"/refund", mcpProof, "", nil, 200).order(t, commerce.ServiceOrderRefunded)
	require.NotEmpty(t, refund.RefundReceiptID)
	require.Equal(t, refund.RefundReceiptID, call("POST", path+"/refund", mcpProof, "", nil, 200).order(t, commerce.ServiceOrderRefunded).RefundReceiptID)
	call("GET", path+"/result", mcpProof, "", nil, 409)
	postings, err = listJourneyLedgerPostings(ctx, h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 4)
	var net int64
	for _, entry := range postings.Msg.Postings {
		net += entry.Event.AmountMinor
		if entry.Id == refund.RefundPostingID {
			require.Equal(t, -quote.Amount, entry.Event.AmountMinor)
		}
	}
	require.Equal(t, 2*quote.Amount, net)
	t.Log("before capture cancellation voided once, unknown payment cancellation refused, confirmed x402 review recorded once without reversal, local refund offset exactly one posting")

	// The facilitator can refuse a previously verified authorization.
	// Do not return success, issue the report or retry an explicit refusal.
	h.facilitator.mu.Lock()
	h.facilitator.refuseSettlement = true
	before = h.facilitator.attempts
	h.facilitator.mu.Unlock()
	declineProof := strings.Repeat("f", 64)
	declineBody := request("refused", input)
	delete(declineBody, "agent_manager_run_id")
	declineBody["door"] = "x402"
	declineSig := call("POST", "", declineProof, "", declineBody, 402).payment(t, "refused", base, quote.Amount)
	for range 2 {
		refusal := call("POST", "", declineProof, declineSig, declineBody, 402)
		require.Empty(t, refusal.Get("Payment-Required"))
		raw, err := base64.StdEncoding.DecodeString(refusal.Get("Payment-Response"))
		require.NoError(t, err)
		require.JSONEq(t, `{"success":false,"network":"eip155:8453","errorReason":"invalid_transaction_state","transaction":""}`, string(raw))
	}
	declined := call("POST", "/recover", declineProof, "", map[string]string{"idempotency_key": "refused"}, 200).order(t, commerce.ServiceOrderDeclined)
	require.Empty(t, declined.CaptureID)
	require.NotEmpty(t, declined.VerificationID)
	call("GET", "/"+declined.ID+"/result", declineProof, "", nil, 409)
	h.facilitator.mu.Lock()
	attempts, transfers = h.facilitator.attempts, len(h.facilitator.transfers)
	h.facilitator.mu.Unlock()
	require.Equal(t, before+1, attempts)
	require.Equal(t, 2, transfers)
	postings, err = listJourneyLedgerPostings(ctx, h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 4)
	t.Log("declined settlement stayed declined on signed retry. No new challenge, transfer, posting or deliverable")
	sweep := seller.cleanup()
	require.Equal(t, 4, sweep.Erased)
	require.Zero(t, sweep.Pending)
	for _, id := range []string{declined.ID, refused.ID, cancelOrder.ID, mcp.ID} {
		c := seller.inspect(id)
		require.Equal(t, "removed", c.Archive)
		require.NotNil(t, c.WorkerErasedAt)
	}
	require.Equal(t, "refunded", seller.inspect(mcp.ID).Reason)
	call("GET", "/"+mcp.ID, mcpProof, "", nil, 410)
	call("GET", "/"+declined.ID, declineProof, "", nil, 410)
	call("GET", "/"+cancelOrder.ID, cancelProof, "", nil, 410)
	require.Zero(t, seller.cleanup().Examined)
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT count(*) FROM service_orders WHERE job_payload::text LIKE '%example.com%'").Scan(&count))
	require.Zero(t, count, "the second order for that origin still retained the page after void cleanup")
	t.Log("Removed voided, declined and locally refunded evidence. Second cleanup had no remaining work.")

	// A different failure: Treasury has the committed receipt but LPBS lost
	// the reply, and then its own seller archive went missing. Recover the
	// receipt to support review, without re-entering the settlement path.
	h.facilitator.mu.Lock()
	h.facilitator.refuseSettlement = false
	before = h.facilitator.attempts
	h.facilitator.mu.Unlock()
	dropped := &missingSettlementReply{}
	observer := h.operator(t, verificationControls{treasuryClient: &http.Client{Transport: dropped}})
	base = observer.url
	lostProof := strings.Repeat("9", 64)
	lostOrder := request("known-to-treasury", input)
	lostSignature := call("POST", "", lostProof, "", lostOrder, 402).payment(t, "known-to-treasury", h.server.URL, quote.Amount)
	lost := call("POST", "", lostProof, lostSignature, lostOrder, 200).order(t, commerce.ServiceOrderAuthorized)
	path = "/" + lost.ID
	call("POST", path+"/verify-capture", lostProof, "", nil, 503)
	require.Equal(t, commerce.ServiceOrderCapturePending, observer.inspect(lost.ID).State)
	_, err = h.db.ExecContext(ctx, "DELETE FROM service_order_verification_reports WHERE order_id=$1", lost.ID)
	require.NoError(t, err)
	observer.action(lost.ID, "retry_capture", 422)
	observer.action(lost.ID, "observe_capture", 200)
	confirmed := observer.inspect(lost.ID)
	require.Equal(t, commerce.ServiceOrderLedgerPending, confirmed.State)
	require.Equal(t, "missing", confirmed.Archive)
	require.NotEmpty(t, confirmed.CaptureID)
	observer.action(lost.ID, "observe_capture", 409)
	postTreasury()
	observer.action(lost.ID, "reconcile", 200)
	confirmed = observer.inspect(lost.ID)
	require.Equal(t, commerce.ServiceOrderReconciled, confirmed.State)
	require.NotEmpty(t, confirmed.ReceiptID)
	require.False(t, confirmed.Issued)
	call("GET", path+"/result", lostProof, "", nil, 422)
	call("POST", path+"/refund-review", lostProof, "", nil, 202)
	observer.action(lost.ID, "manual_return_required", 200)
	require.EqualValues(t, 1, dropped.settles.Load())
	require.EqualValues(t, 1, dropped.status.Load())
	h.facilitator.mu.Lock()
	attempts, transfers = h.facilitator.attempts, len(h.facilitator.transfers)
	h.facilitator.mu.Unlock()
	require.Equal(t, before+1, attempts)
	require.Equal(t, 3, transfers)
	postings, err = listJourneyLedgerPostings(ctx, h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 5)
	t.Log("Treasury committed but LPBS lost its reply and delivery. One read-only observation linked the original capture, one seller posting, zero settlement retries, no invalid ZIP or reversal. Human return required.")
}

// A checkout is a new admission even when it targets an included fixture.
// Do not issue a payment challenge or reserve work on a draining rental.
func TestWebsiteVerificationDrainedWorker(t *testing.T) {
	t.Setenv(verification.WorkerSlotsEnv, "1")
	t.Setenv(verification.WorkerDrainAtEnv, time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano))
	h := newVerificationOrders(t)
	base := h.server.URL + ordersPath
	res, err := http.Get(base + "/availability?offer_id=website-verification&offer_version=1")
	require.NoError(t, err)
	var current struct {
		Capacity verification.Capacity `json:"capacity"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&current))
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, verification.Capacity{Status: verification.Unavailable}, current.Capacity)
	for _, door := range []string{"agent_manager_x402", "mcp"} {
		order := map[string]any{"offer_id": "website-verification", "offer_version": 1, "door": door, "idempotency_key": "drained-" + door, "job_input": verification.Input{URL: "fixture://healthy", Profile: "quick"}}
		if door == "agent_manager_x402" {
			order["agent_manager_run_id"] = "2b468291-73d0-4fb4-8fd5-38afeaa21c03"
		}
		body, err := json.Marshal(order)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base, bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+strings.Repeat("d", 64))
		res, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
		require.Empty(t, res.Header.Get("Payment-Required"))
	}
	var count int
	require.NoError(t, h.db.QueryRowContext(t.Context(), "SELECT count(*) FROM service_orders").Scan(&count))
	require.Zero(t, count)
	h.facilitator.mu.Lock()
	defer h.facilitator.mu.Unlock()
	require.Zero(t, h.facilitator.attempts)
	require.Empty(t, h.facilitator.transfers)
	t.Log("expired worker rejected x402 and MCP before a challenge, order, hold or transfer")
}
