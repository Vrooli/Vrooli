package ssh

import (
	"bytes"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/nodestate"
	gossh "golang.org/x/crypto/ssh"
)

func TestPairedAgentPinsExistingKeyAndCannotEnroll(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(dir)
	host, client := newHostPub(t), newHostPub(t)
	require.NoError(t, os.WriteFile(svc.KnownHostsPath(), append([]byte("mac.local "), gossh.MarshalAuthorizedKey(host)...), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "paired.pub"), gossh.MarshalAuthorizedKey(client), 0600))
	p := DesktopPeer{Host: "mac.local", Port: 22, User: "owner", ClientKeyRef: "ssh-key://paired", HostFingerprint: gossh.FingerprintSHA256(host), ClientFingerprint: gossh.FingerprintSHA256(client)}
	args, err := svc.desktopArgs(p)
	require.NoError(t, err)
	for _, opt := range []string{"StrictHostKeyChecking=yes", "BatchMode=yes", "IdentityAgent=none", "IdentitiesOnly=yes", "ClearAllForwardings=yes", "UpdateHostKeys=no", "GlobalKnownHostsFile=/dev/null", "UserKnownHostsFile=" + svc.KnownHostsPath()} {
		require.Contains(t, args, opt)
	}
	require.NotContains(t, strings.Join(args, " "), "accept-new")
	for _, change := range []func(*DesktopPeer){
		func(p *DesktopPeer) { p.User = "root" },
		func(p *DesktopPeer) { p.HostFingerprint = "different" },
		func(p *DesktopPeer) { p.ClientFingerprint = "different" },
		func(p *DesktopPeer) { p.ClientKeyRef = "ssh-key://../other" },
	} {
		bad := p
		change(&bad)
		_, err := svc.desktopArgs(bad)
		require.Error(t, err)
	}
}

// Exercise the actual fixed staging command against harmless bytes in a
// local subprocess. No SSH process or connection is opened in this test.
func TestPairedAgentOnlyExecutesACompleteMatchingBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Mac staging command requires /bin/sh")
	}
	payload := []byte("#!/bin/sh\n[ \"$#\" = 1 ] && [ \"$1\" = update-paired-agent ] || exit 1\nprintf '%s' \"$0\"\n")
	cmd, err := stageAgentCommand(len(payload), sha256.Sum256(payload))
	require.NoError(t, err)
	for _, size := range []int{-1, 0, nodestate.MaxAgentBuildBytes + 1} {
		_, err := stageAgentCommand(size, [32]byte{})
		require.Error(t, err)
	}
	for _, data := range [][]byte{payload, payload[:len(payload)-1], bytes.ReplaceAll(payload, []byte("printf"), []byte("foobar"))} {
		c := exec.CommandContext(t.Context(), "/bin/sh", "-c", cmd)
		c.Stdin = bytes.NewReader(data)
		out, err := c.Output()
		if bytes.Equal(payload, data) {
			require.NoError(t, err)
			require.True(t, strings.HasPrefix(string(out), "/tmp/vrooli-bridge-update."))
			_, err = os.Stat(string(out))
			require.ErrorIs(t, err, os.ErrNotExist)
		} else {
			require.Error(t, err)
			require.Empty(t, out)
		}
	}
}
