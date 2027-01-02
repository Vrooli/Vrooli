package desktoplink

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
)

type loginGrant struct {
	link
	owner, ticket string
	expires       time.Time
	cancel        context.CancelFunc
}

// Caller holds m.mu. One pending or attached viewer at most per linked Mac.
func (m *Manager) loginBusy(node string) bool {
	g := m.logins[node]
	if g == nil {
		return false
	}
	if g.ctx.Err() == nil && (g.cancel != nil || time.Now().Before(g.expires)) {
		return true
	}
	delete(m.logins, node)
	return false
}

// The same human may replace an unused ticket while filling the local
// form. Never displace an attached viewer or another owner's reservation.
func (m *Manager) loginReserved(node, owner string) bool {
	if !m.loginBusy(node) {
		return false
	}
	g := m.logins[node]
	return g.owner != owner || g.cancel != nil
}

func (m *Manager) RevokeLogin(node string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if g := m.logins[node]; g != nil {
		delete(m.logins, node)
		if g.cancel != nil {
			g.cancel()
		}
	}
}

type LoginIntent uint8

const (
	CheckLogin LoginIntent = iota
	ReserveLogin
	ReviewLogin
)

// LoginPermit carries the short name from the operator's own verified
// pairing, never a name reported by the remote host or entered by an agent.
type LoginPermit struct {
	Policy  desktopowner.MacSharingPolicy
	Refusal desktopowner.MacRefusal
	Ticket  string
	Account string
}

// PrepareLogin checks the system service and access policy. Checking a card must never
// connect a screen. Only the explicit operator action issues a one-use ticket.
func (m *Manager) PrepareLogin(ctx context.Context, node, owner string, intent LoginIntent) (desktopowner.MacLoginState, LoginPermit) {
	if database.IsTestMode(ctx) || node == "" || owner == "" {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	m.mu.Lock()
	var l link
	for _, target := range m.running {
		if target.via == viaDesktop && target.NodeID == node && target.ctx.Err() == nil {
			if l.ctx != nil {
				m.mu.Unlock()
				return desktopowner.MacLoginUnlinked, LoginPermit{}
			}
			l = target
		}
	}
	if m.handler == nil || l.ctx == nil {
		m.mu.Unlock()
		return desktopowner.MacLoginUnlinked, LoginPermit{}
	}
	if m.updating[l.MachineID] || m.loginReserved(node, owner) {
		m.mu.Unlock()
		return desktopowner.MacLoginBusy, LoginPermit{}
	}
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	stop := context.AfterFunc(l.ctx, cancel)
	defer stop()
	purpose := nodestate.MacCheck
	if intent == ReviewLogin {
		purpose = nodestate.MacReview
	}
	state, permit := m.withMac(ctx, l, purpose, nil)
	if state != desktopowner.MacLoginReady || intent != ReserveLogin {
		return state, LoginPermit{Policy: permit.Policy, Refusal: permit.Refusal}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil || m.handler == nil || m.running[l.MachineID].ctx != l.ctx {
		return desktopowner.MacLoginUnlinked, LoginPermit{}
	}
	if m.updating[l.MachineID] || m.loginReserved(node, owner) {
		return desktopowner.MacLoginBusy, LoginPermit{}
	}
	g := &loginGrant{link: l, owner: owner, ticket: rand.Text(), expires: time.Now().Add(20 * time.Second)}
	m.logins[node] = g
	permit.Ticket = g.ticket
	return state, permit
}

// OpenLogin consumes the ticket before contacting macOS. The peer comes
// entirely from the reviewed link and is checked again after the SSH setup.
func (m *Manager) OpenLogin(ctx context.Context, owner, ticket string, handle func(context.Context, string, net.Conn)) desktopowner.MacLoginState {
	if database.IsTestMode(ctx) || owner == "" || ticket == "" || handle == nil {
		return desktopowner.MacLoginUnavailable
	}
	m.mu.Lock()
	var g *loginGrant
	for _, candidate := range m.logins {
		if candidate.owner == owner && candidate.ticket == ticket {
			g = candidate
			break
		}
	}
	if g == nil || m.handler == nil || m.running[g.MachineID].ctx != g.ctx || !m.loginBusy(g.NodeID) || m.updating[g.MachineID] {
		m.mu.Unlock()
		return desktopowner.MacLoginUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, desktopowner.MacLoginLimit)
	g.cancel = cancel
	g.ticket = ""
	m.wg.Add(1)
	m.mu.Unlock()
	stop := context.AfterFunc(g.ctx, cancel)
	defer func() {
		stop()
		cancel()
		m.mu.Lock()
		if m.logins[g.NodeID] == g {
			delete(m.logins, g.NodeID)
		}
		m.mu.Unlock()
		m.wg.Done()
	}()
	state, _ := m.withMac(ctx, g.link, nodestate.MacOpen, handle)
	return state
}

func (m *Manager) withMac(ctx context.Context, l link, purpose nodestate.MacLoginPurpose, handle func(context.Context, string, net.Conn)) (desktopowner.MacLoginState, LoginPermit) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if (purpose == nodestate.MacOpen) != (handle != nil) {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	peer, err := m.resolve(ctx, l.Enrollment, viaDesktop)
	if err != nil || l.ctx.Err() != nil || identity(peer) != l.digest {
		return desktopowner.MacLoginUnlinked, LoginPermit{}
	}
	if !m.online(l.NodeID) {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	c, err := m.keys.DesktopLink(ctx, peer)
	if err != nil {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	err = authenticateLink(c, m.signer, func(nonce [32]byte) []byte { return nodestate.MacLoginProof(l.NodeID, nonce, purpose) })
	if err != nil || c.SetDeadline(time.Now().Add(9*time.Second)) != nil {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	if len(peer.User) == 0 || len(peer.User) > desktopowner.MacLoginFieldBytes {
		return desktopowner.MacAccountMismatch, LoginPermit{}
	}
	// The expected account comes exclusively from the pinned enrollment.
	if _, err := c.Write(append([]byte{byte(len(peer.User))}, peer.User...)); err != nil {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	var status [1]byte
	if _, err := io.ReadFull(c, status[:]); err != nil {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	state := desktopowner.MacLoginState(status[0])
	if state != desktopowner.MacLoginReady {
		return state, LoginPermit{}
	}
	if purpose != nodestate.MacOpen {
		var preflight [2]byte
		n := 1
		if purpose == nodestate.MacReview {
			n++
		}
		if _, err := io.ReadFull(c, preflight[:n]); err != nil {
			return desktopowner.MacLoginUnavailable, LoginPermit{}
		}
		return state, LoginPermit{Account: peer.User, Policy: desktopowner.MacSharingPolicy(preflight[0]), Refusal: desktopowner.MacRefusal(preflight[1])}
	}
	if now, err := m.resolve(ctx, l.Enrollment, viaDesktop); err != nil || now != peer || ctx.Err() != nil || l.ctx.Err() != nil || !m.online(l.NodeID) {
		return desktopowner.MacLoginUnlinked, LoginPermit{}
	}
	deadline, _ := ctx.Deadline()
	if c.SetDeadline(deadline) != nil {
		return desktopowner.MacLoginUnavailable, LoginPermit{}
	}
	go m.watch(ctx, cancel, binding{l.Enrollment, l.digest, viaDesktop}, peer)
	handle(ctx, l.MachineID, c)
	return state, LoginPermit{}
}
