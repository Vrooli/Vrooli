package desktoplink

import (
	"context"
	"crypto/ed25519"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/internal/onboard/ssh"
)

type signInPeer struct {
	*updateSSH
	opened atomic.Int32
	state  desktopowner.MacLoginState
	policy desktopowner.MacSharingPolicy
}

func (s *signInPeer) DesktopLink(_ context.Context, _ ssh.DesktopPeer) (net.Conn, error) {
	link, mac := net.Pipe()
	go func() {
		defer mac.Close()
		mac.SetDeadline(time.Now().Add(4 * time.Second))
		var nonce [32]byte
		if _, err := mac.Write(nonce[:]); err != nil {
			return
		}
		sig := make([]byte, ed25519.SignatureSize)
		if _, err := io.ReadFull(mac, sig); err != nil {
			return
		}
		valid := func(purpose nodestate.MacLoginPurpose) bool {
			return ed25519.Verify(s.private.Public().(ed25519.PublicKey), nodestate.MacLoginProof("node", nonce, purpose), sig)
		}
		open := valid(nodestate.MacOpen)
		review := valid(nodestate.MacReview)
		if !open && !review && !valid(nodestate.MacCheck) {
			return
		}
		var account [6]byte
		if _, err := io.ReadFull(mac, account[:]); err != nil || string(account[:]) != "\x05owner" {
			return
		}
		if open {
			s.opened.Add(1)
		}
		if !open && s.state == desktopowner.MacLoginReady {
			if review {
				mac.Write([]byte{byte(s.state), byte(s.policy), byte(desktopowner.MacRefusalPaired)})
				return
			}
			mac.Write([]byte{byte(s.state), byte(s.policy)})
			return
		}
		if _, err := mac.Write([]byte{byte(s.state)}); err != nil || !open {
			return
		}
		mac.Write([]byte("hello"))
		io.Copy(io.Discard, mac)
	}()
	return link, nil
}

func TestMacLoginOneUseAndRevoke(t *testing.T) {
	m, e, _, _, key := updateFixture(t)
	p := &signInPeer{updateSSH: key, state: desktopowner.MacLoginReady}
	m.keys = p
	ctx := t.Context()
	state, pass := m.PrepareLogin(ctx, "node", "owner", CheckLogin)
	require.Equal(t, desktopowner.MacLoginReady, state)
	require.Empty(t, pass)
	state, pass = m.PrepareLogin(ctx, "node", "owner", ReserveLogin)
	require.NotEmpty(t, pass.Ticket)
	require.Equal(t, "owner", pass.Account)
	require.Equal(t, desktopowner.MacLoginReady, state)
	require.Zero(t, p.opened.Load())
	denied := func(context.Context, string, net.Conn) { t.Fatal("unexpected viewer") }
	require.Equal(t, desktopowner.MacLoginUnavailable, m.OpenLogin(ctx, "other", pass.Ticket, denied))
	result := m.OpenLogin(ctx, "owner", pass.Ticket, func(ctx context.Context, machine string, c net.Conn) {
		require.Equal(t, e.MachineID, machine)
		data := make([]byte, 5)
		_, err := io.ReadFull(c, data)
		require.NoError(t, err)
		require.Equal(t, "hello", string(data))
		_, err = m.UpdatePairedAgent(ctx, e, true)
		require.Error(t, err)
		status, another := m.PrepareLogin(ctx, "node", "owner", ReserveLogin)
		require.Equal(t, desktopowner.MacLoginBusy, status)
		require.Empty(t, another)
		m.RevokeLogin("node")
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
			t.Fatal("revocation did not close the viewer")
		}
	})
	require.Equal(t, desktopowner.MacLoginReady, result)
	require.Equal(t, desktopowner.MacLoginUnavailable, m.OpenLogin(ctx, "owner", pass.Ticket, denied))
	require.Equal(t, int32(1), p.opened.Load())
}

