package duplex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"audio-tools/internal/session"
)

func TestLiveInputWindowUsesFundedWholeSeconds(t *testing.T) {
	for _, tc := range []struct {
		hold uint64
		want time.Duration
	}{
		{0, 0}, {4166, 0}, {4167, time.Second}, {4999, time.Second}, {5000, 2 * time.Second},
		{^uint64(0), (time.Duration(1<<63-1)/time.Second)*time.Second - liveCloseDrain - liveBillGuard},
	} {
		window, err := liveInputWindow("gpt-live-1.1", tc.hold)
		require.Equal(t, tc.want, window)
		if tc.want == 0 {
			require.ErrorIs(t, err, ErrLiveBudgetTooSmall)
		} else {
			require.NoError(t, err)
		}
	}
	_, err := liveInputWindow("unsupported", 10000)
	require.ErrorIs(t, err, ErrUnsupportedLiveModel)
}

type cutoffKeyCounter struct{ checks atomic.Int32 }

func (r *cutoffKeyCounter) ResolveOpenAIKey(context.Context) (string, error) {
	r.checks.Add(1)
	return "spend-cutoff-fixture-key", nil
}

func TestOpenAILiveRefusesUnfundableBudgetBeforeContact(t *testing.T) {
	keys := &cutoffKeyCounter{}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "must not dial", http.StatusBadRequest)
	}))
	defer server.Close()
	provider := &OpenAILiveProvider{Keys: keys, URL: "ws" + strings.TrimPrefix(server.URL, "http")}
	// A missing reservation stub would produce a different error if the
	// coordinator reached admission before checking the minimum window.
	coordinator, err := NewCoordinator(provider, reserveAdmissionStub{})
	require.NoError(t, err)
	req := Request{Model: "gpt-live-1.1", BudgetMicros: 4166}
	_, err = coordinator.Open(context.Background(), req)
	require.ErrorIs(t, err, ErrLiveBudgetTooSmall)
	_, err = provider.Open(context.Background(), req, &eventSink{})
	require.ErrorIs(t, err, ErrLiveBudgetTooSmall)
	require.Zero(t, keys.checks.Load())
	require.Zero(t, calls.Load())
}

func TestOpenAILiveElapsedCutoffDrainsConfirmedUsage(t *testing.T) {
	for _, continuedAudio := range []bool{false, true} {
		name := "quiet"
		if continuedAudio {
			name = "continued audio after delayed start"
		}
		t.Run(name, func(t *testing.T) {
			const hold = 4167
			budget := NewBudget(hold)
			reservation, err := budget.Reserve(hold)
			require.NoError(t, err)

			type observation struct {
				elapsed time.Duration
				audio   int
			}
			closeCommand := make(chan observation, 1)
			releaseReceipt := make(chan struct{}, 1)
			defer close(releaseReceipt)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				began := time.Now()
				upgrader := websocket.Upgrader{}
				socket, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer socket.Close()
				_ = socket.SetReadDeadline(time.Now().Add(5 * time.Second))
				var event liveEvent
				if socket.ReadJSON(&event) != nil || event.Type != "session.start" {
					return
				}
				if continuedAudio {
					time.Sleep(450 * time.Millisecond)
				}
				if socket.WriteJSON(liveEvent{Type: "session.started"}) != nil {
					return
				}
				audio := 0
				for {
					if socket.ReadJSON(&event) != nil {
						return
					}
					switch event.Type {
					case "session.input_audio.append":
						audio++
					case "session.close":
						closeCommand <- observation{elapsed: time.Since(began), audio: audio}
						select {
						case <-releaseReceipt:
						case <-time.After(2 * time.Second):
							return
						}
						_ = socket.WriteJSON(map[string]any{
							"type": "session.closed", "reason": "close_requested",
							"session": map[string]any{"id": "cutoff-receipt"}, "usage": map[string]any{"seconds": 2},
						})
						return
					}
				}
			}))
			defer server.Close()
			provider := &OpenAILiveProvider{Keys: &cutoffKeyCounter{}, URL: "ws" + strings.TrimPrefix(server.URL, "http")}
			coordinator, err := NewCoordinator(provider, reserveAdmissionStub{reservation: reservation})
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			opened := time.Now()
			handle, err := coordinator.Open(ctx, Request{Model: "gpt-live-1.1", BudgetMicros: hold})
			require.NoError(t, err)
			defer handle.Close("fixture")
			_, events, err := handle.Subscribe(ctx, 16)
			require.NoError(t, err)

			frame := session.AudioFrame{Bytes: []byte{0, 0}, Format: "pcm_s16le", SampleRate: 24000}
			sendDone := make(chan error, 1)
			if continuedAudio {
				go func() {
					// Extra frames neither extend authority nor reset its timer.
					ticker := time.NewTicker(15 * time.Millisecond)
					defer ticker.Stop()
					for {
						if err := handle.SendAudio(ctx, frame); err != nil {
							sendDone <- err
							return
						}
						select {
						case <-ticker.C:
						case <-ctx.Done():
							sendDone <- ctx.Err()
							return
						}
					}
				}()
			}
			select {
			case observed := <-closeCommand:
				require.Greater(t, observed.elapsed, 800*time.Millisecond)
				require.Less(t, observed.elapsed, 1350*time.Millisecond)
				if continuedAudio {
					require.Positive(t, observed.audio)
				} else {
					require.Zero(t, observed.audio)
				}
			case <-ctx.Done():
				t.Fatal("funded cutoff never sent session.close")
			}
			if continuedAudio {
				select {
				case err := <-sendDone:
					require.True(t, errors.Is(err, ErrClosed) || errors.Is(err, ErrLiveSpendCutoff))
				case <-ctx.Done():
					t.Fatal("continued audio outlived the cutoff")
				}
				// The preceding bound is checked at the provider, while the
				// measurement from Open includes the delayed provider startup.
				require.Greater(t, time.Since(opened), time.Second-200*time.Millisecond)
			}
			select {
			case <-handle.done:
			case <-ctx.Done():
				t.Fatal("cutoff did not close the handle")
			}
			require.EqualValues(t, hold, budget.Snapshot().ReservedMicros, "hold remains while the receipt drains")
			require.Zero(t, budget.Snapshot().SpentMicros)
			require.ErrorIs(t, handle.SendAudio(ctx, frame), ErrClosed)
			select {
			case event := <-events:
				require.Equal(t, session.EventProviderError, event.Type)
				require.Contains(t, event.ProviderError.Message, ErrLiveSpendCutoff.Error())
			case <-ctx.Done():
				t.Fatal("budget exhaustion was not reported")
			}
			// Let the server account for final usage after observing local input closure.
			releaseReceipt <- struct{}{}
			require.NoError(t, handle.Close("fixture"))
			require.EqualValues(t, 1667, budget.Snapshot().SpentMicros)
			require.Zero(t, budget.Snapshot().ReservedMicros)
		})
	}
}

