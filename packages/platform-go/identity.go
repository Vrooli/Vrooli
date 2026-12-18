package platform

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
)

const maxIdentityCommandOutputBytes = 1 << 20

var errIdentityCommandOutputLimit = errors.New("platform: identity command stdout exceeds 1 MiB capture limit")

// ErrSessionExecutionUnsupported means the target platform has no supported
// way to enter the invoking user's interactive session. Callers must surface
// the typed limitation instead of silently running under the wrong identity.
var ErrSessionExecutionUnsupported = errors.New("platform: invoking-user session execution is unsupported")

// IdentityCommandOptions carries process streams without exposing secrets in
// argv or environment variables. Input is connected directly to stdin.
type IdentityCommandOptions struct {
	// Dir is the working directory for the command. It is especially important
	// for project-scoped control-plane commands launched after dropping from
	// sudo to the invoking operator.
	Dir    string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Env carries explicit KEY=VALUE overrides for the invoked command. They
	// ride the command environment (or the invoking-user env prefix under sudo),
	// never argv secrets; callers use this instead of shelling out to `env`.
	Env []string
}

// RunAsInvokingUserInSession runs name and args as the operator who invoked
// the elevated process, inside that operator's native login/session context.
// On Windows, UAC elevation preserves the invoking user, so the command runs
// directly. It is the single seam for credential-store and keyring operations.
func RunAsInvokingUserInSession(ctx context.Context, name string, args []string, options IdentityCommandOptions) error {
	return runAsInvokingUserInSession(ctx, name, args, options)
}

// RunAsInvokingUserInSessionWithInput is the secret-safe variant. The input is
// never copied into argv, environment, or a temporary file.
func RunAsInvokingUserInSessionWithInput(ctx context.Context, name string, args []string, input []byte, options IdentityCommandOptions) error {
	return runAsInvokingUserInSessionWithInput(ctx, name, args, input, options)
}

// RunAsInvokingUserInSessionOutput captures up to 1 MiB of stdout for
// session-aware probes. It returns an error if the command writes more, rather
// than returning a truncated value.
func RunAsInvokingUserInSessionOutput(ctx context.Context, name string, args []string, options IdentityCommandOptions) ([]byte, error) {
	output := identityCommandOutput{limit: maxIdentityCommandOutputBytes}
	options.Stdout = &output
	if err := RunAsInvokingUserInSession(ctx, name, args, options); err != nil {
		return nil, err
	}
	if output.truncated {
		return nil, errIdentityCommandOutputLimit
	}
	return output.Bytes(), nil
}

type identityCommandOutput struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (o *identityCommandOutput) Write(p []byte) (int, error) {
	remaining := o.limit - o.buffer.Len()
	keep := len(p)
	if keep > remaining {
		keep = remaining
		o.truncated = true
	}
	if keep > 0 {
		if _, err := o.buffer.Write(p[:keep]); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (o *identityCommandOutput) Bytes() []byte {
	return o.buffer.Bytes()
}

func executeIdentityCommand(ctx context.Context, name string, args []string, input []byte, options IdentityCommandOptions) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = options.Dir
	if len(options.Env) > 0 {
		cmd.Env = mergeIdentityEnv(os.Environ(), options.Env)
	}
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	} else {
		cmd.Stdin = options.Stdin
	}
	cmd.Stdout = options.Stdout
	cmd.Stderr = options.Stderr
	return cmd.Run()
}

func mergeIdentityEnv(base, overrides []string) []string {
	out := append([]string(nil), base...)
	for _, entry := range overrides {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" {
			continue
		}
		prefix := key + "="
		filtered := out[:0]
		for _, existing := range out {
			if !strings.HasPrefix(existing, prefix) {
				filtered = append(filtered, existing)
			}
		}
		out = append(filtered, entry)
	}
	return out
}
