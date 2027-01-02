//go:build lpbs_qualification

package journeytest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"

	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/commerce"
)

const guestOrderRoot = "/opt/verification-orders"

func inVerificationGuest() bool {
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") != "1" {
		return false
	}
	product, err := os.ReadFile("/sys/class/dmi/id/product_name")
	here, cwdErr := os.Getwd()
	return err == nil && strings.TrimSpace(string(product)) == "VrooliOfflineVerification" && cwdErr == nil && here == guestOrderRoot+"/landing-page-business-suite/api/journeytest"
}

// Each scenario owns its test server, auth checks, persistent stores and HTTP
// implementation. The parent owns the process lifetime through stdin.
func orderPeer(t *testing.T, scenario, pkg, tag, test, gate, prefix string, config map[string]string) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "peer.test")
	build := exec.Command("go", "test", "-c", "-o", binary, "-tags", tag, pkg)
	build.Dir = filepath.Join("../../..", scenario, "api")
	build.Env = append(os.Environ(), "GOWORK=off")
	if inVerificationGuest() {
		binary = filepath.Join(guestOrderRoot, scenario, "api", "peer.test")
	} else if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build %s fixture: %v %s", scenario, err, out)
	}
	cmd := exec.Command(binary, "-test.run=^"+test+"$", "-test.timeout=5m")
	cmd.Dir = build.Dir
	cmd.Env = append(build.Env, gate+"=1")
	input, err := cmd.StdinPipe()
	require.NoError(t, err)
	output, err := cmd.StdoutPipe()
	require.NoError(t, err)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("%s fixture exited: %v %s", scenario, err, stderr.String())
		}
	})
	if config != nil {
		require.NoError(t, json.NewEncoder(input).Encode(config))
	}
	scanner := bufio.NewScanner(output)
	var startup strings.Builder
	for scanner.Scan() {
		if value, ok := strings.CutPrefix(scanner.Text(), prefix+"="); ok {
			go func() { _, _ = io.Copy(io.Discard, output) }()
			return value
		}
		startup.WriteString(scanner.Text() + "\n")
	}
	t.Fatalf("%s did not start: %s", scenario, startup.String())
	return ""
}

type orderFacilitator struct {
	mu               sync.Mutex
	transfers        map[string]string
	attempts         int
	loseReply        bool
	refuseSettlement bool
	verifySigned     func([]byte) (string, bool)
}

// No chain or wallet. This double recognizes only synthetic messages and
// implements the facilitator's exact, once-per-nonce settlement contract.
func (f *orderFacilitator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version int `json:"x402Version"`
		Payment struct {
			Payload struct {
				Signature     string `json:"signature"`
				Authorization struct {
					Nonce string `json:"nonce"`
				} `json:"authorization"`
			} `json:"payload"`
		} `json:"paymentPayload"`
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<10))
	if err != nil || json.Unmarshal(raw, &req) != nil || req.Version != 2 {
		http.Error(w, "invalid fixture payment", 400)
		return
	}
	nonce := req.Payment.Payload.Authorization.Nonce
	valid := req.Payment.Payload.Signature == "verification-test" && nonce != ""
	w.Header().Set("Content-Type", "application/json")
	payer := "0x4444444444444444444444444444444444444444"
	f.mu.Lock()
	verify := f.verifySigned
	f.mu.Unlock()
	if verify != nil {
		payer, valid = verify(raw)
	}
	if r.URL.Path == "/verify" {
		_ = json.NewEncoder(w).Encode(map[string]any{"isValid": valid, "payer": payer})
		return
	}
	if r.URL.Path != "/settle" || !valid {
		http.Error(w, "invalid fixture settlement", 400)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts++
	if f.refuseSettlement && f.transfers[nonce] == "" {
		w.WriteHeader(http.StatusPaymentRequired)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "payer": payer, "network": "eip155:8453", "transaction": "", "errorReason": "insufficient_funds"})
		return
	}
	if f.transfers[nonce] == "" {
		f.transfers[nonce] = fmt.Sprintf("0x%x", sha256.Sum256([]byte(nonce)))
	}
	if f.loseReply {
		f.loseReply = false
		http.Error(w, "injected response loss", 503)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "payer": payer, "transaction": f.transfers[nonce], "network": "eip155:8453"})
}

