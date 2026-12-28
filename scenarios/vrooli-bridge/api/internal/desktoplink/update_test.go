package desktoplink

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/platform-go/nodestate"

	"vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/onboard/ssh"
	"vrooli-bridge/internal/registry"
)

type updateMachine struct {
	machines.Service
	machine machines.Machine
	trust   machines.TrustRecord
}

func (m *updateMachine) Get(context.Context, string) (machines.Machine, error) { return m.machine, nil }
func (m *updateMachine) GetTrust(context.Context, string) (machines.TrustRecord, error) {
	return m.trust, nil
}

type updateRegistry struct {
	registry.Service
	node registry.Node
}

func (r *updateRegistry) Get(context.Context, string) (registry.Node, error) { return r.node, nil }

type updateSSH struct {
	pairedSSH
	private     ed25519.PrivateKey
	receipt     []byte
	afterUpload func()
	verified    chan bool
}

func (s *updateSSH) Sign(payload []byte) []byte { return ed25519.Sign(s.private, payload) }
func (s *updateSSH) StagePairedAgent(ctx context.Context, p ssh.DesktopPeer, size int, digest [32]byte) (net.Conn, error) {
	controller, mac := net.Pipe()
	go func() {
		defer mac.Close()
		auth := false
		defer func() { s.verified <- auth }()
		data := make([]byte, size)
		if _, err := io.ReadFull(mac, data); err != nil || string(data) != "controller build" || sha256.Sum256(data) != digest || p.User != "owner" {
			return
		}
		s.afterUpload()
		challenge := [32]byte{117}
		if _, err := mac.Write(challenge[:]); err != nil {
			return
		}
		sig := make([]byte, ed25519.SignatureSize)
		if _, err := io.ReadFull(mac, sig); err != nil {
			return
		}
		auth = ed25519.Verify(s.private.Public().(ed25519.PublicKey), nodestate.AgentUpdateProof("node", digest, challenge), sig)
		if auth {
			_, _ = mac.Write(s.receipt)
		}
	}()
	return controller, nil
}

func updateFixture(t *testing.T) (*Manager, registry.Enrollment, *updateMachine, *updateRegistry, *updateSSH) {
	t.Helper()
	e := registry.Enrollment{MachineID: "mac", NodeID: "node", Generation: 8}
	svc := &updateMachine{
		machine: machines.Machine{ID: "mac", EnrollmentGeneration: 8, Lifecycle: machines.LifecycleActive, Locators: []machines.Locator{{Kind: "ssh", Value: "mac.local"}}, Lineage: []machines.NodeLineage{{NodeID: "node", Current: true, EnrollmentGeneration: 8}}},
		trust:   machines.TrustRecord{MachineID: "mac", SSHUser: "owner", ClientKeyRef: "ssh-key://approved", ClientKeyFingerprint: "client", HostKeyFingerprint: "host", HostKeyState: machines.HostKeyVerified, ConnectionState: machines.ConnectionTrusted},
	}
	nodes := &updateRegistry{node: registry.Node{ID: "node", OS: "darwin", Arch: "amd64", EnrollmentGeneration: 8}}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	hash := sha256.Sum256([]byte("signed app"))
	key := &updateSSH{private: priv, receipt: append([]byte{byte(nodestate.AgentUpdated)}, hash[:]...), afterUpload: func() {}, verified: make(chan bool, 1)}
	m := New(nil, svc, nodes, key, key, func(id string) bool { return id == "node" }, nil, AgentUpdates{
		Build: func(_ context.Context, arch string) ([]byte, error) {
			require.Equal(t, "amd64", arch)
			return []byte("controller build"), nil
		},
		Idle: func(context.Context, string) bool { return true },
	})
	p, err := m.resolve(t.Context(), e, viaDesktop)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	m.running["mac"] = link{binding{e, identity(p), viaDesktop}, ctx, cancel}
	m.handler = http.NotFoundHandler()
	return m, e, svc, nodes, key
}

