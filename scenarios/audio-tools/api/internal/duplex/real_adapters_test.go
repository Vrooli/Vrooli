package duplex

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestStreamingSTTRecognizerStreamsFramesAndCollectsSegments(t *testing.T) {
	var mu sync.Mutex
	received := 0
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var start map[string]any
		_, data, err := conn.ReadMessage()
		if err != nil || json.Unmarshal(data, &start) != nil || start["type"] != "start" || start["sample_rate"] != float64(16000) {
			return
		}
		_ = conn.WriteJSON(map[string]any{"type": "ready", "sample_rate": 16000, "encoding": "s16le", "channels": 1})
		for {
			mt, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if mt == websocket.TextMessage {
				var ctrl map[string]any
				if json.Unmarshal(data, &ctrl) == nil && ctrl["type"] == "end" {
					_ = conn.WriteJSON(map[string]any{"type": "segment", "text": "hello world"})
					_ = conn.WriteJSON(map[string]any{"type": "done"})
					return
				}
				continue
			}
			mu.Lock()
			received++
			n := received
			mu.Unlock()
			if n == 2 {
				_ = conn.WriteJSON(map[string]any{"type": "partial", "text": "hello"})
			}
			_ = conn.WriteJSON(map[string]any{"type": "processed", "processed_batches": n})
		}
	}))
	defer srv.Close()
	rec, err := NewStreamingSTTRecognizer(StreamingSTTConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := rec.Start(context.Background(), Request{Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	frame := make([]byte, 640)
	for i := 0; i < 3; i++ {
		if err := sess.Accept(frame); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && sess.Partial() != "hello" {
		time.Sleep(5 * time.Millisecond)
	}
	if got := sess.Partial(); got != "hello" {
		t.Fatalf("partial = %q, want hello", got)
	}
	text, err := sess.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if text != "hello world" {
		t.Fatalf("finish = %q, want hello world", text)
	}
	mu.Lock()
	defer mu.Unlock()
	if received != 3 {
		t.Fatalf("received frames = %d, want 3", received)
	}
}

func TestStreamingSTTRecognizerRejectsServerErrorBeforeReady(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "error", "message": "model not loaded"})
	}))
	defer srv.Close()
	rec, err := NewStreamingSTTRecognizer(StreamingSTTConfig{BaseURL: srv.URL, ReadyTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Start(context.Background(), Request{}); err == nil || !strings.Contains(err.Error(), "model not loaded") {
		t.Fatalf("start error = %v, want model not loaded", err)
	}
}

func TestKokoroStreamingSynthesizerFramesPCM(t *testing.T) {
	const frameBytes = 24000 / 1000 * 20 * 2
	total := frameBytes*3 + 100 // 3 full frames + short tail (even)
	payload := make([]byte, total)
	for i := 0; i+1 < len(payload); i += 2 {
		binary.LittleEndian.PutUint16(payload[i:i+2], uint16(int16(i%30000)))
	}
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" || r.Method != http.MethodPost {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "audio/pcm")
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write(payload[:frameBytes])
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = w.Write(payload[frameBytes:])
	}))
	defer srv.Close()
	syn, err := NewKokoroStreamingSynthesizer(KokoroTTSConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := syn.Start(context.Background(), Request{Voice: "voice.masculine.warm"}, "hello there")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var frames int
	var totalRead int
	for {
		frame, ok, err := stream.Next(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		frames++
		totalRead += len(frame)
		if len(frame) != frameBytes && frames < 4 {
			t.Fatalf("frame %d bytes = %d, want %d", frames, len(frame), frameBytes)
		}
	}
	if frames != 4 || totalRead != total {
		t.Fatalf("frames=%d total=%d, want 4/%d", frames, totalRead, total)
	}
	if gotBody["model"] != "kokoro" || gotBody["input"] != "hello there" || gotBody["response_format"] != "pcm" || gotBody["stream"] != true {
		t.Fatalf("request body = %#v", gotBody)
	}
	if gotBody["voice"] != "am_adam" {
		t.Fatalf("voice = %v, want am_adam for the requested canonical voice", gotBody["voice"])
	}
	reporter, ok := stream.(interface{ SampleRate() int32 })
	if !ok || reporter.SampleRate() != 24000 {
		t.Fatalf("sample rate reporter missing or wrong")
	}
}

func TestKokoroStreamingSynthesizerFailsClosedOnHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"unknown voice"}`, http.StatusBadRequest)
	}))
	defer srv.Close()
	syn, err := NewKokoroStreamingSynthesizer(KokoroTTSConfig{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := syn.Start(context.Background(), Request{Voice: "bogus"}, "hello"); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("start error = %v, want status 400", err)
	}
}

func TestOllamaResponderSendsBoundedHistoryAndReturnsReply(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{"role": "assistant", "content": "Sure, I can help you with that."},
		})
	}))
	defer srv.Close()
	resp, err := NewOllamaResponder(OllamaResponderConfig{BaseURL: srv.URL, Model: "qwen3.5:4b", MaxHistory: 2})
	if err != nil {
		t.Fatal(err)
	}
	history := []Turn{
		{User: "one", Assistant: "a1"},
		{User: "two", Assistant: "a2"},
		{User: "three", Assistant: "a3"},
	}
	text, err := resp.Respond(context.Background(), Request{}, "four", history)
	if err != nil {
		t.Fatal(err)
	}
	if text != "Sure, I can help you with that." {
		t.Fatalf("text = %q", text)
	}
	if got["model"] != "qwen3.5:4b" || got["stream"] != false || got["think"] != false {
		t.Fatalf("payload = %#v", got)
	}
	msgs, _ := got["messages"].([]any)
	// system + last 2 turns (4 messages) + current user = 6
	if len(msgs) != 6 {
		t.Fatalf("messages = %d, want 6: %#v", len(msgs), msgs)
	}
	last, _ := msgs[len(msgs)-1].(map[string]any)
	if last["role"] != "user" || last["content"] != "four" {
		t.Fatalf("last message = %#v", last)
	}
}

func TestOllamaResponderFailsOnEmptyReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{"role": "assistant", "content": "   "},
		})
	}))
	defer srv.Close()
	resp, err := NewOllamaResponder(OllamaResponderConfig{BaseURL: srv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resp.Respond(context.Background(), Request{}, "hi", nil); err == nil {
		t.Fatal("expected empty content error")
	}
}

func TestResampleAndMixHelpers(t *testing.T) {
	// 24 kHz pure ramp -> 16 kHz should be about 2/3 sample count.
	in := make([]byte, 2400)
	for i := 0; i < 1200; i++ {
		binary.LittleEndian.PutUint16(in[i*2:], uint16(int16(i)))
	}
	out := ResamplePCM16Mono(in, 24000, 16000)
	if got, want := len(out)/2, 800; got != want {
		t.Fatalf("resampled samples = %d, want %d", got, want)
	}
	silence := make([]byte, 4800)
	mixed := MixPCM16Noise(silence, -40, 7)
	if len(mixed) != len(silence) {
		t.Fatalf("mix changed length")
	}
	level := PCM16RMSDBFS(mixed)
	if level < -42 || level > -38 {
		t.Fatalf("mixed level = %.1f dBFS, want near -40", level)
	}
}

func TestTranscriptLooksUnfinished(t *testing.T) {
	cases := map[string]bool{
		"hello,":         true,
		"i am still and": true,
		"hello there":    false,
		"hello there.":   false,
		"is that right?": false,
		"and then":       true,
		"":               false,
	}
	for text, want := range cases {
		if got := transcriptLooksUnfinished(text); got != want {
			t.Errorf("transcriptLooksUnfinished(%q) = %v, want %v", text, got, want)
		}
	}
}

type slowResponder struct {
	delay time.Duration
	reply string
}

func (r slowResponder) Respond(ctx context.Context, _ Request, _ string, _ []Turn) (string, error) {
	select {
	case <-time.After(r.delay):
		return r.reply, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestBoundedResponderFallsBackWhenPrimaryMissesDeadline(t *testing.T) {
	timeouts := 0
	r := BoundedResponder{
		Primary:  slowResponder{delay: 500 * time.Millisecond, reply: "too late"},
		Fallback: LocalDialogResponder{},
		Timeout:  30 * time.Millisecond,
		OnTimeout: func() {
			timeouts++
		},
	}
	started := time.Now()
	reply, err := r.Respond(context.Background(), Request{}, "hello there", nil)
	if err != nil {
		t.Fatal(err)
	}
	if reply == "" || reply == "too late" || !strings.Contains(strings.ToLower(reply), "help") {
		t.Fatalf("reply = %q, want local fallback", reply)
	}
	if time.Since(started) > 300*time.Millisecond {
		t.Fatalf("bounded responder took %v, want deadline near 30ms", time.Since(started))
	}
	if timeouts != 1 {
		t.Fatalf("timeouts = %d, want 1", timeouts)
	}
}

func TestBoundedResponderUsesPrimaryWhenItBeatsDeadline(t *testing.T) {
	timeouts := 0
	r := BoundedResponder{
		Primary:  slowResponder{delay: 5 * time.Millisecond, reply: "fast primary"},
		Fallback: LocalDialogResponder{},
		Timeout:  100 * time.Millisecond,
		OnTimeout: func() {
			timeouts++
		},
	}
	reply, err := r.Respond(context.Background(), Request{}, "hello", nil)
	if err != nil || reply != "fast primary" || timeouts != 0 {
		t.Fatalf("reply=%q err=%v timeouts=%d", reply, err, timeouts)
	}
}

func TestBoundedResponderHonorsCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := BoundedResponder{Primary: slowResponder{delay: time.Second, reply: "x"}, Fallback: LocalDialogResponder{}, Timeout: 10 * time.Millisecond}
	if _, err := r.Respond(ctx, Request{}, "hello", nil); err == nil {
		t.Fatal("expected caller cancellation error")
	}
}

func TestLocalDialogResponderIsNonEchoAndHistoryAware(t *testing.T) {
	var r LocalDialogResponder
	reply, err := r.Respond(context.Background(), Request{}, "hello there", nil)
	if err != nil || reply == "" || reply == "ok hello there" || strings.Contains(reply, "hello there") {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	follow, err := r.Respond(context.Background(), Request{}, "and what about background noise?", []Turn{{User: "hello", Assistant: reply}})
	if err != nil || !strings.Contains(strings.ToLower(follow), "windows") {
		t.Fatalf("follow=%q err=%v", follow, err)
	}
	long, err := r.Respond(context.Background(), Request{Instructions: "Give one spoken sentence of about twenty words."}, "tip", nil)
	if err != nil || len(strings.Fields(long)) < 12 {
		t.Fatalf("long=%q err=%v", long, err)
	}
}
