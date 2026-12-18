package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
	"vrooli-bridge/agent/internal/cpverify"
	"vrooli-bridge/agent/internal/maclogin"
)

func TestMacLoginProof(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	v, _ := cpverify.NewVerifier(pub)
	var nonce [32]byte
	sig := ed25519.Sign(priv, nodestate.MacLoginProof("paired", nonce, nodestate.MacCheck))
	require.True(t, v.VerifyMacLogin("paired", nonce, sig, nodestate.MacCheck))
	require.False(t, v.VerifyMacLogin("paired", nonce, sig, nodestate.MacOpen))
	require.False(t, v.VerifyMacLogin("paired", nonce, sig, nodestate.MacReview))
	require.False(t, v.VerifyMacLogin("other", nonce, sig, nodestate.MacCheck))
	require.False(t, v.VerifyDesktopLink("paired", nonce, sig))
	nonce[0] = 1
	require.False(t, v.VerifyMacLogin("paired", nonce, sig, nodestate.MacCheck))
}

func startSignIn(t *testing.T, ctx context.Context, d *desktopTransport, sharing macSharing, open bool, state desktopowner.MacLoginState) net.Conn {
	t.Helper()
	client, link := net.Pipe()
	t.Cleanup(func() { client.Close() })
	client.SetDeadline(time.Now().Add(4 * time.Second))
	purpose := nodestate.MacCheck
	if open {
		purpose = nodestate.MacOpen
	}
	if sharing.account == nil {
		sharing.account = func(context.Context) maclogin.Account { return maclogin.Account{Name: "owner"} }
	}
	go d.macLogin(ctx, link, purpose, sharing)
	_, err := client.Write([]byte("\x05owner"))
	require.NoError(t, err)
	requireRead(t, client, string([]byte{byte(state)}))
	return client
}

func requireRead(t *testing.T, client net.Conn, want string) {
	t.Helper()
	got := make([]byte, len(want))
	_, err := io.ReadFull(client, got)
	require.NoError(t, err)
	require.Equal(t, want, string(got))
}

func TestMacLoginStatusIsNotADesktop(t *testing.T) {
	for _, c := range []struct {
		issue         desktopowner.MacSessionIssue
		enabled, open bool
		want          desktopowner.MacLoginState
	}{
		{desktopowner.MacConsoleMismatch, true, true, desktopowner.MacLoginUnavailable},
		{desktopowner.MacConsoleUnverified, true, true, desktopowner.MacLoginUnavailable},
		{desktopowner.MacConsoleInactive, false, true, desktopowner.MacSharingOff},
		{desktopowner.MacConsoleInactive, true, false, desktopowner.MacLoginReady},
		{"", true, false, desktopowner.MacLoginReady},
	} {
		s := macSharing{console: func() desktopowner.MacSessionIssue { return c.issue }, status: func(context.Context) (desktopowner.MacLoginState, desktopowner.MacSharingPolicy) {
			if c.enabled {
				return desktopowner.MacLoginReady, desktopowner.MacPolicyMember
			}
			return desktopowner.MacSharingOff, desktopowner.MacPolicyMember
		}, dial: func(context.Context) (net.Conn, error) {
			t.Error("unexpected screen contact")
			return nil, io.ErrClosedPipe
		}}
		client := startSignIn(t, t.Context(), &desktopTransport{}, s, c.open, c.want)
		if c.want == desktopowner.MacLoginReady && !c.open {
			requireRead(t, client, string([]byte{byte(desktopowner.MacPolicyMember)}))
		}
		_, err := client.Read(make([]byte, 1))
		require.ErrorIs(t, err, io.EOF)
	}
}

