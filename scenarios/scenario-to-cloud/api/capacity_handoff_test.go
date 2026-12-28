//go:build s2c_qualification

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"scenario-to-cloud/authz"
	"scenario-to-cloud/computemanager"
	bridgereach "scenario-to-cloud/reach/bridge"
)

// Invoked by TestVerifiedServiceCapacityHandoff in Compute Manager.
func TestLocalCapacityHandoff(t *testing.T) {
	var cfg struct{ Base, Bridge, Token, Want, Instance, Address, Machine string }
	if err := json.NewDecoder(os.Stdin).Decode(&cfg); err != nil {
		t.Skip("requires Compute Manager's isolated capacity fixture")
	}
	for _, endpoint := range []string{cfg.Base, cfg.Bridge} {
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "" || u.RawQuery != "" || u.User != nil || u.Fragment != "" || cfg.Token == "" || cfg.Want == "" || cfg.Instance == "" || cfg.Address == "" {
			t.Fatal("invalid loopback fixture")
		}
	}
	client := computemanager.NewWithResolver(&http.Client{}, func(context.Context) (string, error) { return cfg.Base, nil })
	bridgeClient := nodereach.New(nodereach.Config{BridgeURL: cfg.Bridge, Token: "fixture-cloud-owner"})
	client.Bindings = bridgereach.NewBindingReader(bridgeClient)
	svc := &Server{computeManager: client}
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/preflight/capacity?offer_id=website-verification&instance_id="+cfg.Instance, nil)
	request.RemoteAddr = "127.0.0.1:1111"
	request.Header.Set("X-Vrooli-Local-Session", cfg.Token)
	unauthorized := httptest.NewRecorder()
	svc.handleCapacityReview(unauthorized, request)
	if unauthorized.Code != 403 {
		t.Fatalf("unverified caller %d", unauthorized.Code)
	}
	operator := authn.NewPersonalLocalProviderWithSessionToken(cfg.Token, authz.ScopeRead)
	owner, err := operator.VerifyRequest(request.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	authentication := authn.Config{Providers: []authn.Provider{operator}}
	enforcer, err := authz.New(authz.Config{
		Authn: authentication, Mode: authz.ModePersonalLocal, BindLoopback: true, AllowedHosts: []string{"127.0.0.1"},
		Policy: authz.NewStaticPolicy(authz.PolicyDocument{}),
	}, authz.TargetResolverFunc(func(context.Context, string) (authz.Target, bool, error) {
		t.Error("capacity read must not resolve a deployment")
		return authz.Target{}, false, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	routes := mux.NewRouter()
	routes.Use(enforcer.Middleware)
	routes.HandleFunc("/api/v1/preflight/capacity", svc.handleCapacityReview).Methods(http.MethodGet)
	secured := authn.Middleware(authentication)(routes)
	request.Header.Del("X-Vrooli-Local-Session")
	request.Header.Set("Authorization", "Bearer unverified-fixture")
	missing := httptest.NewRecorder()
	secured.ServeHTTP(missing, request)
	if missing.Code != http.StatusUnauthorized {
		t.Fatalf("invalid desktop proof received %d", missing.Code)
	}
	request.Header.Set("Authorization", "Bearer "+cfg.Token)
	got := httptest.NewRecorder()
	secured.ServeHTTP(got, request)
	var review workloads.CapacityReview
	if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(got.Body.Bytes(), &review) != nil || review.State != cfg.Want {
		t.Fatalf("wanted %s, status=%d body=%s", cfg.Want, got.Code, got.Body.String())
	}
	for _, private := range []string{owner.Subject, cfg.Token, cfg.Address, cfg.Machine} {
		if private != "" && strings.Contains(got.Body.String(), private) {
			t.Fatal("exposed private instance facts")
		}
	}

	if dir := os.Getenv("VROOLI_GUEST_REVIEW_DIR"); dir != "" {
		if !filepath.IsAbs(dir) {
			t.Fatal("guest transfer directory must be absolute")
		}
		out, err := os.OpenFile(filepath.Join(dir, "capacity.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = out.Write(got.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
		if err = out.Close(); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "target.test"), []byte("machine:"+cfg.Machine), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if cfg.Want != "eligible_for_deployment_review" {
		if len(review.WorkerEnvironment) != 0 || review.TargetSHA256 != "" || review.BindingSHA256 != "" || !review.ReviewedAt.IsZero() {
			t.Fatal("blocked rental returned worker environment")
		}
		return
	}
	if cfg.Machine == "" || review.TargetSHA256 != verification.Digest([]byte("machine:"+cfg.Machine)) {
		t.Fatal("eligibility lost the enrolled machine binding")
	}
	worker := review.WorkerEnvironment
	if len(worker) != 2 || !review.CanStart(time.Now()) || worker[verification.WorkerSlotsEnv] != "1" || worker[verification.WorkerDrainAtEnv] != review.AdmitBefore.UTC().Format(time.RFC3339Nano) {
		t.Fatal("eligibility did not deliver the exact worker lease")
	}
	if os.Getenv("VROOLI_CAPACITY_OPERATOR_QUALIFICATION") == "1" {
		t.Run("dashboard_and_cli", func(t *testing.T) {
			qualifyCapacityOperator(t, secured, cfg.Token, review)
		})
	}
	if os.Getenv("VROOLI_CAPACITY_WORKER_QUALIFICATION") == "1" {
		qualifyDedicatedLease(t, got.Body.Bytes())
	}
	if os.Getenv("VROOLI_CAPACITY_ORDER_QUALIFICATION") == "1" {
		qualifyWebsiteOrders(t, worker)
	}
}

// Pass only the two reviewed non-secret settings into isolated LPBS and
// Device Control binaries. No production configuration or operator account.
func qualifyWebsiteOrders(t *testing.T, worker map[string]string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-p", "1", "-tags", "lpbs_qualification", "./journeytest", "-run", "^TestWebsiteVerificationPaidJourney$", "-count=1", "-v", "-timeout", "3m")
	cmd.Dir = filepath.Join("..", "..", "landing-page-business-suite", "api")
	cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "GOWORK=off", "TEST_DATABASE_URL=",
		verification.WorkerSlotsEnv + "=" + worker[verification.WorkerSlotsEnv],
		verification.WorkerDrainAtEnv + "=" + worker[verification.WorkerDrainAtEnv],
	}
	out, err := cmd.CombinedOutput()
	result := string(out)
	if err != nil || !strings.Contains(result, "--- PASS: TestWebsiteVerificationPaidJourney") || !strings.Contains(result, "1/1 verification slots available") {
		t.Fatalf("bounded order journey failed: %v\n%s", err, result)
	}
	t.Log("verified one leased worker slot through LPBS checkout, three Chromium reports and three matching seller postings")
}

// The raw owner response is available only inside this temporary, isolated
// fixture. Qualification uses the dedicated worker's own admission verifier,
// a signed rehearsal release and throwaway service credentials. Passing an
// environment pair alone would miss policy and review binding errors.
func qualifyDedicatedLease(t *testing.T, response []byte) {
	t.Helper()
	sdk := os.Getenv("VROOLI_X402_SDK_DIR")
	if !filepath.IsAbs(sdk) {
		t.Fatal("set VROOLI_X402_SDK_DIR to the isolated pinned SDK workspace")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	root := t.TempDir()
	lease := filepath.Join(root, "synthetic-capacity.json")
	if err := os.WriteFile(lease, response, 0600); err != nil {
		t.Fatal(err)
	}
	client := filepath.Join(root, "client")
	for _, stage := range []struct {
		name string
		args []string
	}{
		{"verification-qualify", []string{"OUT=" + client}},
		{"verification-worker-qualify", []string{"OUT=" + filepath.Join(root, "worker"), "CLIENT_DIR=" + client}},
	} {
		cmd := exec.CommandContext(ctx, "make", append([]string{stage.name}, stage.args...)...)
		cmd.Dir = filepath.Join("..", "..", "device-control")
		cmd.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "TEST_DATABASE_URL=", "VROOLI_REVIEWED_CAPACITY_TEST=" + lease, "VROOLI_X402_SDK_DIR=" + sdk}
		if stage.name == "verification-worker-qualify" {
			// systemd-run --user needs the operator's local session bus for
			// transient cgroup enforcement. The child gets no service tokens.
			cmd.Env = append(cmd.Env, "XDG_RUNTIME_DIR="+os.Getenv("XDG_RUNTIME_DIR"))
			if security := os.Getenv("VROOLI_VERIFICATION_SECURITY_REVIEW"); security != "" {
				if !filepath.IsAbs(security) {
					t.Fatal("the reviewed security input must be an absolute path")
				}
				cmd.Env = append(cmd.Env, "VROOLI_VERIFICATION_SECURITY_REVIEW="+security)
				verifyPublishedContract(t, ctx, client, security)
			}
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", stage.name, err, out)
		}
		if stage.name == "verification-worker-qualify" {
			const success = "Reviewed lease and dedicated x402 delivery verified"
			if !strings.Contains(string(out), success) {
				t.Fatal("dedicated worker did not verify the reviewed lease with both test buyers")
			}
			t.Log(success)
		}
	}
}

// Check the same signed client that is about to be installed. A private
// rehearsal cannot manufacture public artifact approval or a purchase URL.
func verifyPublishedContract(t *testing.T, ctx context.Context, client, reviewPath string) {
	t.Helper()
	var review struct {
		ClientSHA256 string `json:"client_sha256"`
	}
	raw, err := os.ReadFile(reviewPath)
	if err != nil || json.Unmarshal(raw, &review) != nil || len(review.ClientSHA256) != 64 {
		t.Fatal("missing reviewed client digest")
	}
	repo := filepath.Join("..", "..", "..")
	checker := filepath.Join(t.TempDir(), "release-check")
	build := exec.CommandContext(ctx, "go", "build", "-trimpath", "-buildvcs=false", "-o", checker, "./scenarios/device-control/verification/release")
	build.Dir = repo
	build.Env = []string{"HOME=" + os.Getenv("HOME"), "PATH=" + os.Getenv("PATH"), "CGO_ENABLED=0"}
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build private verifier: %v\n%s", err, out)
	}
	cmd := exec.CommandContext(ctx, "node", "scenarios/landing-page-business-suite/scripts/verify-client-discovery.mjs",
		"--dir", filepath.Join(client, "rehearsal"), "--verifier", checker, "--public-key", filepath.Join(client, "rehearsal-public.pem"),
		"--key-id", "website-verification-ephemeral-rehearsal", "--sha256", review.ClientSHA256, "--rehearsal")
	cmd.Dir = repo
	cmd.Env = build.Env
	out, err := cmd.CombinedOutput()
	var plugin struct {
		Disposition string `json:"disposition"`
		Release     struct {
			Status    string
			Published *bool
			Artifact  struct{ SHA256 string }
		}
	}
	if err != nil || json.Unmarshal(out, &plugin) != nil || plugin.Disposition != "free-discovery-only" || plugin.Release.Status != "verified_private_rehearsal" || plugin.Release.Published == nil || *plugin.Release.Published || plugin.Release.Artifact.SHA256 != review.ClientSHA256 {
		t.Fatalf("private signed client failed discovery verification: %v\n%s", err, out)
	}
	t.Log("Reviewed plugin matched the independent archive digest", review.ClientSHA256)
}
