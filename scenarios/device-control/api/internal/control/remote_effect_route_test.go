package control

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

type closeTrackingStrategy struct {
	strategy.Strategy
	closed chan struct{}
}

func (s *closeTrackingStrategy) Close() error {
	s.closed <- struct{}{}
	return nil
}

func TestLeaseEffectAdapterClosesAtEveryLeaseEnd(t *testing.T) {
	for _, end := range []string{"release", "kill", "expiry"} {
		t.Run(end, func(t *testing.T) {
			device := fakes.New("fixture", strategy.StatusAvailable, strategy.CapInput)
			svc := New(strategyregistry.New(device))
			lease, err := svc.Acquire("fixture", "operator", time.Minute)
			require.NoError(t, err)
			adapter := &closeTrackingStrategy{Strategy: device, closed: make(chan struct{}, 1)}
			svc.sessionMu.Lock()
			svc.leaseEffectAdapters[lease.ID] = leasedEffectAdapter{deviceID: lease.DeviceID, key: "route", adapter: adapter}
			if end == "expiry" {
				expired := svc.sessions[lease.ID]
				expired.ExpiresAt = time.Now().Add(-time.Second)
				svc.sessions[lease.ID] = expired
			}
			svc.sessionMu.Unlock()

			switch end {
			case "release":
				_, err = svc.ReleaseContext(context.Background(), lease.ID)
				require.NoError(t, err)
			case "kill":
				_, err = svc.KillContext(context.Background(), lease.ID, "test")
				require.NoError(t, err)
			case "expiry":
				svc.closeExpiredLeaseEffectAdapter(lease.ID, "route")
			}
			select {
			case <-adapter.closed:
			default:
				t.Fatal("lease end left its effect adapter open")
			}
			_, retained := svc.leaseEffectAdapters[lease.ID]
			require.False(t, retained)
		})
	}
}

type blockedRemoteDiscovery struct{ calls int }

func (d *blockedRemoteDiscovery) DiscoverMDNS(context.Context) ([]androidtvremote.Device, error) {
	d.calls++
	return nil, errors.New("fixture: DNS-SD unavailable")
}

func TestPinnedRemoteDirectActuationUsesCurrentLeasedEndpoint(t *testing.T) {
	t.Run("release", func(t *testing.T) { checkPinnedRemoteLease(t, false) })
	t.Run("unpaired", func(t *testing.T) { checkPinnedRemoteLease(t, true) })
}