func TestPairedAgentBindsExactCurrentLinkAndStopsOnDrift(t *testing.T) {
	for _, test := range []string{"dry run", "wrong node", "wrong machine", "wrong generation", "test scope", "different login", "new host key", "active session", "concurrent update", "registry change", "not a Mac", "offline", "disabled"} {
		t.Run(test, func(t *testing.T) {
			m, e, svc, nodes, _ := updateFixture(t)
			ctx := t.Context()
			switch test {
			case "wrong node":
				e.NodeID = "other"
			case "wrong machine":
				e.MachineID = "other"
			case "wrong generation":
				e.Generation++
			case "test scope":
				ctx = database.WithTestMode(ctx)
			case "different login":
				svc.trust.SSHUser = "other"
			case "new host key":
				svc.trust.HostKeyFingerprint = "other"
			case "active session":
				m.updates.Idle = func(context.Context, string) bool { return false }
			case "concurrent update":
				m.updating[e.MachineID] = true
			case "registry change":
				nodes.node.EnrollmentGeneration++
			case "not a Mac":
				nodes.node.OS = "linux"
			case "offline":
				m.online = func(string) bool { return false }
			case "disabled":
				m.running[e.MachineID].stop()
			}
			m.updates.Build = func(context.Context, string) ([]byte, error) { t.Fatal("ran a build"); return nil, nil }
			_, err := m.UpdatePairedAgent(ctx, e, test == "dry run")
			if test == "dry run" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestPairedAgentRejectsChangedTrustDuringBuildAndUpload(t *testing.T) {
	t.Run("build", func(t *testing.T) {
		m, e, svc, _, _ := updateFixture(t)
		m.updates.Build = func(context.Context, string) ([]byte, error) {
			svc.trust.SSHUser = "unreviewed"
			return []byte("x"), nil
		}
		_, err := m.UpdatePairedAgent(t.Context(), e, false)
		require.ErrorIs(t, err, registry.ErrEnrollmentChanged)
	})
	t.Run("upload", func(t *testing.T) {
		m, e, _, nodes, key := updateFixture(t)
		key.afterUpload = func() { nodes.node.EnrollmentGeneration++ }
		_, err := m.UpdatePairedAgent(t.Context(), e, false)
		require.ErrorIs(t, err, registry.ErrEnrollmentChanged)
		require.False(t, <-key.verified, "a newer enrollment received an installation proof")
	})
}

func TestPairedAgentSignedControllerUpdateReportsVerifiedDigests(t *testing.T) {
	m, e, _, _, key := updateFixture(t)
	receipt, err := m.UpdatePairedAgent(t.Context(), e, false)
	require.NoError(t, err)
	require.True(t, <-key.verified)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte("controller build"))), receipt.BuildSHA256)
	require.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte("signed app"))), receipt.InstalledSHA256)
	require.True(t, receipt.Changed)
	key.receipt[0] = byte(nodestate.AgentCurrent)
	receipt, err = m.UpdatePairedAgent(t.Context(), e, false)
	require.NoError(t, err)
	require.True(t, <-key.verified)
	require.False(t, receipt.Changed)
}

func TestPairedAgentDoesNotCertifyUnconfirmedUpdatesOrReflectRemoteOutput(t *testing.T) {
	for _, frame := range [][]byte{nil, {byte(nodestate.AgentUpdated)}, {byte(nodestate.AgentRolledBack)}, {byte(nodestate.AgentRollbackUnconfirmed)}, []byte("private diagnostic")} {
		m, e, _, _, key := updateFixture(t)
		key.receipt = frame
		receipt, err := m.UpdatePairedAgent(t.Context(), e, false)
		require.Error(t, err)
		require.Empty(t, receipt.InstalledSHA256)
		require.NotContains(t, err.Error(), "private diagnostic")
		require.True(t, <-key.verified)
	}
}
