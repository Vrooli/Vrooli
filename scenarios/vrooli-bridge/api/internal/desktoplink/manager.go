package desktoplink

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	"vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/onboard/ssh"
	"vrooli-bridge/internal/registry"
)

type binding struct {
	registry.Enrollment
	digest string
}

type link struct {
	binding
	ctx  context.Context
	stop context.CancelFunc
}

type pairedSSH interface {
	DesktopLink(context.Context, ssh.DesktopPeer) (net.Conn, error)
	StagePairedAgent(context.Context, ssh.DesktopPeer, int, [32]byte) (net.Conn, error)
}

type Manager struct {
	db       machines.SQLExecutor
	machines machines.Service
	registry registry.Service
	keys     pairedSSH
	updates  AgentUpdates
	signer   signer
	online   func(string) bool
	handler  http.Handler
	logger   *log.Logger
	mu       sync.Mutex
	running  map[string]link
	updating map[string]bool
	logins   map[string]*loginGrant
	wg       sync.WaitGroup
}

func New(db machines.SQLExecutor, svc machines.Service, nodes registry.Service, keys pairedSSH, signing signer, online func(string) bool, logger *log.Logger, updates AgentUpdates) *Manager {
	return &Manager{db: db, machines: svc, registry: nodes, keys: keys, signer: signing, online: online, logger: logger, running: make(map[string]link), updating: make(map[string]bool), logins: make(map[string]*loginGrant), updates: updates}
}

func (m *Manager) Start(ctx context.Context, handler http.Handler) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.db.QueryContext(ctx, "SELECT machine_id,node_id,generation,trust_digest FROM machine_desktop_links")
	if err != nil {
		return err
	}
	defer rows.Close()
	var links []binding
	for rows.Next() {
		var b binding
		if err := rows.Scan(&b.MachineID, &b.NodeID, &b.Generation, &b.digest); err != nil {
			return err
		}
		links = append(links, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	m.handler = handler
	for _, b := range links {
		m.start(b)
	}
	return nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	m.handler = nil
	for _, l := range m.running {
		l.stop()
	}
	m.mu.Unlock()
	m.wg.Wait()
}

// ConnectPaired accepts only the current lineage from this exact onboarding
// transaction. A separate manual enablement requires the reviewed generation.
func (m *Manager) ConnectPaired(ctx context.Context, machineID, correlationID string) error {
	if correlationID == "" {
		return registry.ErrEnrollmentChanged
	}
	machine, err := m.machines.Get(ctx, machineID)
	if err != nil {
		return err
	}
	for _, line := range machine.Lineage {
		if line.Current && line.CorrelationID == correlationID {
			_, err := m.Set(ctx, registry.Enrollment{MachineID: machineID, NodeID: line.NodeID, Generation: line.EnrollmentGeneration}, true)
			return err
		}
	}
	return registry.ErrEnrollmentChanged
}

func (m *Manager) Set(ctx context.Context, e registry.Enrollment, enabled bool) (bool, error) {
	if !e.Valid() || e.Generation == 0 || database.IsTestMode(ctx) {
		return false, registry.ErrEnrollmentChanged
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.handler == nil {
		return false, errors.New("desktop connections unavailable")
	}
	if !enabled {
		// An old UI must never turn off a newer enrollment.
		res, err := m.db.ExecContext(ctx, "DELETE FROM machine_desktop_links WHERE machine_id=? AND node_id=? AND generation=?", e.MachineID, e.NodeID, e.Generation)
		if err != nil {
			return false, err
		}
		if count, err := res.RowsAffected(); err != nil {
			return false, err
		} else if count == 0 {
			var stale bool
			if err := m.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM machine_desktop_links WHERE machine_id=?)", e.MachineID).Scan(&stale); err != nil {
				return false, err
			}
			if stale {
				return false, registry.ErrEnrollmentChanged
			}
		}
		if old, ok := m.running[e.MachineID]; ok && old.Enrollment == e {
			old.stop()
			delete(m.running, e.MachineID)
		}
		return false, nil
	}
	p, err := m.resolve(ctx, e)
	if err != nil {
		return false, err
	}
	b := binding{e, identity(p)}
	if old, ok := m.running[e.MachineID]; ok && old.binding == b {
		return m.online(e.NodeID), nil
	}
	_, err = m.db.ExecContext(ctx, `INSERT INTO machine_desktop_links(machine_id,node_id,generation,trust_digest)
 VALUES(?,?,?,?) ON CONFLICT(machine_id) DO UPDATE SET node_id=excluded.node_id,generation=excluded.generation,trust_digest=excluded.trust_digest`, e.MachineID, e.NodeID, e.Generation, b.digest)
	if err != nil {
		return false, err
	}
	m.start(b)
	return m.online(e.NodeID), nil
}

