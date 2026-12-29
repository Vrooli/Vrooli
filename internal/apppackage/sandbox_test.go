package apppackage

import (
	"context"
	"encoding/xml"
	"errors"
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

func TestWindowsSandboxNeedsFreshProbeTargetAndCleanup(t *testing.T) {
	for _, failure := range []string{"", "start", "wrong-id", "longer-id", "connect", "launcher-only", "wrong-probe", "cancelled", "cleanup"} {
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
					if !slices.Contains(args, "ExistingLogin") {
						t.Fatal(args)
					}
					if slices.Contains(args, `C:\Windows\System32\whoami.exe`) {
						return 0, "", nil
					}
					if !slices.Contains(args, guestInput+`\`+guestProgram) {
						t.Fatal(args)
					}
					probes++
					switch failure {
					case "launcher-only":
						return 0, "", nil
					case "wrong-probe":
						return challenge + 1, "", nil
					case "cancelled":
						cancel()
					}
					return challenge, "", nil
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
				return 0x5001, "", nil
			}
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
