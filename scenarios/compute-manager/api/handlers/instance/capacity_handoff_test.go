//go:build compute_qualification

package instance

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	cm "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/proto"
)

func startEnrollmentPeer(t *testing.T, ctx context.Context) (enrollmentPeer, func()) {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bridge.test")
	build := exec.CommandContext(ctx, "go", "test", "-p", "1", "-c", "-tags", "compute_qualification", "-o", bin, "./handlers/machines")
	build.Dir = filepath.Join("..", "..", "..", "..", "vrooli-bridge", "api")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build disposable Bridge peer: %v\n%s", err, out)
	}
	cmd := exec.CommandContext(ctx, bin, "-test.run", "^TestVerificationEnrollmentPeer$", "-test.timeout", "9m")
	cmd.Env = []string{"VROOLI_VERIFICATION_PEER=isolated", "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir()}
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	in, out := json.NewDecoder(output), json.NewEncoder(input)
	call := func(online bool, request, reply proto.Message) error {
		body, err := proto.Marshal(request)
		if err != nil {
			return err
		}
		if err := out.Encode(map[string]any{"method": request.ProtoReflect().Descriptor().Name(), "body": body, "online": online}); err != nil {
			return err
		}
		var result []byte
		if err := in.Decode(&result); err != nil {
			return err
		}
		return proto.Unmarshal(result, reply)
	}
	return call, func() {
		input.Close()
		end, _ := io.ReadAll(io.MultiReader(in.Buffered(), output))
		if err := cmd.Wait(); err != nil || !bytes.Contains(end, []byte("PASS")) {
			t.Errorf("Bridge enrollment did not close: %v\n%s", err, end)
		}
	}
}

