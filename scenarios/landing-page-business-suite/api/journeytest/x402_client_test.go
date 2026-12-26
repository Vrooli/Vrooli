//go:build lpbs_qualification

package journeytest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestWebsiteVerificationExternalX402 runs an independent official JavaScript
// client against real LPBS, Treasury, Offer Desk, Device Control and Money
// Ledger test peers. Dependencies are supplied by an isolated test workspace,
// never installed by this test or used by the production product.
func TestWebsiteVerificationExternalX402(t *testing.T) {
	sdk := os.Getenv("VROOLI_X402_SDK_DIR")
	if sdk == "" {
		t.Skip("set VROOLI_X402_SDK_DIR to the pinned, isolated SDK workspace")
	}
	require.True(t, filepath.IsAbs(sdk))
	temp := t.TempDir()
	for module, version := range map[string]string{"@x402/core": "2.34.0", "@x402/evm": "2.34.0", "@x402/fetch": "2.34.0", "viem": "2.58.14"} {
		data, err := os.ReadFile(filepath.Join(sdk, "node_modules", module, "package.json"))
		require.NoError(t, err)
		var manifest struct{ Version string }
		require.NoError(t, json.Unmarshal(data, &manifest))
		require.Equal(t, version, manifest.Version, module)
	}
	require.NoError(t, os.Symlink(filepath.Join(sdk, "node_modules"), filepath.Join(temp, "node_modules")))
	for _, name := range []string{"x402-client.mjs", "x402-verify.mjs"} {
		source, err := os.ReadFile(filepath.Join("testdata", name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(temp, name), source, 0600))
	}
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	h := newVerificationOrders(t)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	// Exercise the existing Treasury client against the same listener as
	// the official SDK. It has no authority to synthesize a POST body.
	origin, err := url.Parse(h.server.URL)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", origin.Hostname())
	client := exec.CommandContext(ctx, "go", "test", "-p", "1", "./internal/rail/x402", "-count=1", "-run", "^TestBuyerRejectsOrderEndpointBeforeSigning$")
	if inVerificationGuest() {
		client = exec.CommandContext(ctx, guestOrderRoot+"/treasury/api/buyer.test", "-test.run=^TestBuyerRejectsOrderEndpointBeforeSigning$")
	}
	client.Dir = "../../../treasury/api"
	client.Env = append(os.Environ(), "GOWORK=off", "VROOLI_X402_GET_LPBS_PORT="+origin.Port())
	output, err := client.CombinedOutput()
	require.NoError(t, err, "%s", output)
	t.Log("ordinary Treasury GET against LPBS POST returned 405, no signature or protected input constructed")
	program := func(name string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, node, append([]string{name}, args...)...)
		cmd.Dir = temp
		cmd.Env = []string{"HOME=" + temp}
		return cmd
	}
	h.facilitator.mu.Lock()
	h.facilitator.loseReply = true
	h.facilitator.verifySigned = func(payload []byte) (string, bool) {
		verify := program("x402-verify.mjs")
		verify.Stdin = bytes.NewReader(payload)
		payer, err := verify.Output()
		return string(payer), err == nil && len(payer) == 42
	}
	h.facilitator.mu.Unlock()
	cmd := program("x402-client.mjs", h.server.URL)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	require.NoError(t, cmd.Start())
	passed := false
	drains := 0
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		switch scanner.Text() {
		case "DRAIN":
			drains++
			if drains != 1 {
				cancel()
				continue
			}
			for range 2 {
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.treasury+"/__journey/drain", nil)
				if err != nil {
					cancel()
					t.Error(err)
					break
				}
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					cancel()
					t.Error(err)
					break
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusNoContent {
					cancel()
					t.Errorf("drain returned %d", resp.StatusCode)
					break
				}
			}
			_, _ = fmt.Fprintln(stdin, "ACK")
			_ = stdin.Close()
		case "PASS":
			passed = true
		default:
			cancel()
			t.Error("unexpected SDK output")
		}
	}
	_ = stdin.Close()
	require.NoError(t, cmd.Wait(), stderr.String())
	require.NoError(t, scanner.Err())
	require.True(t, passed)
	require.Equal(t, 1, drains)
	h.facilitator.mu.Lock()
	attempts, transfers := h.facilitator.attempts, len(h.facilitator.transfers)
	h.facilitator.mu.Unlock()
	require.Equal(t, 2, attempts)
	require.Equal(t, 1, transfers)
	postings, err := listJourneyLedgerPostings(ctx, h.ledger, 10)
	require.NoError(t, err)
	require.Len(t, postings.Msg.Postings, 1)
	posting := postings.Msg.Postings[0]
	require.Equal(t, "treasury", posting.Actor)
	require.Equal(t, int64(100), posting.Event.AmountMinor)
	require.Equal(t, "USD", posting.Event.Currency)
	var count int
	require.NoError(t, h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_orders WHERE state='reconciled' AND door='x402' AND ledger_posting_id=$1 AND treasury_external_id=$2`, posting.Id, posting.Event.ExternalId).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, h.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM service_order_ledger_outbox").Scan(&count))
	require.Zero(t, count)
	t.Log("READY x402 lost reply, two settlement attempts, one synthetic transfer, one USD 100 minor unit posting, one reconciled order, empty outbox")
	t.Log("Official @x402/fetch 2.34.0 client, independent EIP-3009 typed-data recovery, exact 1,000,000 atomic units, synthetic fork. Lost settlement reply, 2 attempts, 1 nonce, 1 Treasury posting, immutable receipt and acknowledged ZIP. No chain or funds.")
}
