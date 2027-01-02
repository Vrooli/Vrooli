package strategy

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"audio-tools/internal/routejobs"
	"audio-tools/internal/stt/chain"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/capacity"
)

func TestEmptyPreviewRespectsVoicedInterval(t *testing.T) {
	state := vadRunState{ctx: t.Context(), v: &VADSegmenter{PreviewIntervalMs: 250}, previewIntervalBytes: 8000}
	var attempts int
	for range 20 {
		state.buf = append(state.buf, make([]byte, 1600)...)
		state.previewVoicedBytes += 1600
		if _, ready := state.nextPreviewWindow(); ready {
			attempts++
			state.previewCancel = func() {}
			state.acceptPreview(&sttchain.Result{})
		}
	}
	require.Equal(t, 4, attempts, "an empty response must not turn 50ms packets into provider calls")
}

func TestUnchangedPreviewSkipsOneIntervalWithinSegment(t *testing.T) {
	events := make(chan sttchain.StreamEvent, 8)
	state := vadRunState{ctx: t.Context(), v: &VADSegmenter{PreviewIntervalMs: 250}, events: events, previewIntervalBytes: 8000}
	tick := func(text string) bool {
		state.buf = append(state.buf, make([]byte, 8000)...)
		state.previewVoicedBytes += 8000
		if _, ready := state.nextPreviewWindow(); !ready {
			return false
		}
		state.previewCancel = func() {}
		state.acceptPreview(&sttchain.Result{Text: text})
		return true
	}
	require.True(t, tick("Tuesday"))
	require.True(t, tick(" Tuesday "))
	require.False(t, tick("unused"))
	require.True(t, tick("Thursday"))
	require.True(t, tick("Thursday!"))
	require.Len(t, events, 3)
	require.Equal(t, "Tuesday", (<-events).Partial.Text)
	require.Equal(t, "Thursday", (<-events).Partial.Text)
	require.Equal(t, "Thursday!", (<-events).Partial.Text)
	require.True(t, tick("Thursday!"))
	require.NoError(t, state.flushSegment(t.Context(), len(state.buf), continuousBoundary))
	require.True(t, tick("Thursday!"))
	require.Len(t, events, 1, "the next segment can begin with the same words")
}

func TestDictationPreviewCadenceProtectsOnsetAndBoundsSteadyCost(t *testing.T) {
	for _, tc := range []struct {
		name      string
		dictation bool
		text      string
		want      []int
	}{
		{"dictation", true, "hello", []int{250, 500, 750, 1250, 1750}},
		{"still seeking first word", true, "", []int{250, 500, 750, 1000, 1250, 1500, 1750, 2000}},
		{"conversation", false, "hello", []int{250, 500, 750, 1000, 1250, 1500, 1750, 2000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := vadRunState{v: &VADSegmenter{SampleRate: 16000, PreviewIntervalMs: 250}, previewIntervalBytes: 8000}
			s.start.Dictation = tc.dictation
			var attempts []int
			for ms := 50; ms <= 2000; ms += 50 {
				s.buf = append(s.buf, make([]byte, 1600)...)
				s.previewVoicedBytes += 1600
				if _, ready := s.nextPreviewWindow(); ready {
					attempts = append(attempts, ms)
					s.lastPreview = tc.text
				}
			}
			require.Equal(t, tc.want, attempts)
		})
	}
}

// Exercise the whole VAD -> local batch provider -> broker path under a
// transient CPU refusal. The broker must grant before the only decoder call.
type pressuredRecognizer struct {
	routejobs.Admitter
	ready                     time.Time
	attempts, calls, releases int
	work                      capacity.Work
	granted                   bool
}

func (p *pressuredRecognizer) Admit(_ context.Context, work capacity.Work) (capacity.RenewableLease, capacity.Verdict, error) {
	p.attempts++
	p.work = work
	if time.Now().Before(p.ready) {
		return nil, capacity.Verdict{Kind: "deny", Refusal: "insufficient"}, nil
	}
	p.granted = true
	return p, capacity.Verdict{Kind: "grant"}, nil
}
func (p *pressuredRecognizer) Release(context.Context) error {
	p.granted = false
	p.releases++
	return nil
}
func (*pressuredRecognizer) Heartbeat(context.Context) error  { return nil }
func (*pressuredRecognizer) IsAvailable(context.Context) bool { return true }
func (*pressuredRecognizer) Model() string                    { return "fixture" }
func (p *pressuredRecognizer) Transcribe(_ context.Context, req sttchain.Request) (sttchain.BatchResult, error) {
	p.calls++
	if !p.granted || string(req.Audio) != "original" {
		panic("unexpected dispatch")
	}
	return sttchain.BatchResult{Text: "First phrase."}, nil
}

func TestDictationAdmissionDuringPressure(t *testing.T) {
	for _, test := range []struct {
		name     string
		boundary segmentBoundary
		busy     time.Duration
		want     error
	}{
		{"preview yields immediately", previewBoundary, time.Second, routejobs.ErrCapacityRefused},
		{"stop waits for grant", finalBoundary, 2 * time.Second, nil},
		{"stop remains bounded", finalBoundary, time.Minute, routejobs.ErrCapacityRefused},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				broker := &pressuredRecognizer{ready: start.Add(test.busy)}
				provider := sttchain.NewBatchProvider("fixture", broker, nil)
				provider.BindCapacity(broker)
				state := vadRunState{start: sttchain.StreamStart{Dictation: true}, v: &VADSegmenter{SampleRate: 16000}}
				result, err := provider.Transcribe(t.Context(), state.recognitionRequest([]byte("original"), test.boundary))
				require.ErrorIs(t, err, test.want)
				require.False(t, broker.granted)
				require.Less(t, time.Since(start), 5*time.Second)
				if test.want == nil {
					require.Equal(t, "First phrase.", result.Text)
					require.Equal(t, 1, broker.calls)
					require.Equal(t, 1, broker.releases)
				} else {
					require.Zero(t, broker.calls)
					require.Zero(t, broker.releases)
				}
				if test.boundary == previewBoundary {
					require.Equal(t, 1, broker.attempts)
					require.True(t, broker.work.NoReclaim)
					require.Zero(t, time.Since(start))
				}
			})
		})
	}
}
