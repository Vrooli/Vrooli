//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

// Exercise the installed binary outside both scenarios. The synthetic DNS
// adapter lives exclusively in the Device Control fixture subprocess.
func TestInstalledWebsiteClient(t *testing.T) {
	client := os.Getenv("VROOLI_INSTALLED_VERIFICATION_CLIENT")
	if client == "" {
		t.Skip("run Device Control verification-qualify with hosted qualification enabled")
	}
	require.True(t, filepath.IsAbs(client))
	site, home := t.TempDir(), t.TempDir()
	dedicated := os.Getenv("VROOLI_DEDICATED_VERIFICATION_JOURNEY") == "1"
	if dedicated {
		// The separate worker's test-only TLS peer uses the same disposable
		// directory for challenge files. Never write to a live web root.
		root := os.Getenv("VROOLI_DEDICATED_VERIFICATION_FIXTURE")
		require.Equal(t, os.TempDir(), filepath.Dir(root))
		require.True(t, strings.HasPrefix(filepath.Base(root), "dc-worker-test-"))
		site = filepath.Join(root, "site")
		real, err := filepath.EvalSymlinks(site)
		require.NoError(t, err)
		require.Equal(t, site, real)
		entries, err := os.ReadDir(site)
		require.NoError(t, err)
		require.Empty(t, entries)
	}
	t.Setenv("VROOLI_VERIFICATION_JOURNEY_TLS_SITE", "1")
	t.Setenv("VROOLI_VERIFICATION_JOURNEY_SITE_DIR", site)
	t.Setenv(verification.WorkerSlotsEnv, strconv.Itoa(verification.LeasedWorkerSlots))
	t.Setenv(verification.WorkerDrainAtEnv, time.Now().UTC().Add(10*time.Minute).Format(time.RFC3339Nano))
	orders := newVerificationOrders(t)
	backend := orders.compose()
	var deliveryOnly atomic.Bool
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if deliveryOnly.Load() && r.URL.Path != "/api/v1/service-orders/recover" && !strings.HasSuffix(r.URL.Path, "/result") {
			t.Errorf("recovery called %s during drain", r.URL.Path)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		backend.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	cert := filepath.Join(home, "fixture.pem")
	require.NoError(t, os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600))

	state := filepath.Join(home, "buyer.json")
	run := func(input []byte, status int, args ...string) []byte {
		t.Helper()
		base := []string{"--service", "--sandbox-origin", server.URL, "--sandbox-ca", cert, "--max-sandbox-usd-minor", "100", "--sandbox-session", state}
		cmd := exec.CommandContext(t.Context(), client, append(base, args...)...)
		cmd.Dir = home
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		cmd.Stdin = bytes.NewReader(input)
		out, err := cmd.Output()
		if status == 0 {
			require.NoError(t, err)
		}
		require.NotNil(t, cmd.ProcessState)
		require.Equal(t, status, cmd.ProcessState.ExitCode())
		return out
	}
	var discoveryQuote struct {
		Offer struct {
			Mode     string
			Capacity verification.Capacity
		}
	}
	require.NoError(t, json.Unmarshal(run(nil, 0, "--ready"), &discoveryQuote))
	require.Equal(t, "sandbox", discoveryQuote.Offer.Mode)
	require.Equal(t, verification.Capacity{Status: "ready", Available: 1, Slots: 1}, discoveryQuote.Offer.Capacity)
	t.Log("READY installed client observed the single simulated rental slot through checkout")
	job := verification.Input{URL: "https://example.com/release", Profile: "standard", ExpectText: "Ready", Interaction: &verification.Interaction{Click: "Show details", ExpectText: "Details"}}
	raw, err := json.Marshal(job)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(home, "job.json"), raw, 0o600))
	const key = "hosted-check"
	meta := map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientInfo":         map[string]string{"name": "installed-verification-check", "version": "1"},
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	var transcript bytes.Buffer
	send := json.NewEncoder(&transcript)
	require.NoError(t, send.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "server/discover", "params": map[string]any{"_meta": meta}}))
	meta["io.vrooli/idempotencyKey"] = key
	require.NoError(t, send.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{
		"name": "website-verification-site-challenge", "arguments": job, "_meta": meta,
	}}))
	decoder := json.NewDecoder(bytes.NewReader(run(transcript.Bytes(), 0)))
	var discovery struct {
		Result struct {
			ResultType        string
			SupportedVersions []string
		}
	}
	require.NoError(t, decoder.Decode(&discovery))
	require.Equal(t, "complete", discovery.Result.ResultType)
	require.Contains(t, discovery.Result.SupportedVersions, "2026-07-28")
	var reply struct {
		Result struct {
			Content struct {
				Grant verification.SiteGrant `json:"grant"`
				Path  string                 `json:"path"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	require.NoError(t, decoder.Decode(&reply))
	challenge := reply.Result.Content
	require.NotEmpty(t, challenge.Path)
	require.Equal(t, challenge.Grant.Path(), challenge.Path)
	require.Equal(t, job.Fingerprint(), challenge.Grant.InputSHA256)
	check := func(k, status string, exit int) {
		t.Helper()
		require.Contains(t, string(run(nil, exit, "--preflight", "job.json", "--key", k)), `"status":"`+status+`"`)
	}
	check(key, "denied", 2)
	marker := filepath.Join(site, challenge.Path)
	require.NoError(t, os.MkdirAll(filepath.Dir(marker), 0o700))
	grant, err := json.Marshal(challenge.Grant)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(marker, grant, 0o600))
	check("another-buyer", "denied", 2)
	check(key, "ready", 0)
	output := os.Getenv("VROOLI_VERIFICATION_FIXTURE_OUTPUT")
	if output == "" {
		output = filepath.Join(home, "delivery")
	}
	require.True(t, filepath.IsAbs(output))
	deliver := func(dir string) string {
		t.Helper()
		var summary struct {
			Digest string `json:"result_sha256"`
		}
		require.NoError(t, json.Unmarshal(run(nil, 0, "--ci", "job.json", "--key", key, "--out", dir), &summary))
		archive, err := os.ReadFile(filepath.Join(dir, "result.zip"))
		require.NoError(t, err)
		require.Equal(t, summary.Digest, verification.Digest(archive))
		return summary.Digest
	}
	hash := deliver(output)
	body, err := os.ReadFile(filepath.Join(output, "report.json"))
	require.NoError(t, err)
	var report verification.Report
	require.NoError(t, json.Unmarshal(body, &report))
	require.Equal(t, &challenge.Grant, report.SiteGrant)
	require.True(t, report.ValidFor(job, ""))
	require.Equal(t, verification.Passed, report.Status)
	require.Equal(t, 4, report.Requests)
	if dedicated {
		// A second installed client uses a different private seed with the
		// same operator key. It cannot use the published first buyer grant.
		first := state
		state = filepath.Join(home, "separate-session.json")
		check(key, "denied", 2)
		defect := job
		defect.URL = "fixture://broken"
		input, err := json.Marshal(defect)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(home, "defect.json"), input, 0o600))
		dir := filepath.Join(output, "second-buyer")
		run(nil, 1, "--ci", "defect.json", "--key", key, "--out", dir)
		body, err := os.ReadFile(filepath.Join(dir, "report.json"))
		require.NoError(t, err)
		var separate verification.Report
		require.NoError(t, json.Unmarshal(body, &separate))
		require.True(t, separate.ValidFor(defect, ""))
		require.Equal(t, verification.Failed, separate.Status)
		require.NotEqual(t, report.ID, separate.ID)
		state = first
		t.Logf("READY independent client refused first buyer grant and received its own defect report %s", separate.ID)
	}
	require.NoError(t, os.Remove(marker))
	check(key, "denied", 2)
	deliveryOnly.Store(true)
	require.NoError(t, os.WriteFile(filepath.Join(home, "changed.json"), bytes.Replace(raw, []byte("Ready"), []byte("Changed"), 1), 0o600))
	run(nil, 2, "--ci", "changed.json", "--key", key, "--out", filepath.Join(home, "mismatch"))
	require.Equal(t, hash, deliver(filepath.Join(home, "recovered")))
	t.Logf("READY installed MCP challenge and CI receipt %s, %d checks, %d JPEGs, SHA-256 %s. Different buyer and changed input refused. Delivery recovered after revocation with pricing and worker routes offline.", report.ID, len(report.Checks), len(report.Evidence), hash)
}
