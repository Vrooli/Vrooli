package benchmarks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"math/rand"
	"sort"
	"time"
)

const (
	// A trace is a bounded, reproducible sample of controller-visible
	// observations. It is small enough to persist beside an experiment and
	// large enough to compare perception and decision policies offline.
	traceMaxEntries       = 32
	tracePerLabelEntries  = 16
	traceMaxStateEntries  = 512
	traceMaxStateBytes    = 64 << 10
	traceMaxFrameBytes    = 128 << 10
	traceJPEGQuality      = 80
	traceDefaultListLimit = 20
	traceMaxListLimit     = 100
)

// TraceEntry is one recorded observation. Frames use a JPEG data URL and keep
// the ground-truth label published by the fixture oracle at capture time so an
// offline detector can be scored without rerunning the browser or device.
type TraceEntry struct {
	Sequence     int    `json:"sequence"`
	Phase        string `json:"phase,omitempty"`
	Positive     bool   `json:"positive"`
	FrameDataURL string `json:"frame_data_url,omitempty"`
	FrameSHA256  string `json:"frame_sha256,omitempty"`
	FrameBytes   int    `json:"frame_bytes,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Truncated    bool   `json:"truncated,omitempty"`
	// Recorded turn-based observation (fixture state data) and the canonical
	// action chosen from it. State traces are replayed by declared policies.
	State  map[string]any `json:"state,omitempty"`
	Action map[string]any `json:"action,omitempty"`
}

// ObservationTrace is a durable, bounded observation sample captured during
// one trial. Seen records how many observations were offered; Entries holds a
// deterministic per-label reservoir so rare positive frames survive sampling.
type ObservationTrace struct {
	ID           string `json:"id"`
	ExperimentID string `json:"experiment_id"`
	BenchmarkID  string `json:"benchmark_id"`
	ControllerID string `json:"controller_id"`
	Trial        int    `json:"trial"`
	Fixture      string `json:"fixture"`
	Source       string `json:"source"`
	// Seed is the deterministic fixture seed passed to the playground page.
	// Closed-loop trace simulation uses it to rebuild the same initial state.
	Seed      int64        `json:"seed,omitempty"`
	Entries   []TraceEntry `json:"entries"`
	Seen      int          `json:"seen"`
	Dropped   int          `json:"dropped"`
	CreatedAt time.Time    `json:"created_at"`
}

// TraceSummary is the compact list projection of a trace.
type TraceSummary struct {
	ID           string    `json:"id"`
	ExperimentID string    `json:"experiment_id"`
	BenchmarkID  string    `json:"benchmark_id"`
	ControllerID string    `json:"controller_id"`
	Trial        int       `json:"trial"`
	Fixture      string    `json:"fixture"`
	Source       string    `json:"source"`
	Entries      int       `json:"entries"`
	Positive     int       `json:"positive"`
	Actions      int       `json:"actions,omitempty"`
	Seen         int       `json:"seen"`
	Dropped      int       `json:"dropped"`
	Bytes        int       `json:"bytes"`
	CreatedAt    time.Time `json:"created_at"`
}

// TraceRecorder is the persistence hook a runner uses when a controller asks
// to record an observation trace.
type TraceRecorder interface {
	RecordTrace(ctx context.Context, trace ObservationTrace) error
}

func summarizeTrace(trace ObservationTrace) TraceSummary {
	summary := TraceSummary{
		ID: trace.ID, ExperimentID: trace.ExperimentID, BenchmarkID: trace.BenchmarkID,
		ControllerID: trace.ControllerID, Trial: trace.Trial, Fixture: trace.Fixture,
		Source: trace.Source, Entries: len(trace.Entries), Seen: trace.Seen,
		Dropped: trace.Dropped, CreatedAt: trace.CreatedAt,
	}
	for _, entry := range trace.Entries {
		summary.Bytes += entry.FrameBytes
		if entry.Positive {
			summary.Positive++
		}
		if len(entry.Action) > 0 {
			summary.Actions++
		}
	}
	return summary
}

func traceFixtureSupported(fixture string) bool {
	return fixture == "reaction-time" || fixture == "whack-a-mole"
}

func stateTraceFixtureSupported(fixture string) bool {
	switch fixture {
	case "2048", "minesweeper", "snake", "chrome-dino", "flappy-bird", "pong", "tetris", "rhythm":
		return true
	default:
		return false
	}
}

type traceAccumulator struct {
	trace    *ObservationTrace
	rng      *rand.Rand
	sequence int
	seen     int
	counts   map[bool]int
	buckets  map[bool][]TraceEntry
	oversize int

	stateEntries []TraceEntry
	stateSeen    int
}

func newTraceAccumulator(trace *ObservationTrace, seed int64) *traceAccumulator {
	if trace == nil {
		return nil
	}
	return &traceAccumulator{
		trace: trace, rng: rand.New(rand.NewSource(seed)),
		counts: map[bool]int{}, buckets: map[bool][]TraceEntry{},
	}
}

func newStateTraceAccumulator(trace *ObservationTrace, seed int64) *traceAccumulator {
	if trace == nil {
		return nil
	}
	trace.Source = "state"
	return &traceAccumulator{trace: trace}
}

func copyAnyMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

// addState records one turn-based observation and the canonical action taken
// from it. The full ordered trajectory is retained up to a bounded entry and
// byte limit so offline policies can be compared on the same states.
func (a *traceAccumulator) addState(state map[string]any, action map[string]any) {
	if a == nil {
		return
	}
	a.stateSeen++
	if len(a.stateEntries) >= traceMaxStateEntries {
		return
	}
	entry := TraceEntry{
		Sequence: a.stateSeen, State: copyAnyMap(state), Action: copyAnyMap(action),
	}
	encoded, err := json.Marshal(entry)
	if err != nil || len(encoded) > traceMaxStateBytes {
		return
	}
	a.stateEntries = append(a.stateEntries, entry)
}

// addFrame samples one observation with a deterministic per-label reservoir.// addFrame samples one observation with a deterministic per-label reservoir.
// Rare positive observations are streamed into their own bucket so a long
// negative run cannot evict the single ready/mole frame that matters.
func (a *traceAccumulator) addFrame(img image.Image, phase string, positive bool) {
	if a == nil || img == nil {
		return
	}
	a.sequence++
	a.seen++
	var buffer bytes.Buffer
	if err := jpeg.Encode(&buffer, img, &jpeg.Options{Quality: traceJPEGQuality}); err != nil {
		a.oversize++
		return
	}
	raw := buffer.Bytes()
	if len(raw) > traceMaxFrameBytes {
		a.oversize++
		return
	}
	sum := sha256.Sum256(raw)
	bounds := img.Bounds()
	entry := TraceEntry{
		Sequence: a.sequence, Phase: phase, Positive: positive,
		FrameDataURL: "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw),
		FrameSHA256:  hex.EncodeToString(sum[:]), FrameBytes: len(raw),
		Width: bounds.Dx(), Height: bounds.Dy(),
	}
	a.counts[positive]++
	count := a.counts[positive]
	bucket := a.buckets[positive]
	if len(bucket) < tracePerLabelEntries {
		bucket = append(bucket, entry)
	} else {
		slot := a.rng.Intn(count)
		if slot < tracePerLabelEntries {
			bucket[slot] = entry
		}
	}
	a.buckets[positive] = bucket
}

// result returns the assembled trace ordered by original observation sequence.
func (a *traceAccumulator) result() ObservationTrace {
	trace := *a.trace
	if a == nil {
		return trace
	}
	if trace.Source == "state" {
		trace.Entries = append([]TraceEntry(nil), a.stateEntries...)
		trace.Seen = a.stateSeen
		trace.Dropped = a.stateSeen - len(trace.Entries)
		return trace
	}
	entries := append([]TraceEntry(nil), a.buckets[false]...)
	entries = append(entries, a.buckets[true]...)
	sort.Slice(entries, func(i, j int) bool { return entries[i].Sequence < entries[j].Sequence })
	trace.Entries = entries
	trace.Seen = a.seen
	trace.Dropped = a.seen - len(entries)
	return trace
}

func validateTraceOption(controller ControllerSpec, fixture string) error {
	if traceFixtureSupported(fixture) {
		if controller.Kind != ControllerScriptedBrowser {
			return fmt.Errorf("record_trace for %q is supported by %s only, not %q", fixture, ControllerScriptedBrowser, controller.Kind)
		}
		if controller.OptionString("observation", "frame") != "frame" {
			return fmt.Errorf("record_trace for %q requires observation=frame", fixture)
		}
		return nil
	}
	if stateTraceFixtureSupported(fixture) {
		switch controller.Kind {
		case ControllerScriptedBrowser:
			return nil
		case ControllerOllamaBrowser, ControllerGraphBrowser:
			if modelFixtureSupported(fixture) {
				return nil
			}
		}
		return fmt.Errorf("record_trace for %q is not supported by controller kind %q", fixture, controller.Kind)
	}
	return fmt.Errorf("record_trace supports frame fixtures reaction-time/whack-a-mole and turn-based fixtures 2048/minesweeper/snake/chrome-dino/flappy-bird/pong/tetris/rhythm, not %q", fixture)
}