func TestMacLoginNeverRebinds(t *testing.T) {
	for _, mode := range []string{"expired", "revoked", "replaced", "changed host", "disabled", "disconnected", "unlinked"} {
		t.Run(mode, func(t *testing.T) {
			m, e, svc, _, key := updateFixture(t)
			p := &signInPeer{updateSSH: key, state: desktopowner.MacLoginReady}
			m.keys = p
			if mode == "disabled" {
				p.state = desktopowner.MacSharingOff
			}
			if mode == "unlinked" {
				delete(m.running, e.MachineID)
			}
			ctx := t.Context()
			state, pass := m.PrepareLogin(ctx, "node", "owner", ReserveLogin)
			if mode == "unlinked" || mode == "disabled" {
				require.Empty(t, pass)
				require.NotEqual(t, desktopowner.MacLoginReady, state)
				return
			}
			require.NotEmpty(t, pass.Ticket)
			require.Equal(t, "owner", pass.Account)
			switch mode {
			case "expired":
				m.logins["node"].expires = time.Now().Add(-time.Second)
			case "revoked":
				m.RevokeLogin("node")
			case "replaced":
				m.running[e.MachineID].stop()
			case "changed host":
				svc.trust.HostKeyFingerprint = "other"
			case "disconnected":
				m.online = func(string) bool { return false }
			}
			result := m.OpenLogin(ctx, "owner", pass.Ticket, func(context.Context, string, net.Conn) { t.Error("admitted obsolete grant") })
			require.NotEqual(t, desktopowner.MacLoginReady, result)
			require.Zero(t, p.opened.Load())
		})
	}
}

func TestMacLoginPolicyNeverDisclosesIdentityOnCheck(t *testing.T) {
	m, _, _, _, key := updateFixture(t)
	p := &signInPeer{updateSSH: key, state: desktopowner.MacLoginReady, policy: desktopowner.MacPolicyMember}
	m.keys = p
	state, pass := m.PrepareLogin(t.Context(), "node", "owner", CheckLogin)
	require.Equal(t, desktopowner.MacLoginReady, state)
	require.Equal(t, LoginPermit{Policy: desktopowner.MacPolicyMember}, pass)
	require.Zero(t, p.opened.Load())
}

func TestMacLoginRefreshOnlyReplacesThisOwnersPendingTicket(t *testing.T) {
	m, _, _, _, key := updateFixture(t)
	p := &signInPeer{updateSSH: key, state: desktopowner.MacLoginReady}
	m.keys = p
	ctx := t.Context()
	state, initial := m.PrepareLogin(ctx, "node", "owner", ReserveLogin)
	require.Equal(t, desktopowner.MacLoginReady, state)
	state, other := m.PrepareLogin(ctx, "node", "other", ReserveLogin)
	require.Equal(t, desktopowner.MacLoginBusy, state)
	require.Empty(t, other)
	state, renewed := m.PrepareLogin(ctx, "node", "owner", ReserveLogin)
	require.Equal(t, desktopowner.MacLoginReady, state)
	require.NotEqual(t, initial.Ticket, renewed.Ticket)
	require.Equal(t, desktopowner.MacLoginUnavailable, m.OpenLogin(ctx, "owner", initial.Ticket, func(context.Context, string, net.Conn) {
		t.Fatal("replaced ticket opened a screen")
	}))
	require.Zero(t, p.opened.Load())
}

func TestMacLoginRefusalReadOnly(t *testing.T) {
	m, _, _, _, key := updateFixture(t)
	p := &signInPeer{updateSSH: key, state: desktopowner.MacLoginReady, policy: desktopowner.MacPolicyMember}
	m.keys = p
	state, permit := m.PrepareLogin(t.Context(), "node", "owner", ReviewLogin)
	require.Equal(t, desktopowner.MacLoginReady, state)
	require.Equal(t, LoginPermit{Policy: desktopowner.MacPolicyMember, Refusal: desktopowner.MacRefusalPaired}, permit)
	require.Empty(t, m.logins)
	require.Zero(t, p.opened.Load())
}
