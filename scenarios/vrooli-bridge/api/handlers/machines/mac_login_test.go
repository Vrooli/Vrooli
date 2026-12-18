package machines

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/platform-go/desktopowner"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/desktoplink"
)

type authorizedMac struct{}

func (authorizedMac) PrepareLogin(_ context.Context, node, owner string, intent desktoplink.LoginIntent) (desktopowner.MacLoginState, desktoplink.LoginPermit) {
	if owner != "owner" || node != "node" {
		return desktopowner.MacLoginUnavailable, desktoplink.LoginPermit{}
	}
	if intent == desktoplink.ReserveLogin {
		return desktopowner.MacLoginReady, desktoplink.LoginPermit{Ticket: "onetime", Account: "paireduser"}
	}
	return desktopowner.MacLoginReady, desktoplink.LoginPermit{}
}
func (authorizedMac) OpenLogin(ctx context.Context, owner, ticket string, open func(context.Context, string, net.Conn)) desktopowner.MacLoginState {
	if owner != "owner" || ticket != "onetime" {
		return desktopowner.MacLoginUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	link, mac := net.Pipe()
	defer link.Close()
	go func() {
		defer mac.Close()
		io.WriteString(mac, "RFB 003.889\n")
		b := make([]byte, 12)
		if _, err := io.ReadFull(mac, b); err == nil && string(b) == "RFB 003.008\n" {
			mac.Write([]byte{1, 30})
		}
	}()
	open(ctx, "machine", link)
	return desktopowner.MacLoginReady
}

func TestMacLoginOwner(t *testing.T) {
	h := macLoginHandler{authorizedMac{}, &fakeAuditAppender{}}
	for _, tc := range []struct {
		kind   identity.ActorKind
		body   string
		code   int
		ticket bool
	}{
		{identity.ActorService, `{"nodeId":"node"}`, 403, false},
		{identity.ActorAgent, `{"nodeId":"node","confirmed":true}`, 403, false},
		{identity.ActorHuman, `{"nodeId":"node","host":"untrusted"}`, 400, false},
		{identity.ActorHuman, `{"nodeId":"node","password":"test"}`, 400, false},
		{identity.ActorHuman, `{"nodeId":"node","ticket":"onetime"}`, 400, false},
		{identity.ActorAgent, `{"nodeId":"node","inspectFailure":true}`, 403, false},
		{identity.ActorHuman, `{"nodeId":"node","inspectFailure":true,"confirmed":true}`, 400, false},
		{identity.ActorHuman, `{"nodeId":"node","inspectFailure":true}`, 200, false},
		{identity.ActorHuman, `{"nodeId":"node"}`, 200, false},
		{identity.ActorHuman, `{"nodeId":"node","confirmed":true}`, 200, true},
	} {
		r := httptest.NewRequest("POST", desktopowner.MacLoginPath, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{Kind: tc.kind, OwnerID: "owner"})))
		require.Equal(t, tc.code, w.Code)
		require.Equal(t, tc.ticket, strings.Contains(w.Body.String(), "onetime"))
		require.Equal(t, tc.ticket, strings.Contains(w.Body.String(), "paireduser"))
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
}
func TestMacLoginAuthorizedUpgrade(t *testing.T) {
	audit := &fakeAuditAppender{}
	h := macLoginHandler{authorizedMac{}, audit}
	complete := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(complete)
		h.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{Kind: identity.ActorHuman, OwnerID: "owner"})))
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "POST", server.URL+desktopowner.MacLoginPath, strings.NewReader(`{"ticket":"onetime"}`))
	require.NoError(t, err)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Upgrade", desktopowner.MacLoginProtocol)
	r.Header.Set("Connection", "Upgrade")
	res, err := server.Client().Do(r)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, 101, res.StatusCode)
	link := res.Body.(io.ReadWriteCloser)
	greeting := make([]byte, 12)
	_, err = io.ReadFull(link, greeting)
	require.NoError(t, err)
	require.Equal(t, "RFB 003.889\n", string(greeting))
	_, err = io.WriteString(link, "RFB 003.008\n")
	require.NoError(t, err)
	_, err = io.ReadFull(link, greeting[:2])
	require.NoError(t, err)
	require.Equal(t, []byte{1, 30}, greeting[:2])
	select {
	case <-complete:
	case <-ctx.Done():
		t.Fatal("temp session did not close")
	}
	require.Len(t, audit.events, 2)
	require.Equal(t, "mac-login-open", audit.events[0].Action)
	require.Equal(t, "mac-login-close", audit.events[1].Action)
	for _, e := range audit.events {
		require.Equal(t, "owner", e.Actor)
		require.Equal(t, "machine", e.MachineID)
		require.Empty(t, e.Detail)
	}
}
