package ssh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	sshcore "github.com/vrooli/ssh-core"
)

// DesktopPeer resolves only a previously enrolled SSH account. No discovery,
// key installation, password prompts or changes to known_hosts are allowed.
type DesktopPeer struct {
	Host, User, ClientKeyRef, ClientFingerprint, HostFingerprint string
	Port                                                         int
}

func (s *Service) desktopArgs(p DesktopPeer) ([]string, error) {
	key, ok := strings.CutPrefix(p.ClientKeyRef, "ssh-key://")
	if !ok || ValidateKeyFilename(key) != nil || key == "" || p.User == "" || p.User == "root" || p.Host == "" || strings.HasPrefix(p.Host, "-") || strings.ContainsAny(p.Host+p.User, "@\r\n\t \x00") || p.Port < 1 || p.Port > 65535 {
		return nil, errors.New("a verified desktop user, host and Bridge key are required")
	}
	cfg := NewConfig(p.Host, p.Port, p.User, filepath.Join(s.StateDir(), key), s.KnownHostsPath())
	if p.HostFingerprint == "" || sshcore.HostFingerprint(cfg.KnownHostsFile, p.Host, p.Port) != p.HostFingerprint {
		return nil, errors.New("paired host key no longer matches")
	}
	if _, fp, err := s.ReadPublicKey(cfg.KeyPath); err != nil || fp == "" || fp != p.ClientFingerprint {
		return nil, errors.New("paired client key no longer matches")
	}
	opts := DefaultRunOptions()
	opts.ControlMaster = false
	opts.StrictHostKey = false // Supply the stricter verified-only policy below, never accept-new.
	opts.IdentitiesOnly = true
	opts.ServerAliveCountMax = 3
	args := []string{"-F", "/dev/null", "-T", "-o", "StrictHostKeyChecking=yes", "-o", "UpdateHostKeys=no", "-o", "ClearAllForwardings=yes", "-o", "IdentityAgent=none"}
	args = append(args, buildSSHArgs(cfg, opts)...)
	return append(args, "-l", cfg.User, "--", cfg.Host), nil
}

// DesktopLink owns one foreground command. The remote executable can only
// attach to the paired user's already running desktop-enabled Bridge service.
func (s *Service) DesktopLink(ctx context.Context, p DesktopPeer) (net.Conn, error) {
	args, err := s.desktopArgs(p)
	if err != nil {
		return nil, err
	}
	return desktopStream(ctx, append(args, `exec "$HOME/Applications/`+nodestate.BridgeAppName+`/`+nodestate.BridgeAppExecutable+`" desktop-link`))
}

// StagePairedAgent accepts only the length and digest of the controller build.
// The staged updater has no caller arguments. It independently verifies this
// build against a challenge signed by the pinned controller before activation.
func (s *Service) StagePairedAgent(ctx context.Context, p DesktopPeer, size int, digest [32]byte) (net.Conn, error) {
	args, err := s.desktopArgs(p)
	if err != nil {
		return nil, err
	}
	command, err := stageAgentCommand(size, digest)
	if err != nil {
		return nil, err
	}
	return desktopStream(ctx, append(args, command))
}

func stageAgentCommand(size int, digest [32]byte) (string, error) {
	if size <= 0 || size > nodestate.MaxAgentBuildBytes {
		return "", errors.New("invalid Bridge agent build size")
	}
	// Only two fixed-format numeric values enter this command. Wait for the
	// exact bytes before executing. A cancelled upload cannot replace the app.
	return fmt.Sprintf(`exec /bin/sh -c '
set -eu
umask 077
p=$(/usr/bin/mktemp /tmp/vrooli-bridge-update.XXXXXXXX)
trap "/bin/rm -f $p" EXIT
/usr/bin/head -c %d > "$p"
sum=$(/usr/bin/shasum -a 256 < "$p")
[ "${sum%%%% *}" = "%x" ]
/bin/chmod 700 "$p"
"$p" update-paired-agent
'`, size, digest), nil
}

func desktopStream(ctx context.Context, args []string) (net.Conn, error) {
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.WaitDelay = 3 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	cp, remote := net.Pipe()
	go func() {
		defer in.Close()
		_, _ = io.Copy(in, remote)
	}()
	go func() {
		_, _ = io.Copy(remote, out)
		remote.Close()
		_ = cmd.Wait()
	}()
	return cp, nil
}
