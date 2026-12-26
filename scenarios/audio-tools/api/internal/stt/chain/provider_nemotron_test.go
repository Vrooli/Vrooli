package sttchain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

const nemotronTestModel = "nvidia/nemotron-3.5-asr-streaming-0.6b"
const nemotronTestServed = "nemotron-3.5-asr-streaming-0.6b"

func TestNemotronAvailabilityRequiresExactStreamingTranscription(t *testing.T) {
	for _, test := range []struct {
		name, served, capability string
		streaming, available     bool
	}{
		{"ready", nemotronTestServed, "transcription", true, true},
		{"wrong model", "another", "transcription", true, false},
		{"batch only", nemotronTestServed, "transcription", false, false},
		{"wrong capability", nemotronTestServed, "speech", true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				fmt.Fprintf(w, `{"data":[{"id":%q,"capability":%q,"streaming":%v}]}`, test.served, test.capability, test.streaming)
			}))
			defer server.Close()
			p := NewNemotronProvider(server.URL, nemotronTestModel, nemotronTestServed)
			require.Equal(t, test.available, p.IsAvailable(context.Background()))
			require.Equal(t, test.available, p.IsServiceable(context.Background()))
		})
	}
}

func TestNemotronStreamsPCMWithBackendCoverageAndFinalWords(t *testing.T) {
	firstAudio := bytes.Repeat([]byte{0x34, 0x12, 0xfd, 0xff}, 800)
	lastAudio := bytes.Repeat([]byte{0x78, 0x56}, 803)
	server, fixtureErr := newNemotronTestServer(t, nemotronTestServed, func(conn *websocket.Conn) error {
		if err := expectNemotronPCM(conn, firstAudio); err != nil {
			return err
		}
		for _, event := range []map[string]any{
			{"type": "conversation.item.input_audio_transcription.delta", "delta": "Hel", "audio_processed": .05},
			{"type": "conversation.item.input_audio_transcription.delta", "delta": "lo", "audio_processed": .1},
		} {
			if err := conn.WriteJSON(event); err != nil {
				return err
			}
		}
		if err := expectNemotronPCM(conn, lastAudio); err != nil {
			return err
		}
		if err := expectNemotronCommit(conn); err != nil {
			return err
		}
		if err := conn.WriteJSON(map[string]any{
			"type": "conversation.item.input_audio_transcription.completed", "transcript": "Hello world.",
			"audio_processed": float32(2403.0 / 16000.0),
			"words":           []map[string]any{{"word": "Hello", "start": .01, "end": .08, "confidence": .9}},
		}); err != nil {
			return err
		}
		return conn.WriteJSON(map[string]any{"type": "input_audio_buffer.committed"})
	})
	p := NewNemotronProvider(server.URL, nemotronTestModel, nemotronTestServed)
	require.True(t, p.Traits().BackendAcknowledgements)
	chunks := make(chan AudioChunk, 2)
	chunks <- AudioChunk{Audio: firstAudio, Sequence: 10, StartSample: 16000, EndSample: 17600}
	chunks <- AudioChunk{Audio: lastAudio, Sequence: 11, StartSample: 17600, EndSample: 18403}
	close(chunks)
	events := runNemotronTestStream(t, p, chunks)
	require.NoError(t, <-fixtureErr)
	require.Len(t, events, 7)
	require.Equal(t, "ready", events[0].SessionStatus.State)
	require.Equal(t, "Hel", events[1].Partial.Text)
	require.EqualValues(t, 10, events[2].Acknowledgement.ProcessedSequence)
	require.EqualValues(t, 17600, events[2].Acknowledgement.ProcessedEndSample)
	require.Equal(t, "Hello", events[3].Partial.Text)
	require.True(t, events[3].Partial.SegmentLocal)
	segment := events[4].Segment
	require.Equal(t, "Hello world.", segment.Text)
	require.Equal(t, "session:4:nemotron-asr:16000-18403", segment.SegmentID)
	require.Equal(t, nemotronTestModel, segment.ModelID)
	require.Equal(t, "nemotron-asr", segment.ProviderID)
	require.EqualValues(t, 16000, segment.StartSample)
	require.EqualValues(t, 18403, segment.EndSample)
	require.Equal(t, []TimedWord{{Word: "Hello", Start: .01, End: .08, Prob: .9}}, segment.Words)
	require.EqualValues(t, 11, events[5].Acknowledgement.ProcessedSequence)
	require.Equal(t, "Hello world.", events[6].Done.FinalText)
	require.EqualValues(t, 18403, events[6].Done.ProcessedEndSample)
	require.Empty(t, events[6].Done.TerminalReason)
}

