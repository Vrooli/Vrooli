package androidtvremote

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
)

func TestControllerDisconnectWatcherRespondsToPingAndReportsSocketClose(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	client := &wireClient{conn: clientConn}
	result := make(chan error, 1)
	go func() { result <- client.WaitDisconnect(context.Background()) }()
	pingRequest := appendBytes(nil, 8, appendVarint(nil, 1, 42))
	writeDone := make(chan error, 1)
	go func() { writeDone <- writeFrame(context.Background(), serverConn, pingRequest) }()
	readCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	response, err := readFrame(readCtx, serverConn)
	require.NoError(t, err)
	require.NoError(t, <-writeDone)
	responseValue, ok := bytesField(response, 9)
	require.True(t, ok)
	value, ok := varintField(responseValue, 1)
	require.True(t, ok)
	require.Equal(t, uint64(42), value)
	require.NoError(t, serverConn.Close())
	require.ErrorContains(t, <-result, "connection lost")
	require.Nil(t, client.conn)
}

func TestControllerDisconnectWatcherReturnsOnContextCancellation(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer serverConn.Close()
	client := &wireClient{conn: clientConn}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- client.WaitDisconnect(ctx) }()
	time.Sleep(5 * time.Millisecond)
	cancel()
	require.ErrorIs(t, <-result, context.Canceled)
}

func TestRemoteKeyDirectionsEncodeShortStartAndEnd(t *testing.T) {
	for _, tc := range []struct {
		direction uint64
		want      uint64
	}{{1, 1}, {2, 2}, {3, 3}} {
		payload := remoteKeyMessageWithDirection(19, tc.direction)
		nested, ok := bytesField(payload, 10)
		require.True(t, ok)
		code, ok := varintField(nested, 1)
		require.True(t, ok)
		require.Equal(t, uint64(19), code)
		direction, ok := varintField(nested, 2)
		require.True(t, ok)
		require.Equal(t, tc.want, direction)
	}
}

func testServerCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	now := time.Now().UTC()
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "fixture-tv"},
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}, &x509.Certificate{
		SerialNumber: big.NewInt(2), NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
	}, &key.PublicKey, key)
	require.NoError(t, err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	pair, err := tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	require.NoError(t, err)
	return pair
}

func TestRemoteWireClientCompletesTLSConfigurationAndSendsKey(t *testing.T) {
	bundle, _ /* client cert */, err := newCertificateBundle()
	require.NoError(t, err)
	serverCertificate := testServerCertificate(t)
	peer, err := x509.ParseCertificate(serverCertificate.Certificate[0])
	require.NoError(t, err)
	pin := sha256.Sum256(peer.RawSubjectPublicKeyInfo)
	bundle.PeerKeySHA256 = hex.EncodeToString(pin[:])
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{serverCertificate}, ClientAuth: tls.RequireAnyClientCert})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	serverDone := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverDone <- acceptErr
			return
		}
		defer conn.Close()
		tlsConn := conn.(*tls.Conn)
		if err := tlsConn.Handshake(); err != nil {
			serverDone <- err
			return
		}
		ctx := context.Background()
		if err := writeFrame(ctx, tlsConn, remoteConfigureMessage()); err != nil {
			serverDone <- err
			return
		}
		frame, readErr := readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 1) {
			serverDone <- fmt.Errorf("first client frame was not remote configuration: %v", readErr)
			return
		}
		if err := writeFrame(ctx, tlsConn, remoteSetActiveMessage(androidTVActiveFeatures)); err != nil {
			serverDone <- err
			return
		}
		frame, readErr = readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 2) {
			serverDone <- fmt.Errorf("second client frame was not remote activation: %v", readErr)
			return
		}
		// The TV can announce RemoteStart before Android adds the input
		// device. A key received in that gap is silently dropped.
		started := time.Now()
		if err := writeFrame(ctx, tlsConn, remoteStartMessage(true)); err != nil {
			serverDone <- err
			return
		}
		frame, readErr = readFrame(ctx, tlsConn)
		if readErr != nil || !bytes.Equal(frame, []byte{0x52, 0x04, 0x08, 0x17, 0x10, 0x03}) {
			serverDone <- fmt.Errorf("third client frame was not key injection: %v", readErr)
			return
		}
		if elapsed := time.Since(started); elapsed < 120*time.Millisecond {
			serverDone <- fmt.Errorf("first DPAD_CENTER arrived before input registration (%s after RemoteStart)", elapsed)
			return
		}
		serverDone <- nil
	}()

	client, err := newWireClient(listener.Addr().String(), bundle)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, client.Key(ctx, "DPAD_CENTER"))
	require.NoError(t, <-serverDone)
}

