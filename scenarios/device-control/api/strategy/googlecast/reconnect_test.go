package googlecast_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"math/big"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/googlecast"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"
)

const (
	auth       = "urn:x-cast:com.google.cast.tp.deviceauth"
	receiver   = "urn:x-cast:com.google.cast.receiver"
	receiverID = "c4b94cd616a244ddb9cac13447281816"
	targetID   = "google-cast:" + receiverID
)

type network struct {
	advertised []googlecast.Device
	browses    atomic.Int32
}

func (n *network) DiscoverCast(context.Context) ([]googlecast.Device, error) {
	n.browses.Add(1)
	return n.advertised, nil
}

func certificate(t *testing.T, key *rsa.PrivateKey) tls.Certificate {
	t.Helper()
	now := time.Now()
	template := x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	require.NoError(t, err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

type speaker struct {
	listener                net.Listener
	key, tlsCert            tls.Certificate
	connects, reads, writes atomic.Int32
	broken                  atomic.Bool
	rejectStatus            atomic.Bool
	muted                   atomic.Bool
}

func serveSpeaker(t *testing.T, key tls.Certificate) *speaker {
	t.Helper()
	tmp, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	s := &speaker{key: key, tlsCert: certificate(t, tmp)}
	s.listener, err = tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{s.tlsCert}, MinVersion: tls.VersionTLS12})
	require.NoError(t, err)
	var jobs sync.WaitGroup
	jobs.Add(1)
	go func() {
		defer jobs.Done()
		for {
			conn, err := s.listener.Accept()
			if err != nil {
				return
			}
			jobs.Add(1)
			go func() { defer jobs.Done(); defer conn.Close(); s.handle(conn) }()
		}
	}()
	t.Cleanup(func() { s.listener.Close(); jobs.Wait() })
	return s
}

func (s *speaker) ad() googlecast.Device {
	return googlecast.Device{ID: receiverID, IdentityKey: receiverID, Name: "Kitchen", Model: "Google Home Mini", Endpoint: s.listener.Addr().String()}
}
func field(dst []byte, id protowire.Number, value []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(dst, id, protowire.BytesType), value)
}
func (s *speaker) handle(conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	challenge, err := googlecast.ReadFrame(conn)
	if err != nil || challenge.Namespace != auth {
		return
	}
	_, _, n := protowire.ConsumeTag(challenge.PayloadBinary)
	if n < 0 {
		return
	}
	body, n := protowire.ConsumeBytes(challenge.PayloadBinary[n:])
	if n < 0 {
		return
	}
	_, _, n = protowire.ConsumeTag(body)
	if n < 0 {
		return
	}
	nonce, n := protowire.ConsumeBytes(body[n:])
	if n < 0 || len(nonce) != 16 {
		return
	}
	digest := sha256.Sum256(append(append([]byte(nil), nonce...), s.tlsCert.Certificate[0]...))
	signature, err := rsa.SignPKCS1v15(rand.Reader, s.key.PrivateKey.(*rsa.PrivateKey), crypto.SHA256, digest[:])
	if err != nil {
		return
	}
	if s.broken.Load() {
		signature[0] ^= 1
	}
	proof := field(nil, 1, signature)
	proof = field(proof, 2, s.key.Certificate[0])
	proof = field(proof, 5, nonce)
	proof = protowire.AppendVarint(protowire.AppendTag(proof, 6, protowire.VarintType), 1)
	if googlecast.WriteFrame(conn, googlecast.Frame{SourceID: "receiver-0", DestinationID: "sender-0", Namespace: auth, PayloadBinary: field(nil, 2, proof)}) != nil {
		return
	}

	connect, err := googlecast.ReadFrame(conn)
	if err != nil || connect.Namespace != "urn:x-cast:com.google.cast.tp.connection" {
		return
	}
	s.connects.Add(1)
	request, err := googlecast.ReadFrame(conn)
	if err != nil || request.Namespace != receiver {
		return
	}
	var in struct {
		Type   string `json:"type"`
		ID     uint64 `json:"requestId"`
		Volume struct {
			Muted bool `json:"muted"`
		} `json:"volume"`
	}
	if json.Unmarshal([]byte(request.PayloadUTF8), &in) != nil || in.ID == 0 {
		return
	}
	switch in.Type {
	case "GET_STATUS":
		s.reads.Add(1)
	case "SET_VOLUME":
		s.writes.Add(1)
		s.muted.Store(in.Volume.Muted)
	default:
		s.writes.Add(1)
		return
	}
	reply := func(id uint64, kind string, muted bool) error {
		data, _ := json.Marshal(map[string]any{"type": kind, "requestId": id, "status": map[string]any{"volume": map[string]any{"level": .4, "muted": muted}}})
		return googlecast.WriteFrame(conn, googlecast.Frame{SourceID: "receiver-0", DestinationID: "sender-0", Namespace: receiver, PayloadUTF8: string(data)})
	}
	// Cast broadcasts do not acknowledge the request on this channel.
	if reply(0, "RECEIVER_STATUS", !s.muted.Load()) != nil {
		return
	}
	if s.rejectStatus.Load() {
		_ = reply(in.ID, "INVALID_REQUEST", false)
		return
	}
	_ = reply(in.ID, "RECEIVER_STATUS", s.muted.Load())
}

