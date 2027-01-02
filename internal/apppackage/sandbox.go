package apppackage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	guestInput   = `C:\VrooliPackage`
	guestProgram = "check.exe"
	guestReceipt = "input.json"
)

// Private guest phase statuses stay below 100 and disjoint from the fresh
// challenge range (0x4000-0x7fff). Only the exact fresh challenge confirms a
// successful probe; every other status is a failure.
const (
	guestExitIsolation        = 21
	guestExitReceipt          = 22
	guestExitCanary           = 23
	guestExitInput            = 24
	guestExitWritable         = 25
	guestExitWriteProbe       = 26
	guestExitTree             = 27
	guestExitProfileDirectory = 28
	guestExitLifetime         = 29
	guestExitStartup          = 30
	guestExitContainment      = 31
	guestExitEarlyExit        = 32
	guestExitTimeout          = 33
	guestExitHealthNegative   = 34
	guestExitHealthPrivate    = 35
	guestExitShutdownRequest  = 36
	guestExitShutdownExit     = 37
	guestExitShutdownDeadline = 38
	guestExitPostShutdown     = 39
	guestExitStage            = 40
	guestExitUnclassified     = 41
	guestExitProfileProof     = 42
)

func guestExitLabel(code int) (string, bool) {
	switch code {
	case guestExitIsolation:
		return "isolated guest identity check failed", true
	case guestExitReceipt:
		return "guest receipt or challenge check failed", true
	case guestExitCanary:
		return "unshared guest canary check failed", true
	case guestExitInput:
		return "guest input inventory check failed", true
	case guestExitWritable:
		return "guest input is writable", true
	case guestExitWriteProbe:
		return "guest input write probe failed", true
	case guestExitTree:
		return "staged tree verification failed", true
	case guestExitProfileDirectory:
		return "private trial directory creation or verification failed", true
	case guestExitLifetime:
		return "supervisor lifetime handle check failed", true
	case guestExitStartup:
		return "packaged API startup failed", true
	case guestExitContainment:
		return "packaged API containment failed", true
	case guestExitEarlyExit:
		return "packaged API exited before readiness", true
	case guestExitTimeout:
		return "guest probe timed out", true
	case guestExitHealthNegative:
		return "unauthenticated API denial check failed", true
	case guestExitHealthPrivate:
		return "authenticated private API health check failed", true
	case guestExitShutdownRequest:
		return "shutdown request failed", true
	case guestExitShutdownExit:
		return "orderly shutdown failed", true
	case guestExitShutdownDeadline:
		return "shutdown deadline exceeded", true
	case guestExitPostShutdown:
		return "packaged API continued after shutdown", true
	case guestExitStage:
		return "staged desktop entry verification failed", true
	case guestExitUnclassified:
		return "unclassified guest probe failure", true
	case guestExitProfileProof:
		return "private trial proof file publication failed", true
	default:
		return "", false
	}
}

// guestExitError carries only the fixed phase code and label across the guest
// boundary. The cause stays available to the guest side but never enters the
// returned error text.
type guestExitError struct {
	code  int
	cause error
}

func failGuest(code int, cause error) error {
	return &guestExitError{code: code, cause: cause}
}

func (e *guestExitError) Error() string {
	label, ok := guestExitLabel(e.code)
	if !ok {
		label = "unclassified guest probe failure"
	}
	return fmt.Sprintf("guest status %d: %s", e.code, label)
}

func (e *guestExitError) Unwrap() error { return e.cause }

// The only shared directory is a disposable read-only copy. No user profile,
// source tree, output directory, clipboard or network is shared with the app.
type sandboxConfiguration struct {
	XMLName              xml.Name `xml:"Configuration"`
	VGpu                 string
	Networking           string
	AudioInput           string
	VideoInput           string
	PrinterRedirection   string
	ClipboardRedirection string
	ProtectedClient      string
	Input                sandboxFolder `xml:"MappedFolders>MappedFolder"`
}

type sandboxFolder struct {
	HostFolder    string
	SandboxFolder string
	ReadOnly      bool
}

func sandboxPolicy(input string) (string, error) {
	// Recent Sandbox clients expand environment references in mapped paths.
	if input == "" || strings.ContainsAny(input, "%\x00\r\n") {
		return "", errors.New("invalid folder for a read-only sandbox mapping")
	}
	b, err := xml.Marshal(sandboxConfiguration{
		VGpu: "Disable", Networking: "Disable", AudioInput: "Disable", VideoInput: "Disable",
		PrinterRedirection: "Disable", ClipboardRedirection: "Disable", ProtectedClient: "Enable",
		Input: sandboxFolder{HostFolder: input, SandboxFolder: guestInput, ReadOnly: true},
	})
	return string(b), err
}

