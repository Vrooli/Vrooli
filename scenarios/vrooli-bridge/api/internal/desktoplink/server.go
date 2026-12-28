package desktoplink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"vrooli-bridge/internal/onboard/ssh"
)

// returnListener accepts what a server's agent sends to its own loopback.
type returnListener interface {
	net.Listener
	Origin() string
}

// A port still held by a connection that was just lost is freed by the server
// within this.
const returnTakenWait = 2 * time.Minute

// Keep holds the way back from a paired server open for as long as its
// enrollment and trust stand.
func (m *Manager) Keep(ctx context.Context, machineID, correlationID string) error {
	return m.keepPaired(ctx, machineID, correlationID, viaSSH)
}

// Carry opens the way back for one onboarding, before there is a pairing to
// keep it for, and reopens it if the line drops. The returned release ends it.
func (m *Manager) Carry(ctx context.Context, machineID string, p ssh.DesktopPeer) (func(), error) {
	m.mu.Lock()
	handler := m.handler
	old, had := m.running[machineID]
	if handler == nil {
		m.mu.Unlock()
		return nil, errors.New("this Bridge is not ready to take connections")
	}
	if had && old.via == viaSSH && m.online(old.NodeID) {
		m.mu.Unlock()
		return func() {}, nil // the kept link is up and serves the onboarding too
	}
	if had {
		old.stop()
		delete(m.running, machineID)
	}
	m.mu.Unlock()
	restore := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, running := m.running[machineID]; had && !running && m.handler != nil {
			m.start(old.binding)
		}
	}
	first, err := m.listenWhenFree(ctx, p)
	if err != nil {
		restore()
		return nil, err
	}
	hold, cancel := context.WithCancel(context.Background())
	m.wg.Go(func() {
		l := first
		for {
			if err := serveServer(hold, l, handler); err != nil && hold.Err() == nil {
				m.logger.Printf("way back from %s is down: %v", machineID, err)
			}
			for {
				if hold.Err() != nil {
					return
				}
				if l, err = m.listenWhenFree(hold, p); err == nil {
					break
				}
				select {
				case <-hold.Done():
					return
				case <-time.After(5 * time.Second):
				}
			}
			m.logger.Printf("way back from %s is open again", machineID)
		}
	})
	var once sync.Once
	return func() { once.Do(func() { cancel(); restore() }) }, nil
}

func (m *Manager) listenWhenFree(ctx context.Context, p ssh.DesktopPeer) (returnListener, error) {
	deadline := time.Now().Add(returnTakenWait)
	for {
		l, err := m.listen(ctx, p)
		if err == nil || !errors.Is(err, ssh.ErrReturnPortTaken) || time.Now().After(deadline) {
			return l, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// serveServer answers what arrives from a server until the way back is gone.
// The requests pass the same authentication as any other that reaches Bridge.
func serveServer(ctx context.Context, l returnListener, next http.Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler:           fromServer(l.Origin(), next),
	}
	// Closing the server ends the long-held streams too, so the node shows
	// offline as soon as its way back is gone.
	defer s.Close()
	stop := context.AfterFunc(ctx, func() { _ = s.Close(); _ = l.Close() })
	defer stop()
	defer l.Close()
	err := s.Serve(l)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, io.EOF) && ctx.Err() != nil {
		return nil
	}
	return err
}

// fromServer says where a request really comes from. Over SSH it would arrive
// looking like one made on this computer, which it is not.
func fromServer(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The test-pool switch of a development build is for this computer only.
		if strings.Contains(r.URL.Path, ".RoutingService/") {
			http.NotFound(w, r)
			return
		}
		r.RemoteAddr = net.JoinHostPort(origin, "0")
		r.Header.Set("Forwarded", fmt.Sprintf("for=%q", origin))
		next.ServeHTTP(w, r)
	})
}