func TestNemotronCommitRequiresFinalCoverageEvenOnSilence(t *testing.T) {
	for _, test := range []struct {
		name        string
		final       bool
		processed   float64
		shouldError bool
	}{
		{"silence", true, .1, false},
		{"truncated", true, .09, true},
		{"missing final", false, 0, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			audio := make([]byte, 3200)
			server, fixtureErr := newNemotronTestServer(t, nemotronTestServed, func(conn *websocket.Conn) error {
				if err := expectNemotronPCM(conn, audio); err != nil {
					return err
				}
				if err := expectNemotronCommit(conn); err != nil {
					return err
				}
				if test.final {
					err := conn.WriteJSON(map[string]any{
						"type": "conversation.item.input_audio_transcription.completed", "transcript": "", "audio_processed": test.processed,
					})
					if err != nil {
						return err
					}
				}
				return conn.WriteJSON(map[string]any{"type": "input_audio_buffer.committed"})
			})
			chunks := make(chan AudioChunk, 1)
			chunks <- AudioChunk{Audio: audio, EndSample: 1600}
			close(chunks)
			events := runNemotronTestStream(t, NewNemotronProvider(server.URL, nemotronTestModel, nemotronTestServed), chunks)
			require.NoError(t, <-fixtureErr)
			require.Len(t, events, 3)
			require.Empty(t, events[2].Done.FinalText)
			if test.shouldError {
				require.ErrorContains(t, events[1].Error, "commit did not confirm")
				require.EqualValues(t, -1, events[2].Done.ProcessedSequence)
				require.NotEmpty(t, events[2].Done.TerminalReason)
				return
			}
			require.EqualValues(t, 1600, events[1].Acknowledgement.ProcessedEndSample)
			require.EqualValues(t, 1600, events[2].Done.ProcessedEndSample)
			require.Empty(t, events[2].Done.TerminalReason)
		})
	}
}

func TestNemotronSettlesAPhraseWithoutEndingTheStream(t *testing.T) {
	audio := make([]byte, 3200)
	server, fixtureErr := newNemotronTestServer(t, nemotronTestServed, func(conn *websocket.Conn) error {
		if err := expectNemotronPCM(conn, audio); err != nil {
			return err
		}
		if err := conn.WriteJSON(map[string]any{
			"type": "conversation.item.input_audio_transcription.completed", "transcript": "First phrase.", "audio_processed": .1,
		}); err != nil {
			return err
		}
		if err := expectNemotronPCM(conn, audio); err != nil {
			return err
		}
		if err := expectNemotronCommit(conn); err != nil {
			return err
		}
		if err := conn.WriteJSON(map[string]any{
			"type": "conversation.item.input_audio_transcription.completed", "transcript": "Second phrase.", "audio_processed": .2,
		}); err != nil {
			return err
		}
		return conn.WriteJSON(map[string]any{"type": "input_audio_buffer.committed"})
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	chunks := make(chan AudioChunk, 1)
	chunks <- AudioChunk{Audio: audio, EndSample: 1600}
	p := NewNemotronProvider(server.URL, nemotronTestModel, nemotronTestServed)
	events, err := p.TranscribeStreaming(ctx, nemotronTestStart(), chunks)
	require.NoError(t, err)
	select {
	case event := <-events:
		require.Equal(t, StreamEventSessionStatus, event.Kind)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case event := <-events:
		require.Equal(t, StreamEventSegment, event.Kind)
		require.Equal(t, "First phrase.", event.Segment.Text)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	chunks <- AudioChunk{Audio: audio, Sequence: 1, StartSample: 1600, EndSample: 3200}
	close(chunks)
	remaining := collectNemotronTestEvents(t, ctx, events)
	require.NoError(t, <-fixtureErr)
	require.Len(t, remaining, 4)
	require.EqualValues(t, 1600, remaining[1].Segment.StartSample)
	require.Equal(t, "First phrase. Second phrase.", remaining[3].Done.FinalText)
	require.EqualValues(t, 3200, remaining[3].Done.ProcessedEndSample)
}

func TestNemotronCommitWaitAllowsProgressWithinBoundedDrain(t *testing.T) {
	t.Run("idle", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			err := waitNemotronCommit(t.Context(), make(chan struct{}))
			require.ErrorIs(t, err, ErrNativeRecognizerInterrupted)
			require.Equal(t, nemotronCommitIdleTimeout, time.Since(start))
		})
	})
	t.Run("progress extends the wait", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			progress := make(chan struct{})
			done := make(chan error, 1)
			go func() { done <- waitNemotronCommit(ctx, progress) }()
			for range 3 {
				time.Sleep(nemotronCommitIdleTimeout / 2)
				select {
				case progress <- struct{}{}:
				case err := <-done:
					t.Fatalf("advancing recognizer timed out: %v", err)
				}
			}
			cancel()
			require.NoError(t, <-done)
		})
	})
	t.Run("progress cannot exceed the hard deadline", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			progress := make(chan struct{})
			done := make(chan error, 1)
			go func() { done <- waitNemotronCommit(t.Context(), progress) }()
			step := nemotronCommitIdleTimeout / 3
			for time.Since(start)+step < nemotronCommitMaxTimeout {
				time.Sleep(step)
				select {
				case progress <- struct{}{}:
				case <-done:
					t.Fatal("recognizer timed out before the drain deadline")
				}
			}
			require.ErrorContains(t, <-done, "exceeded audio commit deadline")
			require.Equal(t, nemotronCommitMaxTimeout, time.Since(start))
		})
	})
}

