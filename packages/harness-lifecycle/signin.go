package agentinstall

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	harnesscatalog "github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/cli-core/cliutil"
)

// Keep stdout and stderr under one limit. Exposing a buffer's ReadFrom would
// let os/exec bypass Write. A nonzero exit can hide the pipe's write error.
type statusOutput struct {
	data     []byte
	overflow bool
}

func (b *statusOutput) Write(p []byte) (int, error) {
	if b.overflow || len(p) > 4096-len(b.data) {
		b.overflow = true
		return 0, errors.New("native status output exceeded limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

// The three answers about a sign-in. Unknown is said, never guessed.
const (
	SignedIn      = "signed_in"
	SignedOut     = "signed_out"
	SignInUnknown = "unknown"
)

// SignIn finds a harness on this computer and asks its own declared local check
// whether somebody is signed in. It reaches no network of its own, spends
// nothing and never returns what the check printed. Found is false when the
// harness is not installed.
func SignIn(ctx context.Context, h harnesscatalog.Descriptor) (state string, found bool) {
	executable, err := cliutil.ResolveAgentBinary(h.Binary)
	if err != nil {
		return SignInUnknown, false
	}
	return inspectSignIn(ctx, executable, h.SignInProbe), true
}

func inspectSignIn(ctx context.Context, executable string, probe *harnesscatalog.SignInProbe) string {
	if probe == nil || executable == "" {
		return SignInUnknown
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, probe.Args...)
	// A helper can leave an inherited output pipe open after the check exits.
	cmd.WaitDelay = 250 * time.Millisecond
	var output statusOutput
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	if ctx.Err() != nil || output.overflow {
		return SignInUnknown
	}
	// A signed-out command commonly exits nonzero. Only its exact declared
	// status text can establish that state; an exit code alone cannot.
	var exitErr *exec.ExitError
	if err != nil && (!errors.As(err, &exitErr) || !exitErr.Exited()) {
		return SignInUnknown
	}
	return classifySignIn(string(output.data), err, probe)
}

func classifySignIn(output string, commandErr error, probe *harnesscatalog.SignInProbe) string {
	if probe == nil {
		return SignInUnknown
	}
	signedIn, signedOut := false, false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		for _, prefix := range probe.SignedInPrefixes {
			if strings.HasPrefix(line, prefix) {
				signedIn = true
			}
		}
		for _, text := range probe.SignedOutLines {
			if line == text {
				signedOut = true
			}
		}
	}
	if signedOut && !signedIn {
		return SignedOut
	}
	if signedIn && !signedOut && commandErr == nil {
		return SignedIn
	}
	return SignInUnknown
}