type verificationOrders struct {
	server      *httptest.Server
	db          *sql.DB
	ledger      map[string]string
	treasury    string
	facilitator *orderFacilitator
	compose     func() http.Handler
	controlled  func(*verificationControls) http.Handler
}

func newVerificationOrders(t *testing.T) *verificationOrders {
	t.Helper()
	h := &verificationOrders{db: newSpineDB(t).db, ledger: startFundingLedger(t), facilitator: &orderFacilitator{transfers: make(map[string]string)}}
	facilitator := httptest.NewServer(h.facilitator)
	t.Cleanup(facilitator.Close)
	offerURL := orderPeer(t, "offer-desk", "./handlers/serviceofferprototype", "", "TestServiceOfferJourneyServer", "VROOLI_OFFER_JOURNEY", "OFFER_URL", nil)
	// The dedicated worker rehearsal passes a disposable LPBS service token
	// through a private pipe. No process arguments, registry or user session.
	var worker struct{ URL, Token, Certificate string }
	if os.Getenv("VROOLI_DEDICATED_VERIFICATION_JOURNEY") == "1" {
		require.Equal(t, "1", os.Getenv("VROOLI_WEBSITE_ORDER_JOURNEY"))
		require.NoError(t, json.NewDecoder(io.LimitReader(os.Stdin, 16<<10)).Decode(&worker))
		require.True(t, strings.HasPrefix(worker.URL, "https://127.0.0.1:") && worker.Token != "" && worker.Certificate != "")
	} else {
		worker.URL = orderPeer(t, "device-control", "./internal/verification", "", "TestWebsiteVerificationJourneyServer", "VROOLI_VERIFICATION_JOURNEY", "VERIFICATION_URL", nil)
		worker.Token = "verification-journey-only"
	}
	h.server = httptest.NewUnstartedServer(nil)
	t.Cleanup(h.server.Close)
	peers := strings.Fields(orderPeer(t, "treasury", ".", "treasury_rehearsal", "TestWebsiteOrderTreasuryServer", "VROOLI_ORDER_TREASURY_JOURNEY", "TREASURY_URL", map[string]string{
		"facilitator": facilitator.URL, "offers": offerURL, "lpbs": "http://" + h.server.Listener.Addr().String(),
		"ledger": h.ledger["url"], "token": h.ledger["treasury_token"], "book": h.ledger["book"], "account": h.ledger["service_order_revenue"],
	}))
	require.Len(t, peers, 2)
	h.treasury = peers[0]
	credential := func(value string) func(context.Context) (string, error) {
		return func(context.Context) (string, error) { return value, nil }
	}
	h.compose = func() http.Handler { return h.controlled(nil) }
	h.controlled = func(controls *verificationControls) http.Handler {
		offers, err := servicequote.NewClient(offerURL, nil)
		require.NoError(t, err)
		orderTokens := commerce.NewTreasuryX402OrderTokens(credential("cf2-local-lpbs-treasury-x402-order-only"), peers[1], nil)
		var treasuryClient *http.Client
		if controls != nil {
			treasuryClient = controls.treasuryClient
		}
		orderClient, err := commerce.NewTreasuryX402HTTPClient(h.treasury, orderTokens, treasuryClient)
		require.NoError(t, err)
		x402, err := commerce.NewTreasuryX402ServiceOrderProvider(orderClient)
		require.NoError(t, err)
		providers, err := commerce.NewServiceOrderProviderRouter(commerce.NewLocalTestServiceOrderProvider(), x402)
		require.NoError(t, err)
		receiptTokens := commerce.NewTreasuryX402ReceiptTokens(credential("cf2-local-lpbs-treasury-x402-receipt-reader-only"), peers[1], nil)
		receipts, err := commerce.NewTreasuryX402ReceiptReader(h.treasury, receiptTokens, nil)
		require.NoError(t, err)
		writer, err := commerce.NewMoneyLedgerTestServiceWriter(h.ledger["url"], serviceOrderJourneyToken(h.ledger["landing_page_token"]), nil)
		require.NoError(t, err)
		var website *commerce.WebsiteVerification
		if worker.Certificate != "" {
			website, err = commerce.NewDedicatedWebsiteVerification(worker.URL, serviceOrderJourneyToken(worker.Token), []byte(worker.Certificate))
		} else {
			origin := worker.URL
			var client *http.Client
			if controls != nil {
				client = controls.workerClient
				if controls.workerURL != "" {
					origin = controls.workerURL
				}
			}
			website, err = commerce.NewWebsiteVerification(origin, serviceOrderJourneyToken(worker.Token), client)
		}
		require.NoError(t, err)
		options := commerce.ServiceOrderSandboxOptions{
			DB: h.db, Provider: providers, Ledger: writer, Challenges: orderClient, TreasuryReceipts: receipts,
			Bindings:     []commerce.ServiceOrderBinding{website.Binding()},
			LedgerTarget: commerce.ServiceOrderLedgerTarget{FixtureID: h.ledger["fixture_id"], AdapterID: h.ledger["adapter"], BookID: h.ledger["book"], RevenueAccountID: h.ledger["service_order_revenue"]},
		}
		if controls != nil && controls.configure != nil {
			controls.configure(&options)
		}
		runtime, err := commerce.NewServiceOrderSandbox(options)
		require.NoError(t, err)
		handler, err := serviceorders.NewHandler(serviceorders.Dependencies{Runtime: runtime, Offers: offers, TestMode: true})
		require.NoError(t, err)
		router := mux.NewRouter()
		handler.RegisterRoutes(router)
		if controls != nil {
			require.NoError(t, handler.RegisterVerificationOperations(router, verificationAdmin(false), verificationAdmin(true)))
		}
		require.NoError(t, handler.RegisterVerificationPages(router, filepath.Join("..", "..", "ui", "public", "services", "website-verification")))
		return router
	}
	h.server.Config.Handler = h.compose()
	h.server.Start()
	return h
}

