package main

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/verification/verificationtest"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
	"golang.org/x/sys/unix"
)

const testRoot = "VROOLI_DEDICATED_VERIFICATION_FIXTURE"

func encode(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return data
}

func sign(t *testing.T, key *rsa.PrivateKey, data []byte) []byte {
	t.Helper()
	hash := sha256.Sum256(data)
	raw, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	require.NoError(t, err)
	return raw
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.Write(data)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// Temporary issuer and release keys are independent, in memory, and valid
// only against the workload assembled under this test's private directory.
func stageFixture(t *testing.T, tmp string) (string, []string, string, string) {
	t.Helper()
	release := filepath.Join(tmp, "release")
	issuer, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	b64 := base64.RawURLEncoding.EncodeToString
	writeFixture(t, filepath.Join(release, "issuer.json"), encode(t, map[string]any{"keys": []any{
		map[string]string{"kid": "fixture", "kty": "RSA", "alg": "RS256", "n": b64(issuer.N.Bytes()), "e": "AQAB"},
	}}))
	before := time.Now().UTC().Add(9 * time.Minute)
	activation := workloads.ReviewedCapacity(contract.Digest([]byte("machine:fixture-machine")), contract.Digest([]byte("fixture-enrollment")), time.Now().UTC(), before.Add(contract.WorkerDrainWindow))
	capacity := encode(t, activation)
	if reviewed := os.Getenv("VROOLI_REVIEWED_CAPACITY_TEST"); reviewed != "" {
		require.True(t, filepath.IsAbs(reviewed))
		capacity, err = read(reviewed)
		require.NoError(t, err)
		activation = workloads.CapacityReview{}
		require.NoError(t, decode(capacity, &activation))
		before = activation.AdmitBefore
		t.Logf("Reviewed Scenario to Cloud capacity SHA-256 %s", contract.Digest(capacity))
	}
	writeFixture(t, filepath.Join(release, "capacity.json"), capacity)
	writeFixture(t, filepath.Join(tmp, "live-capacity.json"), capacity)
	writeFixture(t, filepath.Join(release, "origins.json"), []byte(`["https://example.com"]`))
	exe := filepath.Join(release, executable)
	health := publishObservation(t, tmp)
	// Synthetic OVAL observations only. No workstation scan during normal
	// qualification, and no access to the operator's enrollment credentials.
	stamp := time.Now().UTC().Format("2006-01-02T15:04:05")
	report := strings.ReplaceAll(`<oval_results>
<generator><product_name>cpe:/a:open-scap:oscap</product_name><timestamp>TIME</timestamp></generator>
<oval_definitions><generator><product_name>Canonical OVAL Generator</product_name><timestamp>TIME</timestamp></generator>
<definitions><definition id="oval:com.ubuntu.noble:def:100" class="inventory"/><definition id="oval:com.ubuntu.noble:def:99999" class="patch"/></definitions></oval_definitions>
<results><system><definitions><definition definition_id="oval:com.ubuntu.noble:def:100" result="true"/><definition definition_id="oval:com.ubuntu.noble:def:99999" result="false"/></definitions></system></results></oval_results>`, "TIME", stamp)
	notices := filepath.Join(tmp, "synthetic.xml")
	writeFixture(t, notices, []byte(report))
	writeFixture(t, notices+".failed", []byte(strings.Replace(report, "false", "true", 1)))
	_, failed := reviewNotices(notices + ".failed")
	require.ErrorContains(t, failed, "1 Ubuntu patch")
	host, err := exec.CommandContext(t.Context(), "systemd-run", boundedProcess(exe, "--inspect-host", "--deployment-health", health, "--oscap-results", notices)...).Output()
	require.NoError(t, err)
	var observation hostApproval
	require.NoError(t, decode(host, &observation))
	inspected := observation.Host
	require.True(t, inspected.matches(activation))
	other := activation
	other.TargetSHA256 = contract.Digest([]byte("machine:other"))
	require.False(t, inspected.matches(other))
	writeFixture(t, filepath.Join(release, "host.json"), host)
	t.Logf("READY measured %s %s, matching deployment and target. Host SHA-256 %s", inspected.Image, inspected.Kernel, contract.Digest(host))
	if output := os.Getenv("VROOLI_VERIFICATION_HOST_EVIDENCE"); output != "" {
		writeFixture(t, output, host)
	}
	worker, err := workerDigest(release)
	require.NoError(t, err)
	now := time.Now().UTC()
	var security securityReview
	if source := os.Getenv("VROOLI_VERIFICATION_SECURITY_REVIEW"); source != "" {
		require.True(t, filepath.IsAbs(source))
		data, err := read(source)
		require.NoError(t, err)
		require.NoError(t, decode(data, &security))
		t.Logf("Using operator's upstream review %s", security.Evidence)
	} else {
		// Offline qualification. The test-only authority signs a synthetic
		// advisory observation. This cannot attest real release freshness.
		security = securityReview{
			CheckedAt: now, Database: now, Evidence: contract.Digest([]byte("synthetic")), Client: contract.Digest([]byte("fixture client")),
			Worker: worker, Runtime: assets.Pin, Chrome: assets.BrowserVersion, Testing: assets.BrowserVersion, Node: assets.NodeVersion,
			Go: assets.Toolchain(), Playwright: assets.DriverVersion, Axe: assets.AxeVersion,
		}
		if hash := os.Getenv("VROOLI_QUALIFIED_CLIENT_SHA256"); hash != "" {
			security.Client = hash
		}
		t.Log("Synthetic advisory record for offline qualification only")
	}
	if hash := os.Getenv("VROOLI_QUALIFIED_CLIENT_SHA256"); hash != "" {
		require.Equal(t, hash, security.Client)
	}
	require.NoError(t, security.validate(now, before.Add(contract.WorkerDrainWindow), worker))
	invalid := security
	invalid.Chrome = "stale"
	require.Error(t, invalid.validate(now, before, worker))
	require.Error(t, security.validate(now, now.Add(25*time.Hour), worker))
	require.Error(t, security.validate(now, before, contract.Digest([]byte("modified"))))
	writeFixture(t, filepath.Join(release, "security.json"), encode(t, security))
	manifest, err := exec.CommandContext(t.Context(), exe, "--prepare").Output()
	require.NoError(t, err)
	authority, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	pub, err := x509.MarshalPKIXPublicKey(&authority.PublicKey)
	require.NoError(t, err)
	key := filepath.Join(tmp, "authority.pem")
	writeFixture(t, key, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pub}))
	trust := deployment.ReleaseSignature{SchemaVersion: "v1", KeyID: "ephemeral-worker-rehearsal", Algorithm: "rsa-pkcs1v15-sha256", Signature: base64.StdEncoding.EncodeToString(sign(t, authority, manifest))}
	writeFixture(t, filepath.Join(release, signature), encode(t, trust))
	state := filepath.Join(tmp, "state")
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") == "1" {
		validateGuestVolume(t, state)
		plain := filepath.Join(tmp, "ordinary-disk")
		require.NoError(t, os.Mkdir(plain, 0o700))
		_, err = privateState(plain, contract.Digest(manifest))
		require.ErrorContains(t, err, "cryptsetup")
		t.Log("READY ordinary disk rejected before admission")
	} else {
		state, err = os.MkdirTemp("/dev/shm", "verification-state-")
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, os.RemoveAll(state)) })
	}
	hash := contract.Digest(manifest)
	args := []string{"--deployment-health", health, "--live-capacity", filepath.Join(tmp, "live-capacity.json"), "--public-key", key, "--key-id", trust.KeyID, "--sha256", hash, "--state", state}
	role := checkoutauth.Role
	payload := encode(t, map[string]any{"iss": "scenario-authenticator", "sub": role.Principal("landing-page-business-suite"), "actor_kind": "service", "scope": []string{role.Scope}, "aud": role.Audience, "exp": before.Unix()})
	seed := b64([]byte(`{"alg":"RS256","typ":"JWT","kid":"fixture"}`)) + "." + b64(payload)
	token := seed + "." + b64(sign(t, issuer, []byte(seed)))

	require.Error(t, approve(release, key, trust.KeyID, hash, []byte("different review")))
	require.Error(t, approve(release, key, trust.KeyID, contract.Digest([]byte("different review")), []byte("different review")))
	require.NoError(t, approve(release, key, trust.KeyID, hash, manifest))
	t.Logf("READY reviewed synthetic lease, separate issuer and deployment authorities. Modified selection and signature refused. Manifest %s", hash)
	return exe, args, token, state
}