func TestPinnedRemoteRejectsReplacedPeerBeforeSendingAKey(t *testing.T) {
	bundle, _, err := newCertificateBundle()
	require.NoError(t, err)
	original, err := x509.ParseCertificate(testServerCertificate(t).Certificate[0])
	require.NoError(t, err)
	pin := sha256.Sum256(original.RawSubjectPublicKeyInfo)
	bundle.PeerKeySHA256 = hex.EncodeToString(pin[:])

	replacement := testServerCertificate(t)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{replacement}, ClientAuth: tls.RequireAnyClientCert})
	require.NoError(t, err)
	defer listener.Close()
	serverDone := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		serverDone <- conn.(*tls.Conn).Handshake()
	}()

	client, err := newWireClient(listener.Addr().String(), bundle)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.ErrorContains(t, client.Key(ctx, "DPAD_CENTER"), "peer key changed")
	require.Error(t, <-serverDone, "a different peer must fail the TLS handshake")
}

func TestMediaKeyCodeMapsRemoteActionsAndVolumeChanges(t *testing.T) {
	for _, test := range []struct {
		name    string
		command strategy.MediaCommand
		want    uint64
	}{
		{name: "play", command: strategy.MediaCommand{Action: "play"}, want: 126},
		{name: "pause", command: strategy.MediaCommand{Action: "pause"}, want: 127},
		{name: "volume up", command: strategy.MediaCommand{Action: "volume", Value: "up"}, want: 24},
		{name: "volume down", command: strategy.MediaCommand{Action: "volume-down"}, want: 25},
		{name: "mute", command: strategy.MediaCommand{Action: "volume", Value: "mute"}, want: 164},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, ok := mediaKeyCode(test.command)
			require.True(t, ok)
			require.Equal(t, test.want, got)
		})
	}

	_, ok := mediaKeyCode(strategy.MediaCommand{Action: "volume", Value: 0.5})
	require.False(t, ok, "Android TV Remote exposes relative volume keys, not an absolute volume level")
}

func TestRemoteWireClientRequiresVolumeChangeWitness(t *testing.T) {
	bundle, _, err := newCertificateBundle()
	require.NoError(t, err)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{testServerCertificate(t)}, ClientAuth: tls.RequireAnyClientCert})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	serverDone := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverDone <- acceptErr
			return
		}
		defer conn.Close()
		tlsConn := conn.(*tls.Conn)
		if err := tlsConn.Handshake(); err != nil {
			serverDone <- err
			return
		}
		ctx := context.Background()
		if err := writeFrame(ctx, tlsConn, remoteConfigureMessage()); err != nil {
			serverDone <- err
			return
		}
		frame, readErr := readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 1) {
			serverDone <- fmt.Errorf("first client frame was not remote configuration: %v", readErr)
			return
		}
		if err := writeFrame(ctx, tlsConn, remoteSetActiveMessage(androidTVActiveFeatures)); err != nil {
			serverDone <- err
			return
		}
		frame, readErr = readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 2) {
			serverDone <- fmt.Errorf("second client frame was not remote activation: %v", readErr)
			return
		}
		if err := writeFrame(ctx, tlsConn, remoteStartMessage(true)); err != nil {
			serverDone <- err
			return
		}
		frame, readErr = readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 10) {
			serverDone <- fmt.Errorf("client frame was not key injection: %v", readErr)
			return
		}
		nested := appendVarint(nil, 6, 100)
		nested = appendVarint(nested, 7, 20)
		serverDone <- writeFrame(ctx, tlsConn, appendBytes(nil, 50, nested))
	}()

	client, err := newWireClient(listener.Addr().String(), bundle)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, client.Media(ctx, strategy.MediaCommand{Action: "volume-down"}))
	require.NoError(t, <-serverDone)
}