func TestMacLoginBlockedBeforeAuthentication(t *testing.T) {
	s := macSharing{
		console: func() desktopowner.MacSessionIssue { return desktopowner.MacConsoleInactive },
		status: func(context.Context) (desktopowner.MacLoginState, desktopowner.MacSharingPolicy) {
			return desktopowner.MacSharingRestricted, desktopowner.MacPolicyMember
		},
	}
	for _, open := range []bool{false, true} {
		client := startSignIn(t, t.Context(), &desktopTransport{}, s, open, desktopowner.MacSharingRestricted)
		_, err := client.Read(make([]byte, 1))
		require.ErrorIs(t, err, io.EOF)
	}
}

func TestMacLoginSession(t *testing.T) {
	for _, mode := range []string{"switch", "disconnect", "cancel", "no account authentication", "downgrade"} {
		t.Run(mode, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			d := &desktopTransport{}
			var switched atomic.Bool
			apple, server := net.Pipe()
			defer server.Close()
			server.SetDeadline(time.Now().Add(4 * time.Second))
			s := macSharing{
				console: func() desktopowner.MacSessionIssue {
					if switched.Load() {
						return desktopowner.MacConsoleMismatch
					}
					return desktopowner.MacConsoleInactive
				},
				status: func(context.Context) (desktopowner.MacLoginState, desktopowner.MacSharingPolicy) {
					return desktopowner.MacLoginReady, desktopowner.MacPolicyMember
				}, dial: func(context.Context) (net.Conn, error) { return apple, nil }}
			ready := desktopowner.MacLoginReady
			offers := "\x03\x01\x02\x1e"
			if mode == "no account authentication" {
				ready = desktopowner.MacLoginUnsupported
				offers = "\x02\x01\x02"
			}
			go func() {
				if exchange(server, appleVersion, viewerVersion) {
					io.WriteString(server, offers)
				}
			}()
			client := startSignIn(t, ctx, d, s, true, ready)
			if ready == desktopowner.MacLoginReady {
				startSignIn(t, ctx, d, s, true, desktopowner.MacLoginBusy)
				requireRead(t, client, appleVersion)
				require.True(t, exchange(client, viewerVersion, "\x01\x1e"))
				if mode == "downgrade" {
					_, err := client.Write([]byte{2})
					require.NoError(t, err)
				} else {
					_, err := client.Write([]byte{30})
					require.NoError(t, err)
					requireRead(t, server, "\x1e")
					challenge := "\x00\x02\x00\x02demo"
					server.Write([]byte(challenge))
					requireRead(t, client, challenge)
					server.Write([]byte("\x00\x00\x00\x00"))
					requireRead(t, client, "\x00\x00\x00\x00")
					server.Write([]byte("opaque"))
					requireRead(t, client, "opaque")
					client.Write([]byte("reply"))
					requireRead(t, server, "reply")
					switch mode {
					case "switch":
						switched.Store(true)
					case "disconnect":
						client.Close()
					case "cancel":
						stop()
					}
				}
			}
			_, err := server.Read(make([]byte, 1))
			require.ErrorIs(t, err, io.EOF)
		})
	}
}

func TestMacLoginAppleRejectionNeverLeaksServerText(t *testing.T) {
	// 128-byte public parameters, as sent by the Apple service.
	challenge := "\x00\x02\x00\x80" + string(make([]byte, 256))
	for _, status := range []string{"\x00\x00\x00\x01", "\x00\x00\x00\x02"} {
		var out bytes.Buffer
		relayAppleScreen(&out, bytes.NewBufferString(challenge+status+"\x00\x00\x00\x07private"))
		require.Equal(t, challenge+status+"\x00\x00\x00\x00", out.String())
	}
	for _, short := range []string{"", "\x00\x02\x00\x00", "\x00\x02\xff\xff", challenge[:len(challenge)-1]} {
		var out bytes.Buffer
		relayAppleScreen(&out, bytes.NewBufferString(short))
		require.Empty(t, out.Bytes())
	}
}

