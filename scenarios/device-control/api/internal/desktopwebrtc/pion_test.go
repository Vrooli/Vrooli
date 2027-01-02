package desktopwebrtc

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
)

func TestCloseKeepsPriorPeerCloseFailureVisible(t *testing.T) {
	want := errors.New("peer close failed")
	peer := &PionPeer{closed: true, closeErr: want}
	if err := peer.Close(); !errors.Is(err, want) {
		t.Fatalf("repeated Close() error = %v, want %v", err, want)
	}
}

func TestConcurrentCloseWaitsForPeerCloseResult(t *testing.T) {
	want := errors.New("peer close failed")
	entered, release := make(chan struct{}), make(chan struct{})
	peer := &PionPeer{closePeerFn: func() error {
		close(entered)
		<-release
		return want
	}}
	first := make(chan error, 1)
	go func() { first <- peer.Close() }()
	<-entered
	second := make(chan error, 1)
	go func() { second <- peer.Close() }()
	select {
	case err := <-second:
		t.Fatalf("concurrent Close returned before peer close finished: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if err := <-first; !errors.Is(err, want) {
		t.Fatalf("first Close() error = %v, want %v", err, want)
	}
	if err := <-second; !errors.Is(err, want) {
		t.Fatalf("concurrent Close() error = %v, want %v", err, want)
	}
}

func TestCloseWaitsForRegisteredDrainWorkers(t *testing.T) {
	peer := &PionPeer{}
	peer.workers.Add(1)
	workerDone := make(chan struct{})
	go func() {
		defer peer.workers.Done()
		<-workerDone
	}()
	closed := make(chan error, 1)
	go func() { closed <- peer.Close() }()
	select {
	case err := <-closed:
		t.Fatalf("Close returned before drain worker exited: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(workerDone)
	if err := <-closed; err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestPionPeerCreatesVP8AndReliableLanes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	peer, err := NewPionPeer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if peer.video == nil || peer.control == nil || peer.data == nil {
		t.Fatalf("peer lanes not initialized: %+v", peer)
	}
	if err := peer.AddVP8Sample(ctx, []byte{0x10, 0x00, 0x00}, 0); err != nil {
		t.Fatal(err)
	}
	if err := peer.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPionPeerReportsBoundedTransportCounters(t *testing.T) {
	peer, err := NewPionPeer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.controlQueue.Close()
	peer.dataQueue.Close()
	if err := peer.WriteControl([]byte("control")); err == nil {
		t.Fatal("closed control lane accepted a message")
	}
	if err := peer.WriteData([]byte("data")); err == nil {
		t.Fatal("closed data lane accepted a message")
	}
	stats := peer.Stats()
	if stats.GetControlMessagesRejected() != 1 || stats.GetDataMessagesRejected() != 1 {
		t.Fatalf("stats=%v", stats)
	}
}

func TestPionPeerNotifiesOwnerWhenBrowserClosesPeer(t *testing.T) {
	peer, err := NewPionPeer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	failed := make(chan struct{})
	peer.setSessionHandlers(nil, func() { close(failed) })
	if err := peer.pc.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-failed:
	case <-time.After(time.Second):
		t.Fatal("peer close did not notify the owner")
	}
}

func TestPionPeerAnswersBrowserOffer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	companion, err := NewPionPeer(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer companion.Close()

	api := webrtc.NewAPI()
	browser, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	if _, err := browser.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-webrtc.GatheringCompletePromise(browser):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	local := browser.LocalDescription()
	if local == nil {
		t.Fatal("browser offer was not gathered")
	}
	answer, err := companion.Answer(ctx, *local)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Type != webrtc.SDPTypeAnswer || answer.SDP == "" {
		t.Fatalf("invalid companion answer: %+v", answer)
	}
}

func TestPionPeerDispatchesDataMessages(t *testing.T) {
	// This test performs a real local ICE and SCTP handshake. Keep the timeout
	// aligned with the manager-level data-channel integration test below.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	received := make(chan string, 1)
	settings := loopbackSettings(t)
	companion, err := newPionPeerWithSettings(ctx, webrtc.Configuration{}, func(label string, payload []byte) {
		if label == "data" {
			received <- string(payload)
		}
	}, &settings)
	if err != nil {
		t.Fatal(err)
	}
	defer companion.Close()

	browser, err := webrtc.NewAPI(webrtc.WithSettingEngine(settings)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	browser.OnDataChannel(func(channel *webrtc.DataChannel) {
		if channel.Label() == "data" {
			channel.OnOpen(func() { _ = channel.SendText("data-lane-message") })
		}
	})
	if _, err := browser.CreateDataChannel("browser-init", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		t.Fatal(err)
	}
	offer, err := browser.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-webrtc.GatheringCompletePromise(browser):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	local := browser.LocalDescription()
	if local == nil {
		t.Fatal("browser offer was not gathered")
	}
	answer, err := companion.Answer(ctx, *local)
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.SetRemoteDescription(answer); err != nil {
		t.Fatal(err)
	}
	select {
	case payload := <-received:
		if payload != "data-lane-message" {
			t.Fatalf("payload=%q", payload)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func loopbackSettings(t *testing.T) webrtc.SettingEngine {
	t.Helper()
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	loopback := make(map[string]bool)
	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback != 0 && iface.Flags&net.FlagUp != 0 {
			loopback[iface.Name] = true
		}
	}
	if len(loopback) == 0 {
		t.Skip("no active loopback interface")
	}
	settings := webrtc.SettingEngine{}
	settings.SetIncludeLoopbackCandidate(true)
	settings.SetInterfaceFilter(func(name string) bool { return loopback[name] })
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	return settings
}
