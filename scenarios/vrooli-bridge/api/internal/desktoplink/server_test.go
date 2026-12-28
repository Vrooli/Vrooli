package desktoplink

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	apiDB "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/scheduletest"

	db "github.com/vrooli/api-core/databasetest"

	"vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/onboard/ssh"
	"vrooli-bridge/internal/registry"
)

// liveMachine is a machine record that a test can change while links run.
type liveMachine struct {
	machines.Service
	mu      sync.Mutex
	machine machines.Machine
	trust   machines.TrustRecord
}

func (m *liveMachine) Get(context.Context, string) (machines.Machine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.machine, nil
}

func (m *liveMachine) GetTrust(context.Context, string) (machines.TrustRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.trust, nil
}

func (m *liveMachine) remove() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.machine.Lifecycle = machines.LifecycleRemoved
}

// server stands in for the port on a server's loopback.
type server struct {
	net.Listener
}

func (server) Origin() string { return "203.0.113.7" }

type servers struct{ opened chan server }

func (s servers) listen(context.Context, ssh.DesktopPeer) (returnListener, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s.opened <- server{l}
	return server{l}, nil
}

func (s servers) next(t *testing.T) server {
	t.Helper()
	select {
	case l := <-s.opened:
		return l
	case <-time.After(15 * time.Second):
		t.Fatal("the way back was not opened")
		return server{}
	}
}

func (s servers) none(t *testing.T) {
	t.Helper()
	select {
	case <-s.opened:
		t.Fatal("the way back was opened again")
	case <-time.After(3 * time.Second):
	}
}

var seen = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	if authn.FromThisComputer(r) {
		_, _ = io.WriteString(w, "taken for this computer")
		return
	}
	_, _ = io.WriteString(w, r.RemoteAddr)
})

func ask(l server, path string) string {
	client := http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	res, err := client.Get("http://" + l.Addr().String() + path)
	if err != nil {
		return "down"
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return string(body)
}

func wayBackFixture(t *testing.T) (func() *Manager, *liveMachine, servers, *atomic.Bool) {
	t.Helper()
	store := db.NewSQLite(t)
	require.NoError(t, apiDB.EnsureSchemas(t.Context(), store, apiDB.SchemaProviderFunc(machines.Schema)))
	created, err := machines.NewSQLiteRepository(store, scheduletest.New(time.Unix(0, 0))).Create(t.Context(), machines.CreateInput{Locators: []machines.Locator{{Kind: "ip", Value: "203.0.113.7"}}})
	require.NoError(t, err)
	svc := &liveMachine{
		machine: machines.Machine{ID: created.ID, EnrollmentGeneration: 1, Lifecycle: machines.LifecycleActive, Locators: created.Locators,
			Lineage: []machines.NodeLineage{{NodeID: "node", Current: true, EnrollmentGeneration: 1, CorrelationID: "joined"}}},
		trust: machines.TrustRecord{MachineID: created.ID, SSHUser: "root", SSHPort: 40022, ClientKeyRef: "ssh-key://rented", ClientKeyFingerprint: "client", HostKeyFingerprint: "host", HostKeyState: machines.HostKeyVerified, ConnectionState: machines.ConnectionTrusted},
	}
	nodes := &updateRegistry{node: registry.Node{ID: "node", OS: "linux", EnrollmentGeneration: 1}}
	opened := servers{opened: make(chan server, 16)}
	online := &atomic.Bool{}
	fresh := func() *Manager {
		m := New(store, svc, nodes, nil, nil, func(string) bool { return online.Load() }, log.New(io.Discard, "", 0), AgentUpdates{})
		m.listen = opened.listen
		require.NoError(t, m.Start(t.Context(), seen))
		t.Cleanup(m.Close)
		return m
	}
	return fresh, svc, opened, online
}

func TestAKeptWayBackReturnsByItselfAndEndsWithTheMachine(t *testing.T) {
	fresh, svc, opened, _ := wayBackFixture(t)
	m := fresh()
	require.NoError(t, m.Keep(t.Context(), svc.machine.ID, "joined"))

	first := opened.next(t)
	require.Equal(t, "203.0.113.7:0", ask(first, "/health"), "a server's request must say where it comes from")
	require.Contains(t, ask(first, "/vrooli.dev.v1.RoutingService/InstallTestPool"), "404")

	require.NoError(t, first.Close()) // the line drops
	second := opened.next(t)
	require.Equal(t, "203.0.113.7:0", ask(second, "/health"))

	m.Close() // Bridge restarts
	require.Equal(t, "down", ask(second, "/health"))
	fresh()
	third := opened.next(t)
	require.Equal(t, "203.0.113.7:0", ask(third, "/health"))

	svc.remove()
	require.Eventually(t, func() bool { return ask(third, "/health") == "down" }, 10*time.Second, 200*time.Millisecond)
	opened.none(t)
}

func TestAWayBackForOneOnboardingEndsWithIt(t *testing.T) {
	fresh, svc, opened, online := wayBackFixture(t)
	m := fresh()
	release, err := m.Carry(t.Context(), svc.machine.ID, ssh.DesktopPeer{})
	require.NoError(t, err)

	first := opened.next(t)
	require.Equal(t, "203.0.113.7:0", ask(first, "/health"))
	require.NoError(t, first.Close()) // the line drops during the onboarding
	second := opened.next(t)
	require.Equal(t, "203.0.113.7:0", ask(second, "/health"))

	release()
	require.Eventually(t, func() bool { return ask(second, "/health") == "down" }, 5*time.Second, 100*time.Millisecond)
	opened.none(t)

	// A machine whose kept way back is up is onboarded over that one.
	require.NoError(t, m.Keep(t.Context(), svc.machine.ID, "joined"))
	kept := opened.next(t)
	online.Store(true)
	release, err = m.Carry(t.Context(), svc.machine.ID, ssh.DesktopPeer{})
	require.NoError(t, err)
	release()
	require.Equal(t, "203.0.113.7:0", ask(kept, "/health"))
}