func sessionID() string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[0:4], id[4:6], id[6:8], id[8:10], id[10:16])
}

func opaqueDigest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// The process status belongs to wsb.exe. Only its --raw response reports the
// guest exit code. Neither status nor guest output is a substitute for the other.
type sandboxRun func(context.Context, ...string) (code int, out string, err error)

// Drain the process pipe even after the limit. Never accept a valid-looking
// prefix if a subsequent write would have taken the result over the bound.
type limitedBuffer struct {
	builder  strings.Builder
	limit    int
	overflow bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.overflow || len(p) > b.limit-b.builder.Len() {
		b.overflow = true
		return len(p), nil
	}
	return b.builder.Write(p)
}

// Accept the single integer field exactly once. An ordinary struct decoder
// would also accept repeated or case-folded fields and null as a zero value.
var sandboxExit = regexp.MustCompile(`^[ \t\r\n]*\{[ \t\r\n]*"ExitCode"[ \t\r\n]*:[ \t\r\n]*(0|[1-9][0-9]{0,9})[ \t\r\n]*\}[ \t\r\n]*$`)

func sandboxGuestStatus(raw string) (int, error) {
	if len(raw) <= 256 {
		if fields := sandboxExit.FindStringSubmatch(raw); fields != nil {
			if status, err := strconv.ParseUint(fields[1], 10, 31); err == nil {
				return int(status), nil
			}
		}
	}
	return -1, errors.New("Windows Sandbox did not report a valid guest exit code")
}

// The CLI can return a bare session ID or label it in a localized message.
// An identifier embedded in a longer value never names this session.
func confirmsSession(out, id string) bool {
	fields := strings.FieldsFunc(strings.ToLower(out), func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r == '-' || r == '_')
	})
	return slices.Contains(fields, id)
}

func runSandbox(ctx context.Context, run sandboxRun, id, configuration string, challenge int) (result error) {
	if challenge < 0x4000 || challenge > 0x7fff || id == "" || configuration == "" {
		return errors.New("invalid sandbox session")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Name the session ourselves, so even a cancelled or partially reported
	// start can be cleaned up without enumerating or touching other sessions.
	defer func() {
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if code, _, err := run(stop, "stop", "--id", id); code != 0 || err != nil {
			result = errors.Join(result, fmt.Errorf("could not confirm Windows Sandbox cleanup. Check session %s before trying again", id))
		}
	}()
	code, out, err := run(ctx, "start", "--id", id, "--config", configuration)
	if err != nil || code != 0 || !confirmsSession(out, id) {
		return errors.New("Windows Sandbox did not confirm the requested private session")
	}
	// Some clients hold the connection open for the life of the window.
	// Reap our own connector on every exit. Only a successful ExistingLogin
	// command proves that the guest is ready. Never fall back to System.
	connection, disconnect := context.WithCancel(ctx)
	connected := make(chan error, 1)
	go func() {
		defer close(connected)
		if code, _, err := run(connection, "connect", "--id", id); code != 0 || err != nil {
			if !errors.Is(err, context.Canceled) {
				connected <- errors.New("Windows Sandbox could not open the trial desktop")
			}
		}
	}()
	defer func() {
		disconnect()
		result = errors.Join(result, <-connected)
	}()
	execGuest := func(ctx context.Context, cmd string) (int, error) {
		rc, raw, err := run(ctx, "exec", "--id", id, "--command", cmd, "--run-as", "ExistingLogin", "--working-directory", guestInput, "--raw")
		if err != nil || rc != 0 {
			return -1, errors.New("Windows Sandbox could not execute the guest command")
		}
		return sandboxGuestStatus(raw)
	}
	ready, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for {
		select {
		case err := <-connected:
			if err != nil {
				return err
			}
		default:
		}
		if code, err := execGuest(ready, `C:\Windows\System32\whoami.exe`); err == nil && code == 0 {
			break
		}
		select {
		case <-ready.Done():
			return errors.New("an interactive Sandbox user session was unavailable")
		case <-time.After(time.Second):
		}
	}
	code, err = execGuest(ctx, guestInput+`\`+guestProgram)
	if err != nil {
		return err
	}
	if code != challenge {
		label, known := guestExitLabel(code)
		if !known {
			label = "unrecognized guest probe status"
		}
		return fmt.Errorf("Windows Sandbox did not confirm isolated startup and shutdown: %s (probe status %d)", label, code)
	}
	return ctx.Err()
}
