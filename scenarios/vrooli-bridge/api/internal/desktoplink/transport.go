// Package desktoplink carries the existing authenticated node channel over
// an enrolled desktop's SSH connection. It exposes no shell or forwarding API.
package desktoplink

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/vrooli/platform-go/nodestate"
	grants "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
	pairing "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	presence "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence/presence_v1connect"
	"vrooli-bridge/internal/nodeauth"
)

type signer interface{ Sign([]byte) []byte }

func prove(c net.Conn, node string, key signer) error {
	return authenticateLink(c, key, func(nonce [32]byte) []byte { return nodestate.DesktopLinkProof(node, nonce) })
}

func authenticateLink(c net.Conn, key signer, proof func([32]byte) []byte) error {
	if err := c.SetDeadline(time.Now().Add(18 * time.Second)); err != nil {
		return err
	}
	var challenge [32]byte
	if _, err := io.ReadFull(c, challenge[:]); err != nil {
		return errors.New("no desktop link offered by the paired Bridge application")
	}
	if _, err := c.Write(key.Sign(proof(challenge))); err != nil {
		return err
	}
	return c.SetDeadline(time.Time{})
}

// Narrow the transport before routing through the normal authentication and
// signature verifiers. Never let a linked peer become a localhost operator.
func admitted(r *http.Request, node string) bool {
	if node == "" || r.Header.Get(nodeauth.HeaderNode) != node || r.URL.RawPath != "" {
		return false
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/channel/events" {
		proof, err := nodeauth.ParseToken(r.URL.Query().Get("token"))
		return err == nil && proof.NodeID == node
	}
	if r.Method != http.MethodPost || r.URL.RawQuery != "" {
		return false
	}
	switch r.URL.Path {
	case pairing.PairingServiceRegisterEncryptionKeyProcedure, grants.CredentialGrantServiceSyncNodeGrantsProcedure,
		presence.PresenceServiceReportHeartbeatProcedure, presence.PresenceServiceReportSessionFrameProcedure,
		presence.PresenceServiceReportCompanionResponseProcedure, presence.PresenceServiceReadServiceBinaryProcedure, presence.PresenceServiceReportInteractiveSignalResponseProcedure,
		presence.PresenceServiceReportRelayResponseProcedure, presence.PresenceServiceReportDeliveryAckProcedure,
		presence.PresenceServiceReportScenarioResponseProcedure, presence.PresenceServiceReportClosureShipmentReceiptProcedure,
		presence.PresenceServiceReportArtifactReceiptProcedure, presence.PresenceServiceReportCredentialReceiptProcedure:
		return true
	}
	return false
}

// Serve exactly one already-encrypted connection and end with it. HTTP/2
// multiplexes the event stream, heartbeats, controls and video receipts.
func serve(ctx context.Context, c net.Conn, node string, next http.Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	s := &http.Server{Protocols: &p, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 45 * time.Second,
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateClosed {
				cancel()
			}
		},
		BaseContext: func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !admitted(r, node) {
				http.Error(w, "not a desktop link operation", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		}),
	}
	defer s.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	err := s.Serve(&oneConnection{ctx: ctx, c: c})
	if errors.Is(err, net.ErrClosed) {
		return nil
	}
	return err
}

type oneConnection struct {
	ctx      context.Context
	c        net.Conn
	accepted bool
}

func (l *oneConnection) Accept() (net.Conn, error) {
	if !l.accepted {
		l.accepted = true
		return l.c, nil
	}
	<-l.ctx.Done()
	return nil, net.ErrClosed
}
func (l *oneConnection) Close() error   { return l.c.Close() }
func (l *oneConnection) Addr() net.Addr { return l.c.LocalAddr() }