func TestRemoteWireClientDoesNotRequirePostKeyVolumeEvent(t *testing.T) {
	bundle, _, err := newCertificateBundle()
	require.NoError(t, err)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{testServerCertificate(t)}, ClientAuth: tls.RequireAnyClientCert})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	release := make(chan struct{})
	serverDone := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverDone <- acceptErr
			return
		}
		defer conn.Close()
		tlsConn := conn.(*tls.Conn)
		if err := tlsConn.Handshake(); err != nil {
			serverDone <- err
			return
		}
		ctx := context.Background()
		if err := writeFrame(ctx, tlsConn, remoteConfigureMessage()); err != nil {
			serverDone <- err
			return
		}
		frame, readErr := readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 1) {
			serverDone <- fmt.Errorf("first client frame was not remote configuration: %v", readErr)
			return
		}
		if err := writeFrame(ctx, tlsConn, remoteSetActiveMessage(androidTVActiveFeatures)); err != nil {
			serverDone <- err
			return
		}
		frame, readErr = readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 2) {
			serverDone <- fmt.Errorf("second client frame was not remote activation: %v", readErr)
			return
		}
		if err := writeFrame(ctx, tlsConn, remoteStartMessage(true)); err != nil {
			serverDone <- err
			return
		}
		frame, readErr = readFrame(ctx, tlsConn)
		if readErr != nil || !hasBytesField(frame, 10) {
			serverDone <- fmt.Errorf("client frame was not key injection: %v", readErr)
			return
		}
		<-release
		serverDone <- nil
	}()

	client, err := newWireClient(listener.Addr().String(), bundle)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err = client.Media(ctx, strategy.MediaCommand{Action: "volume-down"})
	close(release)
	require.NoError(t, err)
	require.NoError(t, <-serverDone)
}

func TestRemoteWireClientRefreshesVolumeStateAfterCommand(t *testing.T) {
	bundle, _, err := newCertificateBundle()
	require.NoError(t, err)
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{testServerCertificate(t)}, ClientAuth: tls.RequireAnyClientCert})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	release := make(chan struct{})
	keyReceived := make(chan struct{})
	firstClosed := make(chan struct{})
	serverDone := make(chan error, 1)
	go func() {
		for connection := 0; connection < 2; connection++ {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				serverDone <- acceptErr
				return
			}
			tlsConn := conn.(*tls.Conn)
			ctx := context.Background()
			if err := tlsConn.Handshake(); err != nil {
				_ = conn.Close()
				serverDone <- err
				return
			}
			if err := writeFrame(ctx, tlsConn, remoteConfigureMessage()); err != nil {
				_ = conn.Close()
				serverDone <- err
				return
			}
			frame, readErr := readFrame(ctx, tlsConn)
			if readErr != nil || !hasBytesField(frame, 1) {
				_ = conn.Close()
				serverDone <- fmt.Errorf("client frame was not remote configuration: %v", readErr)
				return
			}
			if err := writeFrame(ctx, tlsConn, remoteSetActiveMessage(androidTVActiveFeatures)); err != nil {
				_ = conn.Close()
				serverDone <- err
				return
			}
			frame, readErr = readFrame(ctx, tlsConn)
			if readErr != nil || !hasBytesField(frame, 2) {
				_ = conn.Close()
				serverDone <- fmt.Errorf("client frame was not remote activation: %v", readErr)
				return
			}
			if connection == 0 {
				status := appendVarint(appendVarint(nil, 6, 100), 7, 65)
				if err := writeFrame(ctx, tlsConn, appendBytes(nil, 50, status)); err != nil {
					_ = conn.Close()
					serverDone <- err
					return
				}
			} else {
				status := appendVarint(appendVarint(nil, 6, 100), 7, 20)
				if err := writeFrame(ctx, tlsConn, appendBytes(nil, 50, status)); err != nil {
					_ = conn.Close()
					serverDone <- err
					return
				}
			}
			if err := writeFrame(ctx, tlsConn, remoteStartMessage(true)); err != nil {
				_ = conn.Close()
				serverDone <- err
				return
			}
			if connection == 0 {
				frame, readErr = readFrame(ctx, tlsConn)
				if readErr != nil || !hasBytesField(frame, 10) {
					_ = conn.Close()
					serverDone <- fmt.Errorf("first connection did not receive volume key: %v", readErr)
					return
				}
				close(keyReceived)
			} else {
				<-release
			}
			_ = conn.Close()
			if connection == 0 {
				close(firstClosed)
			}
		}
		serverDone <- nil
	}()

	client, err := newWireClient(listener.Addr().String(), bundle)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, client.Media(ctx, strategy.MediaCommand{Action: "volume-down"}))
	<-keyReceived
	<-firstClosed
	state, err := client.(interface {
		ReadRemoteVolumeState(context.Context) (strategy.DeviceState, error)
	}).ReadRemoteVolumeState(ctx)
	require.NoError(t, err)
	require.InDelta(t, 0.20, state.Properties["volume"].Value, 0.001)
	close(release)
	require.NoError(t, <-serverDone)
}

