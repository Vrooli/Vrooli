//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/commerce"
)

// Run the ordinary HTTPS handler and its durable state machine with private,
// synthetic service peers. No facilitator, seller account or wallet is used.
func TestApprovedVerificationCheckout(t *testing.T) {
	db := newSpineDB(t).db
	migration, err := os.ReadFile("../internal/commerce/approved_verification.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(migration))
		require.NoError(t, err)
	}
	const origin = "https://seller.example"
	const resource = origin + x402order.OrdersPath
	const payer = "0x4444444444444444444444444444444444444444"
	const price = "website-verification-v1"
	const reportID = "309f49fd-6ad9-4d1d-ace2-14dcc33f5530"
	const imagePath = verification.Path + "/" + reportID + "/evidence/desktop"
	input := verification.Input{URL: "https://example.com/release", Profile: "quick"}
	proof := strings.Repeat("f", 64)
	var picture bytes.Buffer
	require.NoError(t, jpeg.Encode(&picture, image.NewGray(image.Rect(0, 0, 1440, 900)), nil))
	var jobs, settles atomic.Int32
	var confirmed, erased atomic.Bool
	cutoff := time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339Nano)
	worker := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(verification.IsolationHeader, verification.DedicatedIsolation)
		w.Header().Set(verification.LeaseCutoffHeader, cutoff)
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET " + verification.CapacityPath:
			fmt.Fprint(w, `{"status":"ready","slots":1,"available":1}`)
		case "POST " + verification.PreflightPath:
			fmt.Fprint(w, `{"status":"ready","reason":"site_authorized"}`)
		case "POST " + verification.Path:
			jobs.Add(1)
			now := time.Now().UTC()
			grant, err := verification.SiteGrantFor(r.Header.Get(verification.SiteBindingHeader), input, now.Add(time.Hour))
			if err != nil {
				http.Error(w, "grant", 403)
				return
			}
			report := verification.Report{ID: reportID, Key: r.Header.Get("Idempotency-Key"), URL: input.URL, Profile: input.Profile, InputSHA256: input.Fingerprint(), SiteGrant: &grant, StartedAt: now, DurationMS: 123, Status: verification.Passed,
				Evidence: []verification.Evidence{{Viewport: "desktop", Path: imagePath, MediaType: "image/jpeg", SHA256: verification.Digest(picture.Bytes()), Bytes: picture.Len(), Width: 1440, Height: 900}}}
			for _, name := range input.RequiredChecks() {
				report.Checks = append(report.Checks, verification.Check{Viewport: "desktop", Name: name, Status: verification.Passed})
			}
			_ = json.NewEncoder(w).Encode(report)
		case "GET " + imagePath:
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(picture.Bytes())
		case "DELETE " + verification.Path:
			erased.Store(true)
			w.WriteHeader(204)
		default:
			http.NotFound(w, r)
		}
	}))
	defer worker.Close()
	challenge := fmt.Sprintf(`{"accepts":[{"amount":"1000000","asset":"%s","extra":{"assetTransferMethod":"eip3009","name":"USD Coin","version":"2"},"maxTimeoutSeconds":300,"network":"eip155:8453","payTo":"0x3333333333333333333333333333333333333333","scheme":"exact"}],"extensions":{},"resource":{"description":"fixture","mimeType":"application/json","url":"%s"},"x402Version":2}`, x402order.BaseUSDC, resource)
	tx := "0x" + strings.Repeat("b", 64)
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/proposal-preview/service-offer":
			if r.Header.Get("X-Vrooli-Service-Quote") != "production" {
				http.NotFound(w, r)
				return
			}
			fmt.Fprint(w, `{"offer":{"id":"website-verification","version":1,"delivery":{"retrieval_hours":24},"checkout_mode":"production","operator_approval":"approved","legal":{"status":"pass"},"x402_price_id":"website-verification-v1","proposed_price":{"amount_minor":100,"currency":"USD"}}}`)
		case "/api/v1/x402/authorizations/verify", "/api/v1/x402/authorizations/hold/settle":
			var in commerce.TreasuryX402VerifyRequest
			if r.Header.Get(x402order.ModeHeader) != "production" || json.NewDecoder(r.Body).Decode(&in) != nil {
				http.Error(w, "mode", 409)
				return
			}
			if in.OrderID == "" {
				w.Header().Set("Payment-Required", base64.StdEncoding.EncodeToString([]byte(challenge)))
				w.WriteHeader(402)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/verify") {
				_ = json.NewEncoder(w).Encode(commerce.TreasuryX402Authorization{AdmissionID: "hold", PriceID: price, Payer: payer, Network: x402order.Network, ResourceID: in.ResourceID, OrderID: in.OrderID, JobID: in.JobID, Mode: "production", Status: "authorized"})
				return
			}
			out := commerce.TreasuryX402Settlement{AdmissionID: "hold", PriceID: price, Payer: payer, Network: x402order.Network, ResourceID: in.ResourceID, OrderID: in.OrderID, JobID: in.JobID, Mode: "production", Status: "authorized"}
			if strings.HasSuffix(r.URL.Path, "/settle") {
				if !erased.Load() {
					http.Error(w, "worker handoff incomplete", 409)
					return
				}
				settles.Add(1)
				out.Status, out.Transaction = "settled", tx
			}
			_ = json.NewEncoder(w).Encode(out)
		case "/api/v1/x402/receipts":
			_ = json.NewEncoder(w).Encode(commerce.TreasuryX402Receipt{ExternalID: "treasury-x402-inflow:" + tx, PostingID: "posting", ReceiptID: "receipt", AcceptedAt: time.Now().UTC(), AmountMinor: 100, Currency: "USD", Basis: x402order.PostingBasis(confirmed.Load())})
		default:
			http.NotFound(w, r)
		}
	}))
	defer owner.Close()
	token := serviceOrderJourneyToken("synthetic")
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: worker.Certificate().Raw})
	verifier, err := commerce.NewDedicatedWebsiteVerification(worker.URL, token, cert)
	require.NoError(t, err)
	treasury, err := commerce.NewTreasuryX402HTTPClient(owner.URL, token, nil)
	require.NoError(t, err)
	receipts, err := commerce.NewTreasuryX402ReceiptReader(owner.URL, token, nil)
	require.NoError(t, err)
	offers, err := servicequote.NewApprovedClient(owner.URL, nil)
	require.NoError(t, err)
	service, err := commerce.NewApprovedVerificationOrders(db, verifier, treasury, receipts, resource)
	require.NoError(t, err)
	api, err := serviceorders.NewApprovedHandler(service, offers, nil)
	require.NoError(t, err)
	request := func(method, path, buyer, body, payment string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+buyer)
		req.Header.Set("Content-Type", "application/json")
		if payment != "" {
			req.Header.Set("Payment-Signature", payment)
		}
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		return w
	}
	const body = `{"offer_id":"website-verification","offer_version":1,"door":"x402","idempotency_key":"release-one","job_input":{"url":"https://example.com/release","profile":"quick"}}`
	for _, wrong := range []string{"http://seller.example", "https://other.example"} {
		require.Equal(t, 403, request("POST", wrong+x402order.OrdersPath, proof, body, "").Code)
	}
	quote := request("POST", resource, proof, body, "")
	require.Equal(t, 402, quote.Code, quote.Body.String())
	signed := checkoutResponse{Header: quote.Header()}.payment(t, "once", origin, 100)
	require.Zero(t, jobs.Load())
	var order commerce.ServiceOrder
	var receipt string
	for range 2 {
		paid := request("POST", resource, proof, body, signed)
		require.Equal(t, 200, paid.Code, paid.Body.String())
		require.NoError(t, json.Unmarshal(paid.Body.Bytes(), &order))
		require.Equal(t, "production", order.Mode)
		require.Equal(t, commerce.ServiceOrderLedgerPending, order.State)
		if receipt != "" {
			require.Equal(t, receipt, paid.Header().Get("Payment-Response"))
		}
		receipt = paid.Header().Get("Payment-Response")
		require.NotEmpty(t, receipt)
	}
	require.EqualValues(t, 1, jobs.Load())
	require.EqualValues(t, 1, settles.Load())
	url := resource + "/" + order.ID
	require.NotEqual(t, 200, request("POST", url+"/reconcile", proof, "", "").Code)
	require.Equal(t, 409, request("GET", url+"/result", proof, "", "").Code)
	confirmed.Store(true)
	reconciled := request("POST", url+"/reconcile", proof, "", "")
	require.Equal(t, 200, reconciled.Code, reconciled.Body.String())
	require.Equal(t, 403, request("GET", url+"/result", strings.Repeat("a", 64), "", "").Code)
	zip := request("GET", url+"/result", proof, "", "")
	require.Equal(t, 200, zip.Code, zip.Body.String())
	require.Equal(t, "application/zip", zip.Header().Get("Content-Type"))
	recovered := request("POST", resource+"/recover", proof, `{"idempotency_key":"release-one"}`, "")
	require.Equal(t, 200, recovered.Code)
	require.Equal(t, receipt, recovered.Header().Get("Payment-Response"))
	require.Equal(t, 200, request("DELETE", url+"/result", proof, "", "").Code)
	require.Equal(t, 410, request("GET", url+"/result", proof, "", "").Code)
}