// TestWebsiteVerificationOrderServer lets Device Control exercise its own MCP
// client against this complete loopback sandbox. stdin EOF terminates all peers.
func TestWebsiteVerificationOrderServer(t *testing.T) {
	if os.Getenv("VROOLI_WEBSITE_ORDER_JOURNEY") != "1" {
		t.Skip("Device Control journey subprocess only")
	}
	if os.Getenv("VROOLI_VERIFICATION_JOURNEY_TLS_SITE") == "1" {
		dir := os.Getenv("VROOLI_VERIFICATION_JOURNEY_SITE_DIR")
		if dir == "" {
			dir = t.TempDir()
			t.Setenv("VROOLI_VERIFICATION_JOURNEY_SITE_DIR", dir)
		}
		info, err := os.Lstat(dir)
		require.NoError(t, err)
		require.True(t, filepath.IsAbs(dir) && info.IsDir())
		fmt.Println("ORDER_SITE_DIR=" + dir)
	}
	h := newVerificationOrders(t)
	tls := httptest.NewTLSServer(h.compose())
	t.Cleanup(tls.Close)
	cert := filepath.Join(t.TempDir(), "fixture-ca.pem")
	require.NoError(t, os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tls.Certificate().Raw}), 0600))
	fmt.Println("ORDER_URL=" + h.server.URL)
	fmt.Println("ORDER_TLS_URL=" + tls.URL)
	fmt.Println("ORDER_TLS_CA=" + cert)
	_, _ = io.Copy(io.Discard, os.Stdin)
}