func TestNemotronVerifiesSocketIdentityBeforeWritingAudio(t *testing.T) {
	server, fixtureErr := newNemotronTestServer(t, "different-model", nil)
	chunks := make(chan AudioChunk, 1)
	chunks <- AudioChunk{Audio: []byte{0, 0}}
	close(chunks)
	events := runNemotronTestStream(t, NewNemotronProvider(server.URL, nemotronTestModel, nemotronTestServed), chunks)
	require.NoError(t, <-fixtureErr)
	require.Len(t, events, 2)
	require.ErrorAs(t, events[0].Error, new(*StreamCompositionError))
	require.NotErrorIs(t, events[0].Error, ErrNativeRecognizerInterrupted)
	require.Empty(t, events[1].Done.FinalText)
}

func TestNemotronSocketInterruptionKeepsRecoveryBoundary(t *testing.T) {
	server, fixtureErr := newNemotronTestServer(t, nemotronTestServed, func(conn *websocket.Conn) error {
		return expectNemotronPCM(conn, []byte{0x01, 0xff})
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	chunks := make(chan AudioChunk, 1)
	chunks <- AudioChunk{Audio: []byte{0x01, 0xff}}
	events, err := NewNemotronProvider(server.URL, nemotronTestModel, nemotronTestServed).TranscribeStreaming(ctx, nemotronTestStart(), chunks)
	require.NoError(t, err)
	got := collectNemotronTestEvents(t, ctx, events)
	require.NoError(t, <-fixtureErr)
	require.Len(t, got, 3)
	require.ErrorIs(t, got[1].Error, ErrNativeRecognizerInterrupted)
	require.NotEmpty(t, got[2].Done.TerminalReason)
	require.EqualValues(t, -1, got[2].Done.ProcessedSequence)
}

func TestNemotronCancellationClosesWithoutCommit(t *testing.T) {
	received := make(chan struct{})
	server, fixtureErr := newNemotronTestServer(t, nemotronTestServed, func(conn *websocket.Conn) error {
		if err := expectNemotronPCM(conn, []byte{0, 0}); err != nil {
			return err
		}
		close(received)
		if _, _, err := conn.ReadMessage(); err == nil {
			return errors.New("socket received a frame after cancellation")
		}
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	waitCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	chunks := make(chan AudioChunk, 1)
	chunks <- AudioChunk{Audio: []byte{0, 0}}
	events, err := NewNemotronProvider(server.URL, nemotronTestModel, nemotronTestServed).TranscribeStreaming(ctx, nemotronTestStart(), chunks)
	require.NoError(t, err)
	select {
	case <-received:
	case <-waitCtx.Done():
		t.Fatal("recognizer did not receive audio")
	}
	cancel()
	got := collectNemotronTestEvents(t, waitCtx, events)
	require.NoError(t, <-fixtureErr)
	require.Len(t, got, 3)
	require.ErrorIs(t, got[1].Error, context.Canceled)
	require.Equal(t, "canceled", got[2].Done.TerminalReason)
}

func newNemotronTestServer(t *testing.T, model string, run func(*websocket.Conn) error) (*httptest.Server, <-chan error) {
	t.Helper()
	result := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		result <- serveNemotronTestStream(w, r, model, run)
	}))
	t.Cleanup(server.Close)
	return server, result
}

func serveNemotronTestStream(w http.ResponseWriter, r *http.Request, model string, run func(*websocket.Conn) error) error {
	if r.URL.Path != "/v1/audio/transcriptions/realtime" {
		w.WriteHeader(http.StatusNotFound)
		return fmt.Errorf("unexpected websocket path %s", r.URL.Path)
	}
	upgrader := websocket.Upgrader{}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := conn.WriteJSON(map[string]any{
		"type": "session.created",
		"session": map[string]any{
			"model": model, "sample_rate": 16000, "input_audio_format": "pcm16",
		},
	}); err != nil {
		return err
	}
	var update struct {
		Type    string `json:"type"`
		Session struct {
			SampleRate     int    `json:"sample_rate"`
			Language       string `json:"language"`
			Prompt         string `json:"prompt"`
			WordTimestamps bool   `json:"word_timestamps"`
			EndpointingMS  int    `json:"endpointing_ms"`
		} `json:"session"`
	}
	err = conn.ReadJSON(&update)
	if run == nil {
		if err == nil {
			return errors.New("client sent configuration to the wrong model")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if update.Type != "session.update" || update.Session.SampleRate != 16000 || update.Session.Language != "en-US" ||
		update.Session.Prompt != "Vrooli" || !update.Session.WordTimestamps || update.Session.EndpointingMS != 800 {
		return fmt.Errorf("unexpected session configuration %+v", update)
	}
	if err := conn.WriteJSON(map[string]any{"type": "session.updated"}); err != nil {
		return err
	}
	return run(conn)
}

func expectNemotronPCM(conn *websocket.Conn, expected []byte) error {
	kind, got, err := conn.ReadMessage()
	if err != nil {
		return err
	}
	if kind != websocket.BinaryMessage || !bytes.Equal(got, expected) {
		return fmt.Errorf("unexpected PCM frame type %d, byte length %d", kind, len(got))
	}
	return nil
}

func expectNemotronCommit(conn *websocket.Conn) error {
	var got struct {
		Type string `json:"type"`
	}
	kind, payload, err := conn.ReadMessage()
	if err != nil {
		return err
	}
	if kind != websocket.TextMessage || json.Unmarshal(payload, &got) != nil || got.Type != "input_audio_buffer.commit" {
		return fmt.Errorf("unexpected end of input %s", payload)
	}
	return nil
}

func nemotronTestStart() StreamStart {
	return StreamStart{
		InputFormat: "pcm_s16le", SessionID: "session", Generation: 4, Language: "en-US",
		InitialPrompt: "Vrooli", AbortOnCancel: true, SegmentSilenceMs: 800,
	}
}

func runNemotronTestStream(t *testing.T, p *NemotronProvider, chunks <-chan AudioChunk) []StreamEvent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	events, err := p.TranscribeStreaming(ctx, nemotronTestStart(), chunks)
	require.NoError(t, err)
	return collectNemotronTestEvents(t, ctx, events)
}

func collectNemotronTestEvents(t *testing.T, ctx context.Context, events <-chan StreamEvent) []StreamEvent {
	t.Helper()
	var got []StreamEvent
	for {
		select {
		case event, ok := <-events:
			if !ok {
				return got
			}
			got = append(got, event)
		case <-ctx.Done():
			t.Fatal("provider left the event stream open")
		}
	}
}