func publishObservation(t *testing.T, tmp string) string {
	t.Helper()
	path := filepath.Join(tmp, "deployment-health.json")
	now := time.Now().UTC()
	target := "machine:fixture-machine"
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") == "1" {
		body, err := os.ReadFile(filepath.Join(tmp, "target.test"))
		require.NoError(t, err)
		target = string(body)
	}
	sample := map[string]any{"schema_version": "1", "observation": map[string]any{
		"deployment_id": "fixture-checkout", "target_id": target, "observed_release_digest": "sha256:" + contract.Digest([]byte("release")), "observed_configuration_digest": "sha256:" + contract.Digest([]byte("config")),
		"producer_ref": "scenario-to-cloud:health:v1", "status": "HEALTH_STATUS_HEALTHY", "freshness": "FRESHNESS_CURRENT", "observed_at": now,
	}}
	writeFixture(t, path+".tmp", encode(t, sample))
	require.NoError(t, os.Rename(path+".tmp", path))
	_, _, err := observe(path, now.Add(121*time.Second))
	require.ErrorIs(t, err, errHealth)
	return path
}

func boundedProcess(args ...string) []string {
	base := []string{"--user", "--quiet", "--pipe", "--wait", "--collect", "-p", "NoNewPrivileges=yes", "-p", "CPUQuota=200%", "-p", "TasksMax=384", "-p", "MemoryMax=3072M", "-p", "MemorySwapMax=0", "-p", "OOMPolicy=kill", "-p", "RuntimeMaxSec=360", "--", "/usr/bin/env", "-i", "PATH=/usr/bin"}
	return append(base, args...)
}