// Exercise the actual private Connect read contract across module boundaries.
// No provider or desktop authority is loaded. The ephemeral router serves two
// canonical reads and rejects all mutations regardless of the session.
func TestVerifiedServiceCapacityHandoff(t *testing.T) {
	timeout := 120 * time.Second
	media := os.Getenv("VROOLI_VERIFICATION_GUEST_PAYLOAD")
	if media != "" {
		if !filepath.IsAbs(media) || os.Getenv("VROOLI_CAPACITY_WORKER_QUALIFICATION") != "" || os.Getenv("VROOLI_CAPACITY_ORDER_QUALIFICATION") != "" || os.Getenv("VROOLI_CAPACITY_OPERATOR_QUALIFICATION") != "" {
			t.Fatal("choose the isolated guest owner only")
		}
		timeout = 8 * time.Minute
	}
	if os.Getenv("VROOLI_CAPACITY_ORDER_QUALIFICATION") == "1" {
		timeout = 5 * time.Minute
	}
	if os.Getenv("VROOLI_CAPACITY_WORKER_QUALIFICATION") == "1" {
		timeout = 11 * time.Minute
		if !filepath.IsAbs(os.Getenv("VROOLI_X402_SDK_DIR")) {
			t.Fatal("dedicated handoff requires the isolated SDK directory")
		}
		if os.Getenv("VROOLI_CAPACITY_ORDER_QUALIFICATION") == "1" {
			t.Fatal("choose the dedicated or local order journey")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	dir := filepath.Join("..", "..", "..", "..", "scenario-to-cloud", "api")
	bin := filepath.Join(t.TempDir(), "capacity-review.test")
	build := exec.CommandContext(ctx, "go", "test", "-p", "1", "-c", "-tags", "s2c_qualification", "-o", bin, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build Scenario to Cloud client: %v\n%s", err, out)
	}
	const token = "capacity-pilot-test-session"
	operator := authn.NewPersonalLocalProviderWithSessionToken(token)
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	req.RemoteAddr = "127.0.0.1:8888"
	req.Header.Set("X-Vrooli-Local-Session", token)
	owner, err := operator.VerifyRequest(ctx, req)
	if err != nil {
		t.Fatalf("synthetic session: %v", err)
	}
	var peer enrollmentPeer
	if media != "" || os.Getenv("VROOLI_VERIFICATION_BRIDGE_TEST") == "1" {
		var closePeer func()
		peer, closePeer = startEnrollmentPeer(t, ctx)
		defer closePeer()
	}
	start := time.Now()
	boot := qualifyFirstBoot
	var transfer string
	if media != "" {
		// Exercise the final five minutes of an already approved synthetic
		// hour. The actual provider request and worker share one UTC expiry.
		start = start.Add(-55 * time.Minute)
		transfer, err = os.MkdirTemp("/tmp", "verification-review-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.RemoveAll(transfer); err != nil {
				t.Error(err)
			}
		})
		boot = func(t *testing.T, script string) {
			qualifyFirstBoot(t, script)
			if err := os.WriteFile(filepath.Join(transfer, "bootstrap"), []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	runBoundedHetzner(t, owner.Subject, start, peer, boot, func(svc *service, bridge *verificationBridge, bridgeURL, want string) {
		_, handler := cm.NewInstanceServiceHandler(svc)
		reads := http.NewServeMux()
		reads.Handle(cm.InstanceServiceGetInstanceProcedure, handler)
		reads.Handle(cm.InstanceServiceGetSpendReceiptProcedure, handler)
		server := httptest.NewServer(authn.Middleware(authn.Config{Providers: []authn.Provider{operator}})(reads))
		defer server.Close()
		rental, err := svc.repo.Get(ctx, "42")
		if err != nil {
			t.Fatal(err)
		}
		review := func(want, output string) []byte {
			data, _ := json.Marshal(map[string]string{"base": server.URL, "bridge": bridgeURL, "token": token, "want": want, "machine": rental.BridgeMachineID})
			command := exec.CommandContext(ctx, bin, "-test.run", "^TestLocalCapacityHandoff$", "-test.v")
			command.Stdin = bytes.NewReader(data)
			command.Dir = dir
			if output != "" {
				command.Env = append(os.Environ(), "VROOLI_GUEST_REVIEW_DIR="+output)
			}
			out, err := command.CombinedOutput()
			if err != nil || !bytes.Contains(out, []byte("--- PASS: TestLocalCapacityHandoff")) {
				t.Fatalf("scenario-to-cloud %s: %v\n%s", want, err, out)
			}
			return out
		}
		initial := ""
		if want == "eligible_for_deployment_review" {
			initial = transfer
		}
		out := review(want, initial)
		if want == "eligible_for_deployment_review" && transfer != "" {
			guest := exec.CommandContext(ctx, "go", "run", "-p", "1", "-tags", "compute_qualification", "./cmd/verification-guest")
			guest.Dir = filepath.Join("..", "..")
			guest.Env = append(os.Environ(), "VROOLI_GUEST_REVIEW_DIR="+transfer)
			guest.Stdout, guest.Stderr = os.Stdout, os.Stderr
			liveGuest(t, guest, transfer, bridge, review)
			t.Log("Verified one approved synthetic bootstrap, reviewed worker lease and guest shutdown")
		}
		if want == "eligible_for_deployment_review" && os.Getenv("VROOLI_CAPACITY_OPERATOR_QUALIFICATION") == "1" {
			if !bytes.Contains(out, []byte("--- PASS: TestLocalCapacityHandoff/dashboard_and_cli")) {
				t.Fatal("missing CLI and dashboard qualification")
			}
			t.Log("Verified CLI JSON and two dashboards via the UI proxy and authenticated API with synthetic desktop preload. Anonymous request and redirect refused")
		}
		if want == "eligible_for_deployment_review" && os.Getenv("VROOLI_CAPACITY_ORDER_QUALIFICATION") == "1" {
			if !bytes.Contains(out, []byte("verified one leased worker slot")) {
				t.Fatal("missing bounded order result")
			}
			t.Log("one-slot worker honored the lease across LPBS, Device Control, Treasury and Money Ledger")
		}
		if want == "eligible_for_deployment_review" && os.Getenv("VROOLI_CAPACITY_WORKER_QUALIFICATION") == "1" {
			if !bytes.Contains(out, []byte("Reviewed lease and dedicated x402 delivery verified")) {
				t.Fatal("the independent buyers did not confirm the dedicated lease")
			}
			if os.Getenv("VROOLI_VERIFICATION_SECURITY_REVIEW") != "" {
				if !bytes.Contains(out, []byte("Reviewed plugin matched the independent archive digest")) {
					t.Fatal("missing private client verification")
				}
				t.Log("Honored the explicit security review, enrolled target and approved private plugin digest")
			}
			t.Log("Reviewed lease and dedicated x402 delivery verified. Private bearer, pinned TLS and one-slot worker. No actual provider, chain or funds.")
		}
		t.Logf("Scenario to Cloud read through local operator authority: %s", want)
	})
}

// Only two fixed test events cross the private channel. A disposable
// worker never chooses a target, approval, enrollment or operation. The
// authenticated operator fixtures remain outside the guest throughout.
func liveGuest(t *testing.T, guest *exec.Cmd, transfer string, bridge *verificationBridge, review func(string, string) []byte) {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(transfer, "review.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err = guest.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- guest.Wait(); _ = l.Close() }()
	defer func() {
		if err := <-done; err != nil {
			t.Errorf("verification guest: %v", err)
		}
	}()
	conn, err := l.AcceptUnix()
	if err != nil {
		t.Fatal("guest did not open the private review channel")
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(3 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		event byte
		want  string
	}{{'R', "eligible_for_deployment_review"}, {'D', "enrollment_required"}} {
		var signal [1]byte
		if _, err = io.ReadFull(conn, signal[:]); err != nil || signal[0] != step.event {
			t.Fatalf("missing guest review stage %c: %v", step.event, err)
		}
		if step.event == 'D' {
			bridge.retirePeer(t)
		}
		dir := t.TempDir()
		review(step.want, dir)
		body, err := os.ReadFile(filepath.Join(dir, "capacity.json"))
		if err != nil || len(body) > 32<<10 || !json.Valid(body) {
			t.Fatal("invalid guest review")
		}
		if _, err = conn.Write(append(bytes.TrimSpace(body), '\n')); err != nil {
			t.Fatal(err)
		}
		t.Logf("Current operator review delivered to isolated worker: %s", step.want)
	}
}
