package apppackage

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	component "github.com/vrooli/vrooli/packages/desktop-component"
)

func TestWindowsSandboxHasOneUnambiguousReadOnlyInput(t *testing.T) {
	path := `C:\Synthetic α & Test\input`
	policy, err := sandboxPolicy(path)
	if err != nil {
		t.Fatal(err)
	}
	var c sandboxConfiguration
	if err := xml.Unmarshal([]byte(policy), &c); err != nil {
		t.Fatal(err)
	}
	if !c.Input.ReadOnly || c.Input.HostFolder != path || c.Input.SandboxFolder != guestInput || strings.Count(policy, "<MappedFolder>") != 1 ||
		strings.Contains(policy, "LogonCommand") || c.ProtectedClient != "Enable" {
		t.Fatal(policy)
	}
	for _, mode := range []string{c.Networking, c.VGpu, c.ClipboardRedirection, c.AudioInput, c.VideoInput, c.PrinterRedirection} {
		if mode != "Disable" {
			t.Fatal(policy)
		}
	}
	for _, bad := range []string{"", `C:\%USERPROFILE%\input`, "line\nfeed"} {
		if _, err := sandboxPolicy(bad); err == nil {
			t.Fatal("ambiguous mapping accepted")
		}
	}
}

func TestWindowsSandboxRawResponse(t *testing.T) {
	for raw, want := range map[string]int{
		`{"ExitCode":0}`: 0, `{"ExitCode":2}`: 2, "  { \"ExitCode\" : 23457 }\r\n": 23457,
	} {
		if got, err := sandboxGuestStatus(raw); err != nil || got != want {
			t.Fatalf("got %v, %v for %q", got, err, raw)
		}
	}
	for _, raw := range []string{"", "0", "{}", `{"exitcode":0}`, `{"ExitCode":null}`, `{"ExitCode":"0"}`,
		`{"ExitCode":0.0}`, `{"ExitCode":00}`, `{"ExitCode":-1}`, `{"ExitCode":4294967296}`, `{"ExitCode":2,"ExitCode":0}`,
		`{"ExitCode":0,"unknown":1}`, `{"ExitCode":0}{}`, `{"ExitCode":0}` + strings.Repeat(" ", 256)} {
		if _, err := sandboxGuestStatus(raw); err == nil {
			t.Fatalf("accepted malformed launcher response: %q", raw)
		}
	}
	out := limitedBuffer{limit: 14}
	for i, chunk := range []string{`{"ExitCode":0}`, "more", "after"} {
		if n, err := out.Write([]byte(chunk)); err != nil || n != len(chunk) || out.overflow != (i > 0) || out.builder.Len() > out.limit {
			t.Fatal("launcher output must be drained and bounded")
		}
	}
}