func TestCastRetainedSpeakerReconnect(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	lan := &network{}
	start := func() *control.Service {
		svc, err := control.NewWithDB(registry.New(googlecast.New(googlecast.WithDiscovery(lan))), db)
		require.NoError(t, err)
		return svc
	}
	deviceKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	speakerKey := certificate(t, deviceKey)
	first := serveSpeaker(t, speakerKey)
	lan.advertised = []googlecast.Device{first.ad()}
	svc := start()
	services, err := svc.DiscoverLAN(ctx)
	require.NoError(t, err)
	require.Len(t, services, 1)
	require.False(t, services[0].PairingAvailable)
	require.Zero(t, first.connects.Load())
	rows, err := svc.DiscoverDevices(ctx, "google-tv", targetID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Empty(t, rows[0].Transports[0].CastPeerSHA256, "the receiver fingerprint is local")
	var pin string
	require.NoError(t, db.QueryRow("SELECT json_extract(profile_json, '$.cast_peer_sha256') FROM device_control_transport_profiles WHERE device_id=?", targetID).Scan(&pin))
	require.Len(t, pin, 64)
	require.Equal(t, int32(1), first.reads.Load())
	require.Zero(t, first.writes.Load())
	require.NoError(t, svc.QuiesceObservers(ctx))

	// Restart without multicast. The saved receiver proves its own key.
	lan.advertised = nil
	svc = start()
	before := lan.browses.Load()
	device, err := svc.ReconnectDevice(ctx, targetID)
	require.NoError(t, err)
	require.Equal(t, "Kitchen", device.Name)
	require.Equal(t, before, lan.browses.Load())
	state, err := svc.ReadDeviceStateOnTransport(ctx, targetID, "cast")
	require.NoError(t, err)
	require.Equal(t, false, state.Properties["muted"].Value)
	require.Equal(t, before, lan.browses.Load())
	require.Zero(t, first.writes.Load())

	// Simultaneous state reads use independent channels with the same proof.
	results := make(chan error, 4)
	for range cap(results) {
		go func() { _, err := svc.ReadDeviceStateOnTransport(ctx, targetID, "cast"); results <- err }()
	}
	for range cap(results) {
		require.NoError(t, <-results)
	}
	require.Equal(t, before, lan.browses.Load())
	watch, err := svc.WatchDevice(targetID, 8)
	require.NoError(t, err)
	select {
	case event := <-watch.Events:
		require.Equal(t, "google-cast", event.Transport)
	case <-time.After(2 * time.Second):
		t.Fatal("no receiver status event")
	}
	watch.Cancel()
	require.Equal(t, before, lan.browses.Load())
	held, err := svc.ClaimNativeSurface(ctx, targetID, "operator", "")
	require.NoError(t, err)
	// A wrong signature must take the saved route offline immediately.
	first.broken.Store(true)
	_, err = svc.ActuateNativeSurface(ctx, targetID, "operator", held.LeaseToken, control.DirectActuation{Media: "mute", Value: true, Transport: "cast"})
	require.Error(t, err)
	require.Zero(t, first.writes.Load())
	_, err = svc.Release(held.ControlID)
	require.NoError(t, err)
	_, err = svc.ReconnectDevice(ctx, targetID)
	require.Error(t, err)
	offline, err := svc.NativeSurface(ctx, targetID, "operator")
	require.NoError(t, err)
	require.False(t, offline.CanControl)
	// A different receiver advertising the exact same TXT identity cannot
	// replace a trusted device, even through the explicit Add route.
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	other := serveSpeaker(t, certificate(t, otherKey))
	lan.advertised = []googlecast.Device{other.ad()}
	_, err = svc.DiscoverDevices(ctx, "google-tv", targetID)
	require.Error(t, err)
	require.Zero(t, other.connects.Load())
	// The original key may now prove a new TLS certificate and IP:port.
	next := serveSpeaker(t, speakerKey)
	lan.advertised = []googlecast.Device{next.ad()}
	next.rejectStatus.Store(true)
	_, err = svc.ReconnectDevice(ctx, targetID)
	require.Error(t, err)
	next.rejectStatus.Store(false)
	device, err = svc.ReconnectDevice(ctx, targetID)
	require.NoError(t, err)
	require.Equal(t, next.ad().Endpoint, device.Endpoint)
	require.Len(t, svc.StoredDevices(), 1)
	require.Zero(t, next.writes.Load())

	claim, err := svc.ClaimNativeSurface(ctx, targetID, "operator", "")
	require.NoError(t, err)
	cmd := control.DirectActuation{Media: "mute", Value: true, Transport: "cast"}
	_, err = svc.ActuateNativeSurface(ctx, targetID, "operator", "invalid", cmd)
	require.Error(t, err)
	require.Zero(t, next.writes.Load())
	_, err = svc.ActuateNativeSurface(ctx, targetID, "operator", claim.LeaseToken, cmd)
	require.NoError(t, err)
	require.Equal(t, int32(1), next.writes.Load())
	require.True(t, next.muted.Load())
	_, err = svc.Release(claim.ControlID)
	require.NoError(t, err)
	require.NoError(t, svc.QuiesceObservers(ctx))
}

func TestCastUpgradeRequiresExactIdentityAndDurableProof(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	current := serveSpeaker(t, certificate(t, key))
	lan := &network{}
	store := registry.New(googlecast.New(googlecast.WithDiscovery(lan)))
	initial, err := control.NewWithDB(store, db)
	require.NoError(t, err)
	require.NoError(t, initial.QuiesceObservers(ctx))
	// A retained pre-upgrade row can contain no signing key. An old
	// endpoint without a new matching Cast ID cannot take over this row.
	_, err = db.Exec(`INSERT INTO device_control_transport_profiles
       (device_id,serial,strategy_id,transport,endpoint,updated_at,profile_json)
       VALUES (?,?,'google-cast','cast',?,'2026-01-01T00:00:00Z','{}')`,
		targetID, receiverID, current.ad().Endpoint)
	require.NoError(t, err)
	svc, err := control.NewWithDB(store, db)
	require.NoError(t, err)
	defer svc.QuiesceObservers(ctx)
	wrong := current.ad()
	wrong.ID = "different"
	wrong.IdentityKey = wrong.ID
	lan.advertised = []googlecast.Device{wrong}
	_, err = svc.ReconnectDevice(ctx, targetID)
	require.Error(t, err)
	require.Zero(t, current.connects.Load())
	// Both forms of the same receiver UUID must preserve the saved ID.
	matching := current.ad()
	matching.ID = "C4B94CD6-16A2-44DD-B9CA-C13447281816"
	matching.IdentityKey = matching.ID
	lan.advertised = []googlecast.Device{matching}
	_, err = db.Exec(`CREATE TRIGGER refuse_pin BEFORE UPDATE ON device_control_transport_profiles
        BEGIN SELECT RAISE(FAIL,'store unavailable'); END`)
	require.NoError(t, err)
	_, err = svc.ReconnectDevice(ctx, targetID)
	require.Error(t, err)
	stale, err := svc.NativeSurface(ctx, targetID, "owner")
	require.NoError(t, err)
	require.False(t, stale.CanControl, "a failed migration must never publish an unretained trust decision")
	_, err = db.Exec("DROP TRIGGER refuse_pin")
	require.NoError(t, err)
	saved, err := svc.ReconnectDevice(ctx, targetID)
	require.NoError(t, err)
	require.Equal(t, targetID, saved.ID)
	require.Len(t, svc.StoredDevices(), 1)
	lan.advertised = nil
	_, err = svc.ReconnectDevice(ctx, targetID)
	require.NoError(t, err)
	require.Zero(t, current.writes.Load())
}
