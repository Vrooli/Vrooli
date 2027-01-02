package strategy

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"audio-tools/internal/stt/chain"
	sttmocks "audio-tools/testsupport/stt/chain/mocks"
)

func testSpeechActivityServer(t *testing.T, probability func(seq uint32, frame int64) float64) (*httptest.Server, <-chan []uint32) {
	t.Helper()
	upgrader := websocket.Upgrader{}
	sequences := make(chan []uint32, 1)
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var sampleCursor int64
		_, _, err = conn.ReadMessage()
		if err != nil {
			return
		}
		// Match the resource contract: it validates the start format but does
		// not echo `format` in its ready response.
		_ = conn.WriteJSON(map[string]any{"type": "ready", "session_id": "test", "protocol_version": 1, "sample_rate": 16000, "frame_samples": 512, "frame_ms": 32, "max_frames_per_message": 8})
		var seen []uint32
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if kind == websocket.TextMessage {
				var control map[string]any
				if json.Unmarshal(data, &control) != nil {
					return
				}
				switch control["type"] {
				case "reset":
					_ = conn.WriteJSON(map[string]any{"type": "reset", "discarded_samples": 0, "sample_cursor": sampleCursor})
				case "close":
					sequences <- seen
					_ = conn.WriteJSON(map[string]any{"type": "closed", "discarded_samples": 0, "sample_cursor": sampleCursor})
					return
				}
				continue
			}
			if kind != websocket.BinaryMessage || len(data) < 6 {
				return
			}
			seq := binary.BigEndian.Uint32(data[:4])
			seen = append(seen, seq)
			frames := int64((len(data) - 4) / 2 / 512)
			start := sampleCursor
			scores := make([]map[string]any, frames)
			for i := int64(0); i < frames; i++ {
				scores[i] = map[string]any{"start_sample": start + i*512, "end_sample": start + (i+1)*512, "probability": probability(seq, start+i*512)}
			}
			_ = conn.WriteJSON(map[string]any{"type": "scores", "sequence": seq, "accepted_start_sample": start, "accepted_end_sample": start + int64((len(data)-4)/2), "pending_samples": 0, "scores": scores})
			sampleCursor += frames * 512
		}
	}))
	t.Cleanup(httpServer.Close)
	return httpServer, sequences
}

func TestNeuralVADBuffersFramesAndMaps32msScoresTo20msIntervals(t *testing.T) {
	server, sequences := testSpeechActivityServer(t, func(uint32, int64) float64 { return .8 })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	session, err := openNeuralVAD(ctx, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer session.close(context.Background())
	pcm := make([]byte, 640*2)
	if err := session.add(ctx, pcm[:320*2], 1000); err != nil {
		t.Fatal(err)
	}
	if _, ready := session.probability(1000, 1320); ready {
		t.Fatal("score appeared before a complete 512-sample model frame")
	}
	if err := session.add(ctx, pcm[320*2:], 1320); err != nil {
		t.Fatal(err)
	}
	if got, ready := session.probability(1000, 1320); !ready || got != .8 {
		t.Fatalf("20ms score = %v, ready=%v", got, ready)
	}
	if _, ready := session.probability(1320, 1640); ready {
		t.Fatal("unscored final 8ms was treated as scored")
	}
	if err := session.add(ctx, make([]byte, 384*2), 1640); err != nil {
		t.Fatal(err)
	}
	if got, ready := session.probability(1320, 1640); !ready || got != .8 {
		t.Fatalf("cross-frame score = %v, ready=%v", got, ready)
	}
	session.close(context.Background())
	if got := <-sequences; len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("message sequence = %v, want [0 1]", got)
	}
}

func TestNeuralVADResetPreservesSequenceAndRemapsAbsoluteSamples(t *testing.T) {
	server, sequences := testSpeechActivityServer(t, func(uint32, int64) float64 { return .9 })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	session, err := openNeuralVAD(ctx, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.add(ctx, make([]byte, 512*2), 100); err != nil {
		t.Fatal(err)
	}
	if err := session.add(ctx, make([]byte, 400*2), 612); err != nil {
		t.Fatal(err)
	}
	if err := session.add(ctx, make([]byte, 512*2), 2000); err != nil {
		t.Fatal(err)
	}
	if got, ready := session.probability(2000, 2512); !ready || got != .9 {
		t.Fatalf("remapped score = %v, ready=%v", got, ready)
	}
	session.close(context.Background())
	if got := <-sequences; len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Fatalf("sequences after reset = %v, want [0 1]", got)
	}
}