func TestWindowsSandboxNeedsFreshProbeTargetAndCleanup(t *testing.T) {
	for _, failure := range []string{"", "start", "wrong-id", "longer-id", "connect", "launcher-only", "launcher-challenge", "launcher-failure", "guest-zero", "wrong-probe", "cancelled", "cleanup"} {
		t.Run(failure, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			id, challenge := sessionID(), 0x5777
			stopped, probes := 0, 0
			run := func(ctx context.Context, args ...string) (int, string, error) {
				if !slices.Contains(args, id) || slices.Contains(args, "System") || slices.Contains(args, "--allow-write") {
					t.Fatal("unexpected authority", args)
				}
				switch args[0] {
				case "start":
					if failure == "start" {
						return -1, "", errors.New("refused")
					}
					if failure == "wrong-id" {
						return 0, sessionID(), nil
					}
					if failure == "longer-id" {
						return 0, id + "-extra", nil
					}
					return 0, "Session {" + strings.ToUpper(id) + "}\n", nil
				case "connect":
					if failure == "connect" {
						return 1, "", nil
					}
					return 0, "", nil
				case "stop":
					stopped++
					if ctx.Err() != nil {
						t.Fatal("cleanup inherited request cancellation")
					}
					if failure == "cleanup" {
						return 1, "", nil
					}
					return 0, "", nil
				case "exec":
					if !slices.Contains(args, "ExistingLogin") || !slices.Contains(args, "--raw") {
						t.Fatal(args)
					}
					if slices.Contains(args, `C:\Windows\System32\whoami.exe`) {
						return 0, `{"ExitCode":0}`, nil
					}
					if !slices.Contains(args, guestInput+`\`+guestProgram) {
						t.Fatal(args)
					}
					probes++
					response := fmt.Sprintf(`{"ExitCode":%d}`, challenge)
					switch failure {
					case "launcher-only":
						return 0, "", nil
					case "launcher-challenge":
						return challenge, "", nil
					case "launcher-failure":
						return 1, response, nil
					case "guest-zero":
						return 0, `{"ExitCode":0}`, nil
					case "wrong-probe":
						return 0, fmt.Sprintf(`{"ExitCode":%d}`, challenge+1), nil
					case "cancelled":
						cancel()
					}
					return 0, response, nil
				}
				t.Fatal(args)
				return -1, "", nil
			}
			err := runSandbox(ctx, run, id, "fixture-policy", challenge)
			if (err == nil) != (failure == "") || stopped != 1 || probes > 1 {
				t.Fatalf("result=%v stopped=%d probes=%d", err, stopped, probes)
			}
		})
	}
}

func TestWindowsSandboxOwnsAndReapsWindowConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	id := sessionID()
	connecting, exited := make(chan struct{}), make(chan struct{})
	run := func(ctx context.Context, args ...string) (int, string, error) {
		switch args[0] {
		case "start":
			return 0, id, nil
		case "connect":
			close(connecting)
			<-ctx.Done()
			close(exited)
			return -1, "", ctx.Err()
		case "exec":
			select {
			case <-connecting:
			case <-ctx.Done():
				return -1, "", ctx.Err()
			}
			if slices.Contains(args, guestInput+`\`+guestProgram) {
				return 0, `{"ExitCode":20481}`, nil
			}
			return 0, `{"ExitCode":0}`, nil
		case "stop":
			select {
			case <-exited:
			default:
				t.Fatal("left connector running")
			}
		}
		return 0, "", nil
	}
	if err := runSandbox(ctx, run, id, "fixture", 0x5001); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsSandboxGuestStatusContract(t *testing.T) {
	expected := map[int]string{
		guestExitIsolation:        "isolated guest identity check failed",
		guestExitReceipt:          "guest receipt or challenge check failed",
		guestExitCanary:           "unshared guest canary check failed",
		guestExitInput:            "guest input inventory check failed",
		guestExitWritable:         "guest input is writable",
		guestExitWriteProbe:       "guest input write probe failed",
		guestExitTree:             "staged tree verification failed",
		guestExitProfileDirectory: "private trial directory creation or verification failed",
		guestExitLifetime:         "supervisor lifetime handle check failed",
		guestExitStartup:          "packaged API startup failed",
		guestExitContainment:      "packaged API containment failed",
		guestExitEarlyExit:        "packaged API exited before readiness",
		guestExitTimeout:          "guest probe timed out",
		guestExitHealthNegative:   "unauthenticated API denial check failed",
		guestExitHealthPrivate:    "authenticated private API health check failed",
		guestExitShutdownRequest:  "shutdown request failed",
		guestExitShutdownExit:     "orderly shutdown failed",
		guestExitShutdownDeadline: "shutdown deadline exceeded",
		guestExitPostShutdown:     "packaged API continued after shutdown",
		guestExitStage:            "staged desktop entry verification failed",
		guestExitUnclassified:     "unclassified guest probe failure",
		guestExitProfileProof:     "private trial proof file publication failed",
	}
	labels := map[string]int{}
	for code, want := range expected {
		if code < 21 || code >= 100 {
			t.Fatalf("status %d is outside the private failure range", code)
		}
		got, ok := guestExitLabel(code)
		if !ok || got != want {
			t.Fatalf("status %d label = %q, %v; want %q", code, got, ok, want)
		}
		if other, duplicate := labels[want]; duplicate {
			t.Fatalf("status %d repeats label %q from status %d", code, want, other)
		}
		labels[want] = code
	}
	for _, code := range []int{0, 20, 43, 99, 100, 0x4000, 0x7fff} {
		if _, ok := guestExitLabel(code); ok {
			t.Fatalf("non-failure status %d has a failure label", code)
		}
	}
	err := failGuest(guestExitStartup, errors.New(`C:\private\guest output`))
	if !strings.Contains(err.Error(), expected[guestExitStartup]) || !strings.Contains(err.Error(), "guest status 30") ||
		strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "guest output") {
		t.Fatalf("unexpected guest error text %q", err)
	}
	var failure *guestExitError
	if !errors.As(err, &failure) || failure.code != guestExitStartup || failure.Unwrap() == nil {
		t.Fatalf("failure not structured: %v", err)
	}
}

func TestWindowsSandboxReportsStableGuestFailureLabel(t *testing.T) {
	id, challenge := sessionID(), 0x5777
	run := func(ctx context.Context, args ...string) (int, string, error) {
		switch args[0] {
		case "start":
			return 0, "Session {" + id + "}\n", nil
		case "connect", "stop":
			return 0, "", nil
		case "exec":
			if slices.Contains(args, `C:\Windows\System32\whoami.exe`) {
				return 0, `{"ExitCode":0}`, nil
			}
			return 0, `{"ExitCode":31}`, nil
		}
		t.Fatal(args)
		return -1, "", nil
	}
	err := runSandbox(t.Context(), run, id, "fixture-policy", challenge)
	if err == nil {
		t.Fatal("failure status accepted")
	}
	label, _ := guestExitLabel(guestExitContainment)
	if !strings.Contains(err.Error(), label) || !strings.Contains(err.Error(), "probe status 31") {
		t.Fatalf("failure is not actionable: %v", err)
	}
	for _, secret := range []string{"raw guest output", guestInput, `C:\`} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("failure leaked %q: %v", secret, err)
		}
	}
}

func TestMalformedDesktopRecheckInvalidatesAnOldPass(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, component.StartCheckFile)
	if err := os.WriteFile(path, []byte(`{"started":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, EntryFile), []byte("{} {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckDesktopStage(t.Context(), dir, ""); err == nil {
		t.Fatal("invalid stage accepted")
	}
	var result component.StartCheck
	if err := readStageJSON(path, &result); err != nil || result.Started || result.Reason == "" {
		t.Fatal(err, result)
	}
}