func checkPinnedRemoteLease(t *testing.T, removePairing bool) {
	const serial = "02:11:22:33:44:55"
	const deviceID = "android-tv:" + serial
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	certFixture := httptest.NewTLSServer(nil)
	certFixture.Close()
	cert := certFixture.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	require.NoError(t, err)
	fingerprint := sha256.Sum256(certFixture.Certificate().RawSubjectPublicKeyInfo)
	bundle, err := json.Marshal(map[string]string{
		"certificate":     string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})),
		"private_key":     string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})),
		"peer_key_sha256": hex.EncodeToString(fingerprint[:]),
	})
	require.NoError(t, err)
	store := &pairingStoreFixture{serial: serial, certificate: bundle}
	discovery := &blockedRemoteDiscovery{}
	remote := androidtvremote.New(androidtvremote.WithPairingStore(store), androidtvremote.WithDiscovery(discovery))
	svc := New(strategyregistry.New(remote))

	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	defer listener.Close()
	require.NoError(t, listener.SetDeadline(time.Now().Add(3*time.Second)))
	record := devicedomain.Record{
		ID: deviceID, Kind: "physical", StrategyID: remote.ID(), Serial: serial,
		IdentityKey: serial, IdentityKind: "bluetooth-mac", Endpoint: listener.Addr().String(),
		Transport: "mdns", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(), Capabilities: []strategy.Capability{
			{Name: strategy.CapInput, Status: strategy.StatusAvailable},
		},
	}
	svc.devices.UpsertIdentity(record)
	lease, err := svc.Acquire(deviceID, "fixture", time.Minute)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = svc.ReleaseContext(context.Background(), lease.ID) })

	request := DirectActuation{Transport: "mdns", Key: "DPAD_CENTER"}
	_, err = svc.ActuateDevice(ctx, deviceID, "fixture", "", request)
	require.ErrorContains(t, err, "requires a lease")
	record.ObservedAt = time.Now().Add(-currentRouteObservationMaxAge - time.Second)
	svc.devices.UpsertIdentity(record)
	_, err = svc.ActuateDevice(ctx, deviceID, "fixture", lease.LeaseToken, request)
	require.ErrorContains(t, err, "observation is stale")
	require.Zero(t, discovery.calls)

	record.ObservedAt = time.Now().UTC()
	svc.devices.UpsertIdentity(record)
	unverified, found := svc.devices.Get(deviceID)
	require.True(t, found)
	unverified.IdentityKind = ""
	svc.devices.Upsert(unverified)
	_, err = svc.ActuateDevice(ctx, deviceID, "fixture", lease.LeaseToken, request)
	require.ErrorContains(t, err, "fixture: DNS-SD unavailable")
	require.Equal(t, 1, discovery.calls, "unknown transport identity still requires discovery")
	svc.devices.UpsertIdentity(record)
	discovery.calls = 0

	received := make(chan []byte, 2)
	serverDone := make(chan error, 1)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		conn := tls.Server(raw, &tls.Config{Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAnyClientCert})
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		reader := bufio.NewReader(conn)
		for _, step := range []struct {
			frame     []byte
			clientTag byte
		}{
			{frame: []byte{5, 0x0a, 3, 0x08, 0xe3, 0x04}, clientTag: 0x0a}, // RemoteConfigure 611.
			{frame: []byte{2, 0x12, 0}, clientTag: 0x12},                   // RemoteSetActive.
			{frame: []byte{5, 0xc2, 0x02, 2, 0x08, 1}, clientTag: 0x52},    // RemoteStart true.
		} {
			if _, err := conn.Write(step.frame); err != nil {
				serverDone <- err
				return
			}
			size, err := binary.ReadUvarint(reader)
			if err != nil || size == 0 || size > 256 {
				serverDone <- fmt.Errorf("invalid fixture command length %d: %v", size, err)
				return
			}
			payload := make([]byte, size)
			if _, err := io.ReadFull(reader, payload); err != nil || payload[0] != step.clientTag {
				serverDone <- fmt.Errorf("expected fixture command tag %x: %v", step.clientTag, err)
				return
			}
			if step.clientTag == 0x52 {
				received <- payload
			}
		}
		for range 2 {
			size, err := binary.ReadUvarint(reader)
			if err != nil || size == 0 || size > 256 {
				serverDone <- fmt.Errorf("expected another command on the leased connection, got length %d: %v", size, err)
				return
			}
			payload := make([]byte, size)
			if _, err := io.ReadFull(reader, payload); err != nil || payload[0] != 0x52 {
				serverDone <- fmt.Errorf("expected remote key command: %v", err)
				return
			}
			received <- payload
		}
		var trailing [1]byte
		if _, err := conn.Read(trailing[:]); !errors.Is(err, io.EOF) {
			serverDone <- fmt.Errorf("lease release did not close the remote connection: %v", err)
			return
		}
		serverDone <- nil
	}()
	audit, err := svc.ActuateDevice(ctx, deviceID, "fixture", lease.LeaseToken, request)
	require.NoError(t, err)
	require.Equal(t, deviceID, audit.DeviceID)
	require.Equal(t, lease.ID, audit.LeaseID)
	require.Equal(t, "success", audit.Outcome)
	require.Equal(t, []byte{0x52, 0x04, 0x08, 0x17, 0x10, 0x03}, <-received)
	second, err := svc.ActuateDevice(ctx, deviceID, "fixture", lease.LeaseToken, DirectActuation{Transport: "mdns", Key: "DPAD_DOWN"})
	require.NoError(t, err)
	require.Equal(t, lease.ID, second.LeaseID)
	require.Equal(t, []byte{0x52, 0x04, 0x08, 0x14, 0x10, 0x03}, <-received)
	// Reviewed replay and live input must share one peer, one credential and
	// one connection. This listener deliberately accepts no second client.
	result, err := svc.RunWithLease(ctx, Flow{Transport: "mdns", Steps: []Step{{
		ID: "replay", Kind: "key", Target: "KEYCODE_DPAD_UP", TimeoutMS: 1000,
	}}}, deviceID, "fixture", lease.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition, "%+v", result.Chapters)
	require.Equal(t, lease.ID, result.Binding.LeaseID)
	require.Equal(t, []byte{0x52, 0x04, 0x08, 0x13, 0x10, 0x03}, <-received)
	// No fourth command, second connection or consumed receipt for a preview.
	preview, err := svc.RunWithLease(ctx, Flow{Transport: "mdns", SuppressActuation: true, Steps: []Step{{
		ID: "preview", Kind: "media-pause", TimeoutMS: 1000,
	}}}, deviceID, "fixture", lease.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, "passed", preview.Disposition)
	require.Contains(t, preview.Chapters[0].Message, "suppressed")
	if removePairing {
		store.certificate = nil
		_, err := svc.ActuateDevice(ctx, deviceID, "fixture", lease.LeaseToken, request)
		require.ErrorContains(t, err, "not paired")
		require.NoError(t, <-serverDone, "an unusable pairing must close the old connection before lease expiry")
		return
	}
	require.Zero(t, discovery.calls, "the current leased route already supplied the pinned peer endpoint")
	_, err = svc.ReleaseContext(context.Background(), lease.ID)
	require.NoError(t, err)
	require.NoError(t, <-serverDone)
}