func TestMacLoginMembershipRequiresExplicitDirectoryAnswer(t *testing.T) {
	for _, tc := range []struct {
		output string
		state  desktopowner.MacLoginState
		policy desktopowner.MacSharingPolicy
	}{
		{"user is not a member of the group", desktopowner.MacSharingRestricted, desktopowner.MacPolicyUnknown},
		{"user is a member of the group\n", desktopowner.MacLoginReady, desktopowner.MacPolicyMember},
		{"user is a member of the group?", desktopowner.MacLoginReady, desktopowner.MacPolicyUnknown},
		{"", desktopowner.MacLoginReady, desktopowner.MacPolicyUnknown},
	} {
		state, policy := macMembership([]byte(tc.output))
		require.Equal(t, tc.state, state)
		require.Equal(t, tc.policy, policy)
	}
}

func TestMacLoginMatchBeforeAccess(t *testing.T) {
	mac := macSharing{console: func() desktopowner.MacSessionIssue { return "" }, account: func(context.Context) maclogin.Account { return maclogin.Account{Name: "other"} }}
	for _, open := range []bool{false, true} {
		startSignIn(t, t.Context(), &desktopTransport{}, mac, open, desktopowner.MacAccountMismatch)
	}
}

func TestMacLoginReviewOnly(t *testing.T) {
	mac := macSharing{console: func() desktopowner.MacSessionIssue { return "" }, account: func(context.Context) maclogin.Account { return maclogin.Account{Name: "owner"} },
		status: func(context.Context) (desktopowner.MacLoginState, desktopowner.MacSharingPolicy) {
			return desktopowner.MacLoginReady, desktopowner.MacPolicyMember
		},
		review: func(ctx context.Context, name string) desktopowner.MacRefusal {
			if name != "owner" {
				t.Error("unexpected identity")
			}
			return desktopowner.MacRefusalPaired
		},
	}
	client, link := net.Pipe()
	defer client.Close()
	client.SetDeadline(time.Now().Add(2 * time.Second))
	go (&desktopTransport{}).macLogin(t.Context(), link, nodestate.MacReview, mac)
	_, err := client.Write([]byte("\x05owner"))
	require.NoError(t, err)
	requireRead(t, client, string([]byte{byte(desktopowner.MacLoginReady), byte(desktopowner.MacPolicyMember), byte(desktopowner.MacRefusalPaired)}))
	rest, err := io.ReadAll(client)
	require.NoError(t, err)
	require.Empty(t, rest)
}

func TestMacLoginRefusalScope(t *testing.T) {
	for name, want := range map[string]desktopowner.MacRefusal{"": desktopowner.MacRefusalNoName, "<private>": desktopowner.MacRefusalPrivate, "other": desktopowner.MacRefusalOtherName, "owner": desktopowner.MacRefusalPaired} {
		event := `{"eventMessage":"Authentication: FAILED :: User Name: ` + name + ` :: Viewer Address: 127.0.0.1 :: Type: DH"}`
		require.Equal(t, want, lastAppleRefusal(bytes.NewBufferString(event), "owner"))
		for _, pair := range [][2]string{{"127.0.0.1", "192.0.2.2"}, {"FAILED", "SUCCEEDED"}, {"DH", "VNC"}} {
			require.Equal(t, desktopowner.MacRefusalNotFound, lastAppleRefusal(bytes.NewReader(bytes.ReplaceAll([]byte(event), []byte(pair[0]), []byte(pair[1]))), "owner"))
		}
	}
}

func TestMacLoginPolicyDenialPrecedesSharingAndDial(t *testing.T) {
	for _, state := range []desktopowner.MacLoginState{desktopowner.MacLoginLocked, desktopowner.MacLoginPolicyDenied, desktopowner.MacLoginChangeRequired} {
		mac := macSharing{console: func() desktopowner.MacSessionIssue { return desktopowner.MacConsoleInactive },
			account: func(context.Context) maclogin.Account { return maclogin.Account{Name: "owner", Restriction: state} }}
		for _, open := range []bool{false, true} {
			startSignIn(t, t.Context(), &desktopTransport{}, mac, open, state)
		}
	}
}
