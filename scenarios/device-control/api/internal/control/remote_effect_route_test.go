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

	devicedomain "device-control/internal/devices"
	"device-control/strategy"
	"device-control/strategy/androidtvremote"
	strategyregistry "device-control/strategy/registry"

	"github.com/stretchr/testify/require"
)

type blockedRemoteDiscovery struct{ calls int }

func (d *blockedRemoteDiscovery) DiscoverMDNS(context.Context) ([]androidtvremote.Device, error) {
	d.calls++
	return nil, errors.New("fixture: DNS-SD unavailable")
}

func TestPinnedRemoteDirectActuationUsesCurrentLeasedEndpoint(t *testing.T) {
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

	received := make(chan []byte, 1)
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
		serverDone <- nil
	}()
	audit, err := svc.ActuateDevice(ctx, deviceID, "fixture", lease.LeaseToken, request)
	require.NoError(t, err)
	require.Equal(t, deviceID, audit.DeviceID)
	require.Equal(t, lease.ID, audit.LeaseID)
	require.Equal(t, "success", audit.Outcome)
	require.NoError(t, <-serverDone)
	require.Equal(t, []byte{0x52, 0x04, 0x08, 0x17, 0x10, 0x03}, <-received)
	require.Zero(t, discovery.calls, "the current leased route already supplied the pinned peer endpoint")
}