func TestParseRemoteError(t *testing.T) {
	nested := appendVarint(nil, 1, 1)
	message := appendBytes(nil, 3, nested)
	rejected, ok := parseRemoteError(message)
	require.True(t, ok)
	require.Contains(t, rejected, "protocol error")
}

func TestParseRemoteVolumeStatusNormalizesLevelAndPreservesMute(t *testing.T) {
	tests := []struct {
		name     string
		nested   []byte
		want     float64
		wantMute bool
	}{
		{
			name:     "tv speakers use native volume fields",
			nested:   appendVarint(appendVarint(nil, 1, 25), 2, 8),
			want:     0.32,
			wantMute: true,
		},
		{
			name:     "earc amplifier standby reports amplifier level",
			nested:   appendVarint(appendVarint(appendVarint(appendVarint(appendVarint(nil, 1, 0), 2, 0), 4, 1), 6, 100), 7, 65),
			want:     0.65,
			wantMute: true,
		},
		{
			name:     "earc amplifier on uses native volume fields",
			nested:   appendVarint(appendVarint(appendVarint(appendVarint(appendVarint(nil, 1, 100), 2, 65), 4, 1), 6, 100), 7, 20),
			want:     0.65,
			wantMute: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload := appendBytes(nil, 50, appendVarint(test.nested, 8, 1))
			status, ok := parseRemoteVolumeStatus(payload)
			require.True(t, ok)
			require.True(t, status.levelPresent)
			require.InDelta(t, test.want, status.level, 0.001)
			require.True(t, status.mutedPresent)
			require.Equal(t, test.wantMute, status.muted)
		})
	}
}

func TestRemoteConfigureUsesNegotiatedBasicFeatures(t *testing.T) {
	configure, ok := bytesField(remoteConfigureMessage(), 1)
	require.True(t, ok)
	active, ok := varintField(configure, 1)
	require.True(t, ok)
	require.Equal(t, uint64(611), active)
}

