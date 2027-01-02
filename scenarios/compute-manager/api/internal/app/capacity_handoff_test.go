//go:build compute_qualification

package app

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
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const eligible = "eligible_for_deployment_review"

func set(name string) bool { return os.Getenv(name) == "1" }

// Scenario to Cloud's own code reads a rental from this whole app, through the
// real calls and the operator's own session, at every stage of its life. The
// provider is a pretend one, and so is Bridge unless a test asks for its real
// machine records. A guest payload adds one offline machine on this computer.
func TestVerifiedServiceCapacityHandoff(t *testing.T) { // [REQ:COMPUTEM-P1-009]
	media := os.Getenv("VROOLI_VERIFICATION_GUEST_PAYLOAD")
	operators, orders, worker := set("VROOLI_CAPACITY_OPERATOR_QUALIFICATION"), set("VROOLI_CAPACITY_ORDER_QUALIFICATION"), set("VROOLI_CAPACITY_WORKER_QUALIFICATION")
	timeout := 2 * time.Minute
	switch {
	case media != "" && (!filepath.IsAbs(media) || operators || orders || worker), orders && worker:
		t.Fatal("choose one of the guest, the order and the dedicated worker")
	case worker && !filepath.IsAbs(os.Getenv("VROOLI_X402_SDK_DIR")):
		t.Fatal("the dedicated worker needs the isolated SDK directory")
	case media != "":
		timeout = 8 * time.Minute
	case orders:
		timeout = 5 * time.Minute
	case worker:
		timeout = 11 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()

	reviewer := filepath.Join("..", "..", "..", "..", "scenario-to-cloud", "api")
	bin := filepath.Join(t.TempDir(), "capacity-review.test")
	build := exec.CommandContext(ctx, "go", "test", "-p", "1", "-c", "-tags", "s2c_qualification", "-o", bin, ".")
	build.Dir = reviewer
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build Scenario to Cloud's review: %v\n%s", err, out)
	}

	bridge := newBridge(t)
	if media != "" || set("VROOLI_VERIFICATION_BRIDGE_TEST") {
		bridge.useRealRecords(t, ctx)
	}
	const token = "capacity-pilot-test-session"
	app := run(t, bridge.handler(), authn.NewPersonalLocalProviderWithSessionToken(token))
	records := httptest.NewServer(bridge.handler())
	t.Cleanup(records.Close)
	session := header("X-Vrooli-Local-Session", token)
	accounts := accountsconnect.NewAccountsServiceClient(app.client, app.url, session)
	rentals := rentalconnect.NewRentalServiceClient(app.client, app.url, session)
	apply := func(change *rentalv1.Change) string {
		t.Helper()
		seen, err := rentals.ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: change}))
		if err != nil {
			t.Fatal(err)
		}
		done, err := rentals.ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: seen.Msg.GetReview().GetDigest(), IdempotencyKey: uuid.NewString()}))
		if err != nil {
			t.Fatalf("%v (%s)", err, seen.Msg.GetReview().GetGateReason())
		}
		return done.Msg.GetOperation().GetComputerId()
	}

	if _, err := accounts.Connect(ctx, connect.NewRequest(&accountsv1.ConnectRequest{ProviderId: "hetzner", Permission: accountsv1.Permission_PERMISSION_RENT})); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.SetLimit(ctx, connect.NewRequest(&accountsv1.SetLimitRequest{Monthly: &sharedv1.Money{Currency: "EUR", Micros: 50_000_000}})); err != nil {
		t.Fatal(err)
	}
	id := apply(&rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: "hetzner/fsn1/cx23", Name: "checks", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(3 * time.Hour)}}}})
	instance := strings.TrimPrefix(id, "rental:")
	eventually(t, "the server has joined", func() bool { return bridge.starts.Load() == 1 })
	servers := app.cloud.Machines()
	if len(servers) != 1 || bridge.creates.Load() != 1 {
		t.Fatalf("%d servers, joined %d times", len(servers), bridge.creates.Load())
	}
	script := servers[0].UserData
	if !strings.Contains(script, bridge.key) || strings.Contains(script, "private-comment") {
		t.Fatal("the first start lets in someone else, or says more than it has to")
	}
	tryFirstBoot(t, script)

	review := func(want, output string) string {
		t.Helper()
		facts, err := json.Marshal(map[string]string{"base": app.url, "bridge": records.URL, "token": token, "want": want, "instance": instance, "address": bridge.address(), "machine": bridge.machine()})
		if err != nil {
			t.Fatal(err)
		}
		command := exec.CommandContext(ctx, bin, "-test.run", "^TestLocalCapacityHandoff$", "-test.v")
		command.Stdin, command.Dir = bytes.NewReader(facts), reviewer
		if output != "" {
			command.Env = append(os.Environ(), "VROOLI_GUEST_REVIEW_DIR="+output)
		}
		out, err := command.CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("--- PASS: TestLocalCapacityHandoff")) {
			t.Fatalf("Scenario to Cloud, wanting %s: %v\n%s", want, err, out)
		}
		return string(out)
	}

	// Three hours is longer than a check may last.
	review("unbounded", "")
	left := 50 * time.Minute
	if media != "" {
		left = 5*time.Minute - 5*time.Second
	}
	apply(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: timestamppb.New(time.Now().Add(left))}}})
	review("enrollment_required", "")

	bridge.online.Store(true)
	defer bridge.retire(t)
	if media != "" {
		transfer := t.TempDir()
		if err := os.WriteFile(filepath.Join(transfer, "bootstrap"), []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		review(eligible, transfer)
		guest := exec.CommandContext(ctx, "go", "run", "-p", "1", "-tags", "compute_qualification", "./cmd/verification-guest")
		guest.Dir = filepath.Join("..", "..")
		guest.Env = append(os.Environ(), "VROOLI_GUEST_REVIEW_DIR="+transfer)
		guest.Stdout, guest.Stderr = os.Stdout, os.Stderr
		liveGuest(t, guest, transfer, bridge, review)
	} else {
		out := review(eligible, "")
		for line, wanted := range map[string]bool{
			"--- PASS: TestLocalCapacityHandoff/dashboard_and_cli":   operators,
			"verified one leased worker slot":                        orders,
			"Reviewed lease and dedicated x402 delivery verified":    worker,
			"Reviewed plugin matched the independent archive digest": worker && os.Getenv("VROOLI_VERIFICATION_SECURITY_REVIEW") != "",
		} {
			if wanted && !strings.Contains(out, line) {
				t.Fatalf("missing %q", line)
			}
		}
	}

	bridge.retire(t)
	bridge.online.Store(false)
	apply(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}})
	eventually(t, "it is really gone", func() bool {
		ended, err := rentals.ListEnded(ctx, connect.NewRequest(&rentalv1.ListEndedRequest{}))
		return err == nil && len(ended.Msg.GetReceipts()) == 1 && ended.Msg.GetReceipts()[0].GetReallyGone()
	})
	review("unavailable", "")
}

