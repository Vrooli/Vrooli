package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type contractStreaming struct{}

func (contractStreaming) NewStream() (STTStream, error) { return contractStream{}, nil }
func (contractStreaming) Close()                        {}
func (contractStreaming) CompositionSHA256() string     { return "contract-fixture-digest" }

type contractStream struct{}

func (contractStream) AcceptPCM(context.Context, []byte) ([]STTEvent, error) {
	return []STTEvent{{Text: "hello"}}, nil
}
func (contractStream) Finish(context.Context) ([]STTEvent, error) {
	// The sentinel suffix represents words emitted only by Finish after the
	// client's end control message. Keeping the earlier partial deliberately
	// shorter catches adapters that stop forwarding the final segment early.
	return []STTEvent{{Text: "hello world final suffix", Final: true, EndSample: 16000}}, nil
}
func (contractStream) Close() {}

func TestStreamingWebSocketContract(t *testing.T) {
	engine := limitStreaming(contractStreaming{}, 1)
	server := httptest.NewServer(newHandlerWithEncoderAndStreaming(fakeTTS{}, fakeEncoder{}, engine))
	defer server.Close()
	conn, reader := openStreamingSocket(t, server.URL, `{"type":"start","sample_rate":16000,"language":"en","composition_sha256":"contract-fixture-digest"}`)
	if got := readJSONFrame(t, reader); !strings.Contains(got, `"type":"ready"`) || !strings.Contains(got, `"composition_sha256":"contract-fixture-digest"`) {
		t.Fatalf("ready = %s", got)
	}
	// Match the producer's eight outstanding PCM messages with an immediate
	// explicit End. All eight must be acknowledged before the final segment.
	for range 8 {
		writeMaskedFrame(t, conn, 0x2, []byte{0, 0})
	}
	writeMaskedFrame(t, conn, 0x1, []byte(`{"type":"end"}`))
	for i := 1; i <= 8; i++ {
		if got := readJSONFrame(t, reader); !strings.Contains(got, `"type":"partial"`) {
			t.Fatalf("partial = %s", got)
		}
		if got := readJSONFrame(t, reader); got != fmt.Sprintf(`{"type":"processed","processed_batches":%d}`, i) {
			t.Fatalf("processed batch %d = %s", i, got)
		}
	}
	segment := readJSONFrame(t, reader)
	if !strings.Contains(segment, `"type":"segment"`) {
		t.Fatalf("segment = %s", segment)
	}
	var final struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(segment), &final); err != nil {
		t.Fatalf("decode final segment %q: %v", segment, err)
	}
	if !strings.HasSuffix(final.Text, "final suffix") {
		t.Fatalf("final segment text %q lost its final suffix", final.Text)
	}
	if got := readJSONFrame(t, reader); !strings.Contains(got, `"type":"done"`) {
		t.Fatalf("done = %s", got)
	}
}

type blockedStream struct {
	contractStream
	testDone <-chan struct{}
	started  chan struct{}
}

func (s *blockedStream) AcceptPCM(ctx context.Context, _ []byte) ([]STTEvent, error) {
	close(s.started)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.testDone:
		return nil, context.Canceled
	}
}

type disconnectFixture struct {
	contractStreaming
	next STTStream
}

func (f *disconnectFixture) NewStream() (STTStream, error) {
	if f.next == nil {
		return f.contractStreaming.NewStream()
	}
	stream := f.next
	f.next = nil
	return stream, nil
}

func TestWebSocketDisconnectCancelsInFlightBatch(t *testing.T) {
	testCtx, stopTest := context.WithCancel(context.Background())
	defer stopTest()
	blocked := &blockedStream{testDone: testCtx.Done(), started: make(chan struct{})}
	engine := limitStreaming(&disconnectFixture{next: blocked}, 1)
	handler := newHandlerWithEncoderAndStreaming(nil, fakeEncoder{}, engine)
	firstDone := make(chan struct{})
	var doneOnce sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r)
		doneOnce.Do(func() { close(firstDone) })
	}))
	defer server.Close()

	start := `{"type":"start","sample_rate":16000}`
	conn, reader := openStreamingSocket(t, server.URL, start)
	if ready := readJSONFrame(t, reader); !strings.Contains(ready, `"type":"ready"`) {
		t.Fatalf("ready = %s", ready)
	}
	writeMaskedFrame(t, conn, 0x2, []byte{0, 0})
	select {
	case <-blocked.started:
	case <-time.After(3 * time.Second):
		t.Fatal("batch did not enter the decoder")
	}
	for range 7 {
		writeMaskedFrame(t, conn, 0x2, []byte{0, 0})
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstDone:
	case <-time.After(3 * time.Second):
		t.Fatal("disconnect did not stop the in-flight decoder")
	}
	second, secondReader := openStreamingSocket(t, server.URL, start)
	if ready := readJSONFrame(t, secondReader); !strings.Contains(ready, `"type":"ready"`) {
		t.Fatalf("next request did not acquire the slot: %s", ready)
	}
	writeMaskedFrame(t, second, 0x1, []byte(`{"type":"end"}`))
	if segment := readJSONFrame(t, secondReader); !strings.Contains(segment, `"type":"segment"`) {
		t.Fatalf("next request final segment = %s", segment)
	}
	if done := readJSONFrame(t, secondReader); done != `{"type":"done"}` {
		t.Fatalf("next request terminal = %s", done)
	}
}

func openStreamingSocket(t *testing.T, url, start string) (net.Conn, *bufio.Reader) {
	t.Helper()
	addr := strings.TrimPrefix(url, "http://")
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	if _, err := fmt.Fprintf(conn, "GET /v1/stream HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n", addr); err != nil {
		t.Fatal(err)
	}
	if handshake, err := readUntilHeaderEnd(reader); err != nil || !strings.HasPrefix(handshake, "HTTP/1.1 101") {
		t.Fatalf("websocket handshake = %q, err = %v", handshake, err)
	}
	writeMaskedFrame(t, conn, 0x1, []byte(start))
	return conn, reader
}

func readUntilHeaderEnd(r *bufio.Reader) (string, error) {
	var data []byte
	for {
		line, err := r.ReadBytes('\n')
		data = append(data, line...)
		if err != nil {
			return "", err
		}
		if len(data) >= 4 && string(data[len(data)-4:]) == "\r\n\r\n" {
			return string(data), nil
		}
	}
}

func writeMaskedFrame(t *testing.T, conn net.Conn, opcode byte, payload []byte) {
	t.Helper()
	mask := [4]byte{1, 2, 3, 4}
	frame := []byte{0x80 | opcode}
	switch {
	case len(payload) < 126:
		frame = append(frame, byte(0x80|len(payload)))
	case len(payload) <= 0xffff:
		frame = append(frame, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	default:
		t.Fatal("test payload is too large")
	}
	frame = append(frame, mask[:]...)
	for i, value := range payload {
		frame = append(frame, value^mask[i%4])
	}
	if _, err := conn.Write(frame); err != nil {
		t.Fatal(err)
	}
}

func readJSONFrame(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	first, err := r.ReadByte()
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.ReadByte()
	if err != nil {
		t.Fatal(err)
	}
	if first&0x0f != 0x1 || second&0x80 != 0 {
		t.Fatalf("unexpected server frame: %#x %#x", first, second)
	}
	length := int(second & 0x7f)
	if length == 126 {
		var extended [2]byte
		_, err = io.ReadFull(r, extended[:])
		length = int(binary.BigEndian.Uint16(extended[:]))
	}
	if err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		t.Fatal(err)
	}
	return string(payload)
}