func TestPairingWireClientCompletesFixtureExchangeAndReturnsBundle(t *testing.T) {
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{testServerCertificate(t)}, ClientAuth: tls.RequireAnyClientCert})
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	serverDone := make(chan error, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			serverDone <- acceptErr
			return
		}
		defer conn.Close()
		tlsConn := conn.(*tls.Conn)
		if err := tlsConn.Handshake(); err != nil {
			serverDone <- err
			return
		}
		ctx := context.Background()
		steps := []struct {
			requestField protowire.Number
			response     []byte
		}{
			{requestField: 10, response: pairingEnvelope(11, nil)},
			{requestField: 20, response: pairingEnvelope(20, nil)},
			{requestField: 30, response: pairingEnvelope(31, nil)},
		}
		for _, step := range steps {
			frame, readErr := readFrame(ctx, tlsConn)
			if readErr != nil {
				serverDone <- readErr
				return
			}
			if !hasBytesField(frame, step.requestField) {
				serverDone <- fmt.Errorf("pairing frame missing field %d", step.requestField)
				return
			}
			if err := writeFrame(ctx, tlsConn, step.response); err != nil {
				serverDone <- err
				return
			}
		}
		secretFrame, readErr := readFrame(ctx, tlsConn)
		if readErr != nil {
			serverDone <- readErr
			return
		}
		secret, ok := bytesField(secretFrame, 40)
		if !ok || len(secret) == 0 {
			serverDone <- fmt.Errorf("pairing secret frame missing")
			return
		}
		if err := writeFrame(ctx, tlsConn, pairingEnvelope(41, nil)); err != nil {
			serverDone <- err
			return
		}
		serverDone <- nil
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := (wirePairingClient{}).Begin(ctx, Device{Serial: "fixture-tv", Endpoint: listener.Addr().String()})
	require.NoError(t, err)
	// Begin returns only after the configuration acknowledgement. This is the
	// protocol boundary at which a real television displays its PIN.
	wireSession, ok := session.(*wirePairingSession)
	require.True(t, ok)
	serverCertificate := wireSession.conn.ConnectionState().PeerCertificates[0]
	code := fixturePairingCode(t, wireSession.clientCertificate, serverCertificate)
	bundleBytes, err := session.Complete(ctx, code)
	require.NoError(t, err)
	require.NoError(t, session.Close())
	require.NoError(t, err)
	bundle, err := decodeCertificateBundle(bundleBytes)
	require.NoError(t, err)
	pin := sha256.Sum256(serverCertificate.RawSubjectPublicKeyInfo)
	require.Equal(t, hex.EncodeToString(pin[:]), bundle.PeerKeySHA256)
	_, err = tls.X509KeyPair([]byte(bundle.Certificate), []byte(bundle.PrivateKey))
	require.NoError(t, err)
	require.NoError(t, <-serverDone)
}

func TestPairingSecretUsesChecksumAndLastFourHexCharacters(t *testing.T) {
	_, client, err := newCertificateBundle()
	require.NoError(t, err)
	server := testServerCertificate(t)
	serverCert, err := x509.ParseCertificate(server.Certificate[0])
	require.NoError(t, err)
	code := fixturePairingCode(t, client, serverCert)
	got, err := pairingSecret(client, tls.ConnectionState{PeerCertificates: []*x509.Certificate{serverCert}}, code)
	require.NoError(t, err)
	require.Equal(t, code[:2], fmt.Sprintf("%02X", got[0]))
	require.Len(t, got, sha256.Size)
}

func fixturePairingCode(t *testing.T, client tls.Certificate, server *x509.Certificate) string {
	t.Helper()
	clientCert, err := x509.ParseCertificate(client.Certificate[0])
	require.NoError(t, err)
	clientRSA := clientCert.PublicKey.(*rsa.PublicKey)
	serverRSA := server.PublicKey.(*rsa.PublicKey)
	for suffix := 0; suffix <= 0xffff; suffix++ {
		tail := fmt.Sprintf("%04X", suffix)
		hash := sha256.New()
		_, _ = hash.Write(clientRSA.N.Bytes())
		_, _ = hash.Write(big.NewInt(int64(clientRSA.E)).Bytes())
		_, _ = hash.Write(serverRSA.N.Bytes())
		_, _ = hash.Write(big.NewInt(int64(serverRSA.E)).Bytes())
		tailBytes, decodeErr := hex.DecodeString(tail)
		require.NoError(t, decodeErr)
		_, _ = hash.Write(tailBytes)
		digest := hash.Sum(nil)
		code := fmt.Sprintf("%02X%s", digest[0], tail)
		if _, pairingErr := pairingSecret(client, tls.ConnectionState{PeerCertificates: []*x509.Certificate{server}}, code); pairingErr == nil {
			return code
		}
	}
	t.Fatal("could not construct a valid fixture pairing code")
	return ""
}

func TestRemoteVolumeReadExitsOnPeerDisconnect(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	done := make(chan struct{})
	close(done)
	client := &wireClient{conn: left, readerDone: done, volumeChanged: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := client.ReadRemoteVolumeState(ctx)
	require.ErrorContains(t, err, "disconnected")
}