func TestOpenAILiveSpendCutoffWithoutReceiptRetainsHold(t *testing.T) {
	for _, phase := range []string{"startup", "close drain"} {
		t.Run(phase, func(t *testing.T) {
			socketClosed := make(chan string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				upgrader := websocket.Upgrader{}
				socket, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer socket.Close()
				_ = socket.SetReadDeadline(time.Now().Add(6 * time.Second))
				var command liveEvent
				if socket.ReadJSON(&command) != nil || command.Type != "session.start" {
					return
				}
				if phase == "close drain" {
					if socket.WriteJSON(liveEvent{Type: "session.started"}) != nil || socket.ReadJSON(&command) != nil {
						return
					}
				}
				_, _, err = socket.ReadMessage()
				if netErr, isNet := err.(interface{ Timeout() bool }); err != nil && (!isNet || !netErr.Timeout()) {
					socketClosed <- command.Type
				}
			}))
			defer server.Close()
			provider := &OpenAILiveProvider{Keys: &cutoffKeyCounter{}, URL: "ws" + strings.TrimPrefix(server.URL, "http")}
			reservation := &durableReservationFixture{authorized: true}
			coordinator, err := NewCoordinator(provider, durableAdmissionFixture{reservation: reservation})
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
			defer cancel()
			started := time.Now()
			handle, err := coordinator.Open(ctx, Request{Model: "gpt-live-1.1", BudgetMicros: 4167})
			if phase == "close drain" {
				require.NoError(t, err)
				defer handle.Close("fixture")
				select {
				case <-handle.done:
				case <-ctx.Done():
					t.Fatal("session authority outlived the funded cutoff")
				}
				require.Error(t, handle.Close("fixture"), "missing final receipt must remain visible")
				require.Greater(t, time.Since(started), 3500*time.Millisecond)
			} else {
				require.Error(t, err)
				require.Nil(t, handle)
				require.Greater(t, time.Since(started), 800*time.Millisecond)
			}
			select {
			case command := <-socketClosed:
				expected := "session.start"
				if phase == "close drain" {
					expected = "session.close"
				}
				require.Equal(t, expected, command)
			case <-ctx.Done():
				t.Fatal("provider transport outlived the funded limit")
			}
			require.Less(t, time.Since(started), 4500*time.Millisecond)
			require.True(t, reservation.dispatched)
			require.Empty(t, reservation.settled)
			require.Zero(t, reservation.released)
			require.Equal(t, 1, reservation.retained)
		})
	}
}