func identity(p ssh.DesktopPeer) string {
	raw, _ := json.Marshal(p)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func (m *Manager) resolve(ctx context.Context, e registry.Enrollment) (ssh.DesktopPeer, error) {
	p, _, err := m.resolveNode(ctx, e)
	return p, err
}

func (m *Manager) resolveNode(ctx context.Context, e registry.Enrollment) (ssh.DesktopPeer, registry.Node, error) {
	machine, err := m.machines.Get(ctx, e.MachineID)
	if err != nil {
		return ssh.DesktopPeer{}, registry.Node{}, err
	}
	node, err := m.registry.Get(ctx, e.NodeID)
	if err != nil {
		return ssh.DesktopPeer{}, registry.Node{}, err
	}
	trust, err := m.machines.GetTrust(ctx, e.MachineID)
	if err != nil {
		return ssh.DesktopPeer{}, registry.Node{}, err
	}
	p, err := peer(e, machine, node, trust)
	return p, node, err
}

func peer(e registry.Enrollment, m machines.Machine, n registry.Node, t machines.TrustRecord) (ssh.DesktopPeer, error) {
	var p ssh.DesktopPeer
	if !e.Valid() || e.Generation < 1 || m.ID != e.MachineID || n.ID != e.NodeID || m.EnrollmentGeneration != e.Generation ||
		n.EnrollmentGeneration != e.Generation || m.Lifecycle != machines.LifecycleActive || n.Revoked() {
		return p, registry.ErrEnrollmentChanged
	}
	current := 0
	for _, line := range m.Lineage {
		if !line.Current {
			continue
		}
		current++
		if line.NodeID != e.NodeID || line.EnrollmentGeneration != e.Generation {
			return p, registry.ErrEnrollmentChanged
		}
	}
	if current != 1 {
		return p, registry.ErrEnrollmentChanged
	}
	if n.OS != "darwin" || t.MachineID != m.ID || !t.SSHManagementEstablished() || t.ClientKeyFingerprint == "" || t.HostKeyFingerprint == "" || t.SSHUser == "root" {
		return p, errors.New("desktop link requires a paired Mac with a verified user connection")
	}
	for _, l := range m.Locators {
		if l.Kind == "ssh" || l.Kind == "hostname" || l.Kind == "ip" {
			p.Host = l.Value
			break
		}
	}
	if p.Host == "" {
		return p, errors.New("no verified SSH locator")
	}
	p.Port = t.SSHPort
	if p.Port == 0 {
		p.Port = 22
	}
	p.User, p.ClientKeyRef, p.ClientFingerprint, p.HostFingerprint = t.SSHUser, t.ClientKeyRef, t.ClientKeyFingerprint, t.HostKeyFingerprint
	return p, nil
}

func (m *Manager) start(b binding) {
	if old, ok := m.running[b.MachineID]; ok {
		old.stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.running[b.MachineID] = link{b, ctx, cancel}
	handler := m.handler
	m.wg.Go(func() {
		defer cancel()
		pause := time.Second
		for ctx.Err() == nil {
			p, err := m.resolve(ctx, b.Enrollment)
			if err != nil || identity(p) != b.digest {
				if ctx.Err() == nil {
					m.logger.Printf("desktop link %s stopped, check enrollment or trust", b.MachineID)
				}
				m.mu.Lock()
				if m.running[b.MachineID].ctx == ctx {
					delete(m.running, b.MachineID)
				}
				m.mu.Unlock()
				return
			}
			// Prefer an existing live channel. A link can resume after a direct
			// connection ends, but must never compete for the same node.
			if !m.online(b.NodeID) {
				since := time.Now()
				err = m.connect(ctx, b, p, handler)
				if err != nil && ctx.Err() == nil {
					m.logger.Printf("desktop link %s: %v", b.MachineID, err)
				}
				if time.Since(since) > time.Minute {
					pause = time.Second
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(pause):
			}
			pause = min(pause*2, 30*time.Second)
		}
	})
}

func (m *Manager) connect(ctx context.Context, b binding, p ssh.DesktopPeer, handler http.Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := m.keys.DesktopLink(ctx, p)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := prove(c, b.NodeID, m.signer); err != nil {
		return err
	}
	m.logger.Printf("desktop link %s offered to paired agent", b.MachineID)
	go m.watch(ctx, cancel, b.Enrollment, p)
	return serve(ctx, c, b.NodeID, handler)
}

// Revalidate the same enrollment and trust for held control and login streams.
func (m *Manager) watch(ctx context.Context, cancel context.CancelFunc, e registry.Enrollment, peer ssh.DesktopPeer) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			now, err := m.resolve(ctx, e)
			if err != nil || now != peer {
				cancel()
				return
			}
		}
	}
}