// Only two fixed events cross the private channel. The worker inside never
// chooses a target, an approval or an operation, and the operator's session
// stays outside.
func liveGuest(t *testing.T, guest *exec.Cmd, transfer string, bridge *pretendBridge, review func(want, output string) string) {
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
	}{{'R', eligible}, {'D', "enrollment_required"}} {
		var signal [1]byte
		if _, err = io.ReadFull(conn, signal[:]); err != nil || signal[0] != step.event {
			t.Fatalf("missing guest review stage %c: %v", step.event, err)
		}
		if step.event == 'D' {
			bridge.retire(t)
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
	}
}

// tryFirstBoot runs the start-up script the provider was given, in a namespace
// with its own empty /etc and /root and no network. It never runs outside one.
func tryFirstBoot(t *testing.T, script string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bwrap", "--unshare-all", "--die-with-parent", "--new-session", "--uid", "0", "--gid", "0",
		"--ro-bind", "/usr", "/usr", "--symlink", "usr/bin", "/bin", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--tmpfs", "/tmp", "--tmpfs", "/root", "--tmpfs", "/run", "--dir", "/etc", "--proc", "/proc", "--dev", "/dev",
		"--clearenv", "--setenv", "PATH", "/usr/bin", "/bin/sh", "-eu", "-c", `
cat > /run/boot
test "$(wc -l < /proc/net/route)" -eq 1
sh /run/boot
sh /run/boot
test "$(stat -c %a /root/.ssh)" = 700
test "$(stat -c %a /root/.ssh/authorized_keys)" = 600
test "$(wc -l < /root/.ssh/authorized_keys)" -eq 1
grep -q '^ssh-ed25519 ' /root/.ssh/authorized_keys
test -z "$(ls -A /etc)"
echo "first boot is right"
`)
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "first boot is right" {
		t.Fatalf("isolated first boot: %v %s", err, out)
	}
}

func newBridge(t *testing.T) *pretendBridge {
	key := newPublicKey(t)
	return &pretendBridge{key: publicLine(key), fingerprint: fingerprint(key), id: "fixture-machine"}
}

func (b *pretendBridge) handler() http.Handler {
	mux := http.NewServeMux()
	b.serve(mux)
	return mux
}