func startWorker(t *testing.T, approved workloads.CapacityReview, args ...string) (string, string, func()) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "systemd-run", boundedProcess(args...)...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	var active bool
	var stopped bool
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		_ = in.Close()
		_, _ = io.Copy(io.Discard, out)
		require.NoError(t, cmd.Wait())
	}
	defer func() {
		if !active {
			stop()
		}
	}()
	var ready struct {
		Status, URL, Isolation string
		Target                 string    `json:"target_sha256"`
		Binding                string    `json:"binding_sha256"`
		EndsAt                 time.Time `json:"lease_ends_at"`
		AdmitBefore            time.Time `json:"admit_before"`
		Certificate            string    `json:"certificate_pem"`
		Runtime                struct {
			SHA256  string `json:"sha256"`
			Browser string `json:"browser_version"`
		} `json:"runtime"`
		Node, Go string
		Client   string `json:"client_sha256"`
		Slots    int
	}
	require.NoError(t, json.NewDecoder(out).Decode(&ready))
	require.Equal(t, "READY", ready.Status)
	require.Equal(t, approved.TargetSHA256, ready.Target)
	require.Equal(t, approved.BindingSHA256, ready.Binding)
	require.Equal(t, approved.LeaseEndsAt, ready.EndsAt)
	require.Equal(t, approved.AdmitBefore, ready.AdmitBefore)
	require.True(t, strings.HasPrefix(ready.URL, "https://127.0.0.1:"))
	require.Equal(t, contract.DedicatedIsolation, ready.Isolation)
	require.Equal(t, 1, ready.Slots)
	require.Equal(t, assets.Pin, ready.Runtime.SHA256)
	require.Equal(t, assets.BrowserVersion, ready.Runtime.Browser)
	require.Equal(t, assets.NodeVersion, ready.Node)
	require.Equal(t, assets.Toolchain(), ready.Go)
	t.Logf("READY Chrome %s Node %s Go %s runtime %s client %s", ready.Runtime.Browser, ready.Node, ready.Go, ready.Runtime.SHA256, ready.Client)
	active = true
	return ready.URL, ready.Certificate, stop
}