func TestSpeechActivityEndpointAddsStreamPath(t *testing.T) {
	got, err := speechActivityEndpoint("https://localhost:8123/root/")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "wss://localhost:8123/root/v1/stream") {
		t.Fatalf("endpoint = %q", got)
	}
}

func TestVADBoundaryScannerUsesNeuralScoresAndWaitsForCoverage(t *testing.T) {
	const frameBytes = 640 // 20 ms at 16 kHz, s16le
	pcm := make([]byte, frameBytes*2)
	for i := 0; i < len(pcm); i += 2 {
		binary.LittleEndian.PutUint16(pcm[i:i+2], uint16(4000))
	}
	scanner := vadBoundaryScanner{frameBytes: frameBytes, silenceFramesNeeded: 1, frameMs: 20, silenceRMS: 100}
	probabilities := map[int64]float64{0: .9}
	score := func(start, end int64) (float64, bool) {
		probability, ok := probabilities[start]
		return probability, ok && end-start == 320
	}
	if got := scanner.scanWithScores(pcm[:frameBytes], 0, score, false, func(float64, int) {}, func(int, int) {}); got != -1 {
		t.Fatalf("scanner processed incomplete neural interval: boundary=%d", got)
	}
	probabilities[320] = .1
	boundary := scanner.scanWithScores(pcm, 0, score, false, func(float64, int) {}, func(int, int) {})
	if boundary != frameBytes*2 {
		t.Fatalf("neural boundary byte=%d, want %d", boundary, frameBytes*2)
	}
}

func TestNeuralVADThresholdOverridePreservesProductDefaultAndAcceptsZero(t *testing.T) {
	if got := (&VADSegmenter{}).neuralThreshold(); got != speechActivityThreshold {
		t.Fatalf("unset VAD threshold = %g, want product default %g", got, speechActivityThreshold)
	}
	if got := (&VADSegmenter{SpeechActivityThresholdSet: true, SpeechActivityThreshold: 0}).neuralThreshold(); got != 0 {
		t.Fatalf("explicit zero VAD threshold = %g, want 0", got)
	}
	if got := (&OverlapAgree{SpeechActivityThresholdSet: true, SpeechActivityThreshold: 0.8}).neuralThreshold(); got != 0.8 {
		t.Fatalf("overlap VAD threshold = %g, want 0.8", got)
	}
}

func TestNeuralVADFinalFrameUsesModelWithoutExtendingRecording(t *testing.T) {
	for _, tc := range []struct {
		name     string
		value    byte
		tail     float64
		wantCall bool
	}{
		{"loud noise", 100, 0, false},
		{"quiet voice", 1, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, seq := testSpeechActivityServer(t, func(sequence uint32, _ int64) float64 {
				if sequence == 1 {
					return tc.tail
				}
				return 0
			})
			audio := bytes.Repeat([]byte{tc.value, 0}, 960)
			chunks := make(chan sttchain.AudioChunk, 1)
			chunks <- sttchain.AudioChunk{Audio: audio}
			close(chunks)
			events := make(chan sttchain.StreamEvent, 32)
			p := sttmocks.NewFakeProvider(sttchain.TierLocal, sttchain.ProviderTraits{})
			calls := 0
			p.TranscribeFn = func(_ context.Context, req sttchain.Request) (*sttchain.Result, error) {
				calls++
				if !bytes.Equal(req.Audio, audio) {
					t.Errorf("decoder got changed audio (%d bytes)", len(req.Audio))
				}
				return &sttchain.Result{Text: "heard"}, nil
			}
			v := VADSegmenter{Provider: p, SpeechActivityURL: server.URL}
			if err := v.Run(t.Context(), sttchain.StreamStart{Dictation: true}, chunks, events, nil); err != nil {
				t.Fatal(err)
			}
			close(events)
			var done *sttchain.DoneEvent
			for event := range events {
				if event.Done != nil {
					done = event.Done
				}
			}
			if done == nil || done.NoSpeechDetected == tc.wantCall || calls > 1 || (calls == 1) != tc.wantCall {
				t.Errorf("calls=%d done=%+v", calls, done)
			}
			if got := <-seq; len(got) != 2 {
				t.Fatalf("model requests %v, expected original and tail", got)
			}
		})
	}
}