func TestWorkerRequiresSupervisor(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	file, err := os.CreateTemp(t.TempDir(), "detached")
	require.NoError(t, err)
	require.ErrorContains(t, watchSupervisor(file, cancel), "supervisor pipe")
	require.NoError(t, file.Close())
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	defer reader.Close()
	require.NoError(t, writer.Close())
	require.ErrorContains(t, watchSupervisor(reader, cancel), "closed")
	for _, invalidData := range []bool{false, true} {
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		r, w, err := os.Pipe()
		require.NoError(t, err)
		defer r.Close()
		require.NoError(t, watchSupervisor(r, stop))
		require.NoError(t, ctx.Err())
		if invalidData {
			_, err = w.Write([]byte("x"))
			require.NoError(t, err)
			defer w.Close()
		} else {
			require.NoError(t, w.Close())
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("worker remained active without its supervisor")
		}
	}
}

func TestVolatileWorkerState(t *testing.T) {
	var fs unix.Statfs_t
	if unix.Statfs("/dev/shm", &fs) != nil || fs.Type != unix.TMPFS_MAGIC {
		t.Skip("requires a volatile /dev/shm")
	}
	root, err := os.MkdirTemp("/dev/shm", "verification-state-proof-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	approved := contract.Digest([]byte("approval"))
	first, err := privateState(root, approved)
	require.NoError(t, err)
	_, err = privateState(root, approved)
	require.ErrorContains(t, err, "in use")
	require.NoError(t, first.Close())
	_, err = privateState(root, contract.Digest([]byte("replacement")))
	require.ErrorContains(t, err, "original approved lease")
	path := filepath.Join(root, approved, "checks.sqlite")
	writeFixture(t, path, nil)
	resumed, err := privateState(root, approved)
	require.NoError(t, err)
	require.NoError(t, resumed.Close())
	require.NoError(t, os.Chmod(path, 0o640))
	_, err = privateState(root, approved)
	require.ErrorContains(t, err, "unexpected file")
}

// Never run the disk pressure check on a checkout or a general-purpose mount.
func validateGuestVolume(t *testing.T, state string) uint64 {
	t.Helper()
	require.Equal(t, "/var/tmp/dc-worker-test-guest/state", state)
	name, err := os.ReadFile("/sys/class/dmi/id/product_name")
	require.NoError(t, err)
	require.Equal(t, "VrooliOfflineVerification", strings.TrimSpace(string(name)))
	var file, volume unix.Stat_t
	require.NoError(t, unix.Lstat(state, &file))
	require.NoError(t, unix.Stat("/dev/mapper/vrooli-state", &volume))
	require.Equal(t, volume.Rdev, file.Dev)
	var fs unix.Statfs_t
	require.NoError(t, unix.Statfs(state, &fs))
	const flags = unix.ST_NOEXEC | unix.ST_NOSUID | unix.ST_NODEV
	require.EqualValues(t, flags, fs.Flags&flags)
	require.LessOrEqual(t, fs.Blocks*uint64(fs.Bsize), uint64(128<<20))
	return fs.Bavail * uint64(fs.Bsize)
}

func TestIsolatedCheckout(t *testing.T) {
	tmp := os.Getenv(testRoot)
	if tmp == "" {
		t.Skip("use verification-worker-qualify")
	}
	exe, args, token, state := stageFixture(t, tmp)
	live := filepath.Join(tmp, "live-capacity.json")
	body, err := read(live)
	require.NoError(t, err)
	var initial workloads.CapacityReview
	require.NoError(t, decode(body, &initial))
	var port *os.File
	receive := func(event byte) workloads.CapacityReview {
		t.Helper()
		_, err := port.Write([]byte{event})
		require.NoError(t, err)
		var raw json.RawMessage
		require.NoError(t, json.NewDecoder(io.LimitReader(port, 32<<10)).Decode(&raw))
		var result workloads.CapacityReview
		require.NoError(t, decode(raw, &result))
		writeFixture(t, live+".tmp", raw)
		require.NoError(t, os.Rename(live+".tmp", live))
		return result
	}
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") == "1" {
		port, err = os.OpenFile("/dev/virtio-ports/org.vrooli.review", os.O_RDWR, 0)
		require.NoError(t, err)
		defer port.Close()
		current := receive('R')
		require.True(t, current.ReviewedAt.After(initial.ReviewedAt))
		require.Eventually(t, func() bool { return !initial.LiveUntil(current, time.Now()).IsZero() }, 3*time.Second, 100*time.Millisecond)
		t.Log("READY fresh operator review matched original receipt, enrollment and deadline")
	}
	underbounded := []string{"--user", "--quiet", "--wait", "--pipe", "--collect", "-p", "NoNewPrivileges=yes", "-p", "TasksMax=512", "--", exe}
	refused, err := exec.CommandContext(t.Context(), "systemd-run", append(underbounded, args...)...).CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(refused), "bounded CPU")
	t.Log("READY unbounded launch refused before listening")
	endpoint, initialCertificate, stop := startWorker(t, initial, append([]string{exe}, args...)...)
	defer stop()
	t.Log("READY bounded process, private mounts, capability and network checks, nested two-viewport Chromium admission")
	siteRoot := tmp
	guestCheckout := os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") == "1" && os.Getenv("VROOLI_INSTALLED_VERIFICATION_CLIENT") != ""
	if guestCheckout {
		siteRoot = filepath.Join(os.TempDir(), "dc-worker-test-guest")
		require.NoError(t, os.MkdirAll(filepath.Join(siteRoot, "site"), 0o700))
	}
	checkout := func(name, certificate string) {
		t.Helper()
		publishObservation(t, tmp)
		binary := filepath.Join(tmp, "orders.test")
		if guestCheckout && name != "TestVerificationGuestDelivery" {
			binary = "/opt/verification-orders/landing-page-business-suite/api/orders.test"
		}
		orders := exec.CommandContext(t.Context(), binary, "-test.run=^"+name+"$", "-test.timeout=5m", "-test.v")
		orders.Dir = os.Getenv("VROOLI_DEDICATED_JOURNEY_DIR")
		orders.Env = append(os.Environ(), "VROOLI_WEBSITE_ORDER_JOURNEY=1", "VROOLI_DEDICATED_VERIFICATION_JOURNEY=1", testRoot+"="+siteRoot)
		orders.Stdin = bytes.NewReader(encode(t, map[string]string{"URL": endpoint, "Token": token, "Certificate": certificate}))
		var transcript bytes.Buffer
		orders.Stdout, orders.Stderr = io.MultiWriter(os.Stdout, &transcript), os.Stderr
		require.NoError(t, orders.Run())
		require.Contains(t, transcript.String(), "--- PASS: "+name+" ")
	}
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") == "1" {
		checkout("TestVerificationGuestDelivery", initialCertificate)
	}
	key := "service-order:" + uuid.NewString() + ":job:" + uuid.NewString()
	request := func(client *http.Client, buyer, path, body string, want int, change func(*http.Request)) []byte {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req, err := http.NewRequestWithContext(t.Context(), method, endpoint+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set(contract.IsolationHeader, contract.DedicatedIsolation)
		req.Header.Set("Authorization", "Bearer "+token)
		if buyer != "" {
			owner, err := contract.OwnerFor(contract.Digest([]byte(buyer)))
			require.NoError(t, err)
			req.Header.Set(contract.OwnerHeader, owner)
		}
		if body != "" {
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("Content-Type", "application/json")
		}
		if change != nil {
			change(req)
		}
		res, err := client.Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, contract.MaxImage+1))
		require.NoError(t, err)
		require.Equal(t, want, res.StatusCode, "%s %s", method, path)
		if want == 200 || want == 204 {
			require.Equal(t, contract.DedicatedIsolation, res.Header.Get(contract.IsolationHeader))
			require.NotEmpty(t, res.Header.Get(contract.LeaseCutoffHeader))
		}
		return raw
	}
	clientFor := func(certificate string) *http.Client {
		client, err := contract.DedicatedClient(endpoint, []byte(certificate))
		require.NoError(t, err)
		return client
	}
	a, b := clientFor(initialCertificate), clientFor(initialCertificate)
	defer a.CloseIdleConnections()
	defer b.CloseIdleConnections()
	var capacity contract.Capacity
	require.NoError(t, json.Unmarshal(request(a, "", contract.CapacityPath, "", 200, nil), &capacity))
	require.Equal(t, contract.Capacity{Status: "ready", Available: 1, Slots: 1}, capacity)
	request(a, "", contract.CapacityPath, "", 412, func(r *http.Request) { r.Header.Del(contract.IsolationHeader) })
	request(a, "", contract.CapacityPath, "", 401, func(r *http.Request) { r.Header.Del("Authorization") })
	request(a, "", contract.CapacityPath, "", 403, func(r *http.Request) { r.Header.Set("Forwarded", "for=127.0.0.1") })
	request(a, "", contract.Path, "", 405, nil)
	for _, path := range []string{"/", "/health", "/api/v1/devices", "/api/v1/browser", "/api/v1/workflows", contract.Path + "/a/compare/b"} {
		request(a, "", path, "", 404, nil)
	}
	t.Log("READY no authority from client headers, no operator, owner, browser, workflow, device or list routes")
	in := contract.Input{URL: "fixture://healthy", Profile: "standard", ExpectText: "Ready", Interaction: &contract.Interaction{Click: "Show details", ExpectText: "Details"}}
	good := string(encode(t, in))
	request(a, "", contract.Path, good, 403, nil)
	request(a, "a", contract.Path, good, 400, func(r *http.Request) { r.Header.Set("Idempotency-Key", "ordinary") })
	request(a, "a", contract.Path, good, 403, func(r *http.Request) { r.Header.Add(contract.OwnerHeader, contract.Digest([]byte("b"))) })
	request(a, "a", contract.Path, `{"url":"https://127.0.0.1/","profile":"quick"}`, 400, nil)
	external := contract.Input{URL: "https://outside.invalid/", Profile: "quick"}
	wrong, _ := contract.SiteBinding(contract.Digest([]byte("b")), external)
	request(a, "a", contract.PreflightPath, string(encode(t, external)), 403, func(r *http.Request) { r.Header.Set(contract.SiteBindingHeader, wrong) })
	right, _ := contract.SiteBinding(contract.Digest([]byte("a")), external)
	check := request(a, "a", contract.PreflightPath, string(encode(t, external)), 200, func(r *http.Request) { r.Header.Set(contract.SiteBindingHeader, right) })
	require.Contains(t, string(check), "target_not_approved")
	t.Log("READY order-only admission. Duplicate owner, private address, wrong site binding and off-list origin refused")
	var previous string
	for i, client := range []*http.Client{a, b} {
		buyer, other, want := "a", "b", contract.Passed
		if i == 1 {
			buyer, other, want = "b", "a", contract.Failed
			in.URL = "fixture://broken"
		}
		body := string(encode(t, in))
		raw := request(client, buyer, contract.Path, body, 200, nil)
		var report contract.Report
		require.NoError(t, json.Unmarshal(raw, &report))
		require.True(t, report.ValidFor(in, key), "%s %s", report.Status, report.Reason)
		require.Equal(t, want, report.Status)
		require.NotEqual(t, previous, report.ID)
		previous = report.ID
		require.True(t, bytes.Equal(raw, request(client, buyer, contract.Path, body, 200, nil)))
		reportPath := contract.Path + "/" + report.ID
		request(client, other, reportPath, "", 404, nil)
		for _, e := range report.Evidence {
			require.True(t, e.ValidJPEG(request(client, buyer, e.Path, "", 200, nil)))
			request(client, other, e.Path, "", 404, nil)
		}
		if i == 0 {
			for range 2 {
				request(client, buyer, contract.Path, "", 204, func(r *http.Request) {
					r.Method = http.MethodDelete
					r.Header.Set("Idempotency-Key", key)
				})
			}
			request(client, buyer, reportPath, "", 404, nil)
			for _, e := range report.Evidence {
				request(client, buyer, e.Path, "", 404, nil)
			}
			request(client, buyer, contract.Path, body, 409, nil)
			t.Log("READY checkout erasure removed both screenshots and receipt, replay blocked")
		}
		t.Logf("READY same key, separate buyer %s, report %s %s, %d checks, %d JPEGs. Cross-buyer report and evidence refused", buyer, report.ID, want, len(report.Checks), len(report.Evidence))
	}
	request(b, "b", contract.Path, good, 409, nil)
	entries, err := os.ReadDir(state)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	digest := entries[0].Name()
	_, err = privateState(state, digest)
	require.Error(t, err)
	database := filepath.Join(state, digest, "checks.sqlite")
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") == "1" {
		free := validateGuestVolume(t, state)
		require.Greater(t, free, uint64(16<<20))
		fill, err := os.CreateTemp(state, ".pressure-*")
		require.NoError(t, err)
		t.Cleanup(func() { _ = fill.Close(); _ = os.Remove(fill.Name()) })
		require.NoError(t, unix.Fallocate(int(fill.Fd()), 0, 0, int64(free)-(8<<20)))
		require.NoError(t, fill.Close())
		remaining := validateGuestVolume(t, state)
		require.Less(t, remaining, uint64(16<<20))
		require.NoError(t, json.Unmarshal(request(a, "", contract.CapacityPath, "", 200, nil), &capacity))
		require.Equal(t, contract.Capacity{Status: contract.Unavailable}, capacity)
		request(a, "fresh", contract.Path, good, 503, nil)
		require.Contains(t, string(request(b, "b", contract.Path+"/"+previous, "", 200, nil)), previous)
		require.NoError(t, os.Remove(fill.Name()))
		require.NoError(t, json.Unmarshal(request(a, "", contract.CapacityPath, "", 200, nil), &capacity))
		require.Equal(t, contract.Capacity{Status: "ready", Available: 1, Slots: 1}, capacity)
		t.Logf("READY disk pressure free_kib=%d fresh job refused, buyer read retained, slot restored", remaining>>10)
	}
	require.NoError(t, os.Chmod(database, 0o640))
	require.NoError(t, json.Unmarshal(request(a, "", contract.CapacityPath, "", 200, nil), &capacity))
	require.Equal(t, contract.Capacity{Status: contract.Unavailable}, capacity)
	request(a, "fresh", contract.Path, good, 503, nil)
	require.NoError(t, os.Chmod(database, 0o600))
	require.NoError(t, os.Rename(filepath.Join(tmp, "deployment-health.json"), filepath.Join(tmp, "withdrawn.json")))
	require.Eventually(t, func() bool {
		resp, err := a.Get(endpoint + contract.CapacityPath)
		if resp != nil {
			resp.Body.Close()
		}
		return err != nil
	}, 8*time.Second, 250*time.Millisecond)
	stop()
	t.Log("READY withdrawing deployment health stopped the listener")
	publishObservation(t, tmp)
	_, err = privateState(state, contract.Digest([]byte("another approval")))
	require.Error(t, err)
	t.Log("READY duplicate launch, shared state and changed approval rejected. Unsafe storage closed capacity and refused new jobs")
	binary, err := os.Executable()
	require.NoError(t, err)
	endpoint, certificate, finish := startWorker(t, initial, testRoot+"="+tmp, "VROOLI_TLS_RELAY_TEST=1", "VROOLI_TEST_STATE="+state, "VROOLI_TEST_SITE="+siteRoot, binary, "-test.run=^TestDisposableRelay$", "-test.timeout=6m")
	defer finish()
	require.NotEqual(t, initialCertificate, certificate)
	stale := clientFor(initialCertificate)
	defer stale.CloseIdleConnections()
	res, err := stale.Get(endpoint + contract.CapacityPath)
	if res != nil {
		res.Body.Close()
	}
	require.Error(t, err)
	t.Log("READY replaced listener rejected by prior TLS pin before credential delivery")
	a, b = clientFor(certificate), clientFor(certificate)
	defer a.CloseIdleConnections()
	defer b.CloseIdleConnections()
	require.Contains(t, string(request(b, "b", contract.Path+"/"+previous, "", 200, nil)), previous)
	request(a, "a", contract.Path+"/"+previous, "", 404, nil)
	request(a, "a", contract.Path, good, 409, nil)
	t.Log("READY same approval reopened private state, buyer separation retained across restart")
	if os.Getenv("VROOLI_INSTALLED_VERIFICATION_CLIENT") != "" {
		checkout("TestInstalledWebsiteClient", certificate)
		if os.Getenv("VROOLI_REVIEWED_CAPACITY_TEST") != "" {
			// Only the synthetic HTTPS site uses the test relay. Exercise
			// x402, the final admission and withdrawal on a fresh launch
			// of the signed worker with its normal restricted connector.
			stopped := time.Now()
			finish()
			require.Less(t, time.Since(stopped), 8*time.Second)
			t.Log("READY supervisor pipe closure stopped worker before health timeout")
			publishObservation(t, tmp)
			endpoint, certificate, finish = startWorker(t, initial, append([]string{exe}, args...)...)
			defer finish()
			require.NotEqual(t, initialCertificate, certificate)
			a = clientFor(certificate)
			defer a.CloseIdleConnections()
			checkout("TestWebsiteVerificationExternalX402", certificate)
			t.Log("Reviewed lease and dedicated x402 delivery verified")
			t.Log("READY installed client and independent x402 delivery on packaged worker")
		}
	}
	// Establish positive health immediately before withdrawing just the
	// enrollment. A stale deployment must not explain the loss of service.
	publishObservation(t, tmp)
	require.NoError(t, json.Unmarshal(request(a, "", contract.CapacityPath, "", 200, nil), &capacity))
	require.Equal(t, contract.Capacity{Status: "ready", Available: 1, Slots: 1}, capacity)
	if port != nil {
		denied := receive('D')
		require.Equal(t, "enrollment_required", denied.State)
		require.Empty(t, denied.BindingSHA256)
	} else {
		body, err := read(live)
		require.NoError(t, err)
		var replacement workloads.CapacityReview
		require.NoError(t, decode(body, &replacement))
		replacement.BindingSHA256 = contract.Digest([]byte("replacement enrollment"))
		replacement.ReviewedAt = time.Now().UTC()
		writeFixture(t, live+".tmp", encode(t, replacement))
		require.NoError(t, os.Rename(live+".tmp", live))
	}
	require.Eventually(t, func() bool {
		resp, err := a.Get(endpoint + contract.CapacityPath)
		if resp != nil {
			resp.Body.Close()
		}
		return err != nil
	}, 8*time.Second, 250*time.Millisecond)
	finish()
	if port != nil {
		t.Log("READY revoked enrollment stopped the listener on the same machine")
	} else {
		t.Log("READY changed enrollment stopped the listener on the same machine")
	}
}

// The host adapter is linked only into the opt-in test subprocess. The isolated
// binary and TCP descriptor protocol are identical to the reviewed release.
func TestDisposableRelay(t *testing.T) {
	tmp := os.Getenv(testRoot)
	if tmp == "" || os.Getenv("VROOLI_TLS_RELAY_TEST") != "1" {
		t.Skip("private TLS peer only")
	}
	require.NoError(t, checkLimits())
	root := filepath.Join(tmp, "release")
	l, manifest, err := prepare(root)
	require.NoError(t, err)
	hash := contract.Digest(manifest)
	require.Equal(t, []string{"https://example.com"}, l.Origins)
	require.NoError(t, approve(root, filepath.Join(tmp, "authority.pem"), "ephemeral-worker-rehearsal", hash, manifest))
	state, err := privateState(os.Getenv("VROOLI_TEST_STATE"), hash)
	require.NoError(t, err)
	defer state.Close()
	body, err := os.ReadFile(filepath.Join(tmp, "healthy.html"))
	require.NoError(t, err)
	site := verificationtest.NewSite(t, strings.Replace(string(body), "</head>", `<link rel="stylesheet" href="/theme.css"></head>`, 1), filepath.Join(os.Getenv("VROOLI_TEST_SITE"), "site"))
	ca := filepath.Join(tmp, "test-ca.pem")
	writeFixture(t, ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: site.Certificate().Raw}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	require.NoError(t, supervise(ctx, cancel, filepath.Join(tmp, "deployment-health.json"), filepath.Join(tmp, "live-capacity.json"), l))
	err = launchIsolated(ctx, root, filepath.Join(state.Name(), hash), 0, l, func(ctx context.Context, authority string) (*os.File, error) {
		c, err := site.Dial(ctx, "tcp", authority)
		if err != nil {
			return nil, err
		}
		defer c.Close()
		return c.(*net.TCPConn).File()
	}, ca)
	require.NoError(t, err)
}
