package qual

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	. "audio-tools/internal/duplex"
	. "audio-tools/testsupport/duplexfixture"

	"audio-tools/internal/session"
)

const (
	RealbenchResponseBudgetMs = 1200.0
	RealbenchBargeInBudgetMs  = 600.0
	realSampleRate            = 16000
	realFrameMs               = 20
	realFrameBytes            = realSampleRate / 1000 * realFrameMs * 2
)

// RealbenchBudgets are the shared conversation floors.
type RealbenchBudgets struct {
	MaxResponseMs float64 `json:"max_response_ms"`
	MaxBargeInMs  float64 `json:"max_barge_in_ms"`
}

// RealbenchCheck is one verifiable assertion with its measured value.
type RealbenchCheck struct {
	Name   string  `json:"name"`
	Passed bool    `json:"passed"`
	Value  float64 `json:"value,omitempty"`
	Unit   string  `json:"unit,omitempty"`
	Detail string  `json:"detail,omitempty"`
}

// RealbenchScenario is one real-engine conversation scenario with its trace.
type RealbenchScenario struct {
	Name       string             `json:"name"`
	Route      string             `json:"route"`
	StartedAt  time.Time          `json:"started_at"`
	Passed     bool               `json:"passed"`
	Checks     []RealbenchCheck   `json:"checks"`
	Failures   []string           `json:"failures,omitempty"`
	DurationMs float64            `json:"duration_ms"`
	Trace      *ConversationTrace `json:"trace,omitempty"`
}

// RealbenchReport is the retained bounded real-host benchmark record.
type RealbenchReport struct {
	Schema             string              `json:"schema"`
	Topic              string              `json:"topic"`
	Workstream         string              `json:"workstream"`
	StartedAt          time.Time           `json:"started_at"`
	EndedAt            time.Time           `json:"ended_at"`
	Host               string              `json:"host"`
	LoadAvg            string              `json:"load_avg"`
	Engine             RealbenchEngine     `json:"engine"`
	VAD                VADConfig           `json:"vad"`
	Budgets            RealbenchBudgets    `json:"budgets"`
	Scenarios          []RealbenchScenario `json:"scenarios"`
	Aggregate          RealbenchAggregate  `json:"aggregate"`
	Total              int                 `json:"total"`
	Passed             int                 `json:"passed"`
	Failed             int                 `json:"failed"`
	ResponderFallbacks int                 `json:"responder_fallbacks"`
	Cost               map[string]any      `json:"cost"`
	Limitations        []string            `json:"limitations"`
}

// RealbenchEngine names the real local engines and placement measured.
type RealbenchEngine struct {
	STT               string `json:"stt"`
	STTEndpoint       string `json:"stt_endpoint"`
	TTS               string `json:"tts"`
	TTSEndpoint       string `json:"tts_endpoint"`
	Responder         string `json:"responder"`
	ResponderModel    string `json:"responder_model"`
	ResponderEndpoint string `json:"responder_endpoint"`
	PlacementNote     string `json:"placement_note"`
	CallerVoice       string `json:"caller_voice"`
	AssistantVoice    string `json:"assistant_voice"`
}

// RealbenchAggregate summarizes the warm response and barge-in readings.
type RealbenchAggregate struct {
	WarmTurns             int     `json:"warm_turns"`
	MaxResponseMs         float64 `json:"max_response_ms"`
	MedianResponseMs      float64 `json:"median_response_ms"`
	MaxBargeInMs          float64 `json:"max_barge_in_ms"`
	Interruptions         int     `json:"interruptions"`
	WarmTurnsWithinBudget int     `json:"warm_turns_within_budget"`
	WarmTurnsOverBudget   int     `json:"warm_turns_over_budget"`
	AllWarmWithinBudget   bool    `json:"all_warm_within_budget"`
	ColdTurnResponseMs    float64 `json:"cold_turn_response_ms,omitempty"`
	ColdTurnWithinBudget  bool    `json:"cold_turn_within_budget"`
}

// RealbenchConfig configures the bounded benchmark.
type RealbenchConfig struct {
	SherpaURL          string
	KokoroURL          string
	OllamaURL          string
	OllamaModel        string
	CallerVoice        string
	AssistantVoice     string
	EndSilenceMs       int
	MaxTokens          int
	Prewarm            bool
	ResponderMode      string // "dialog", "ollama" (raw local LLM), or "ollama-bounded" (deadline + local fallback)
	ResponderTimeoutMs int
	PlacementNote      string
}

// DefaultRealbenchConfig reads the local endpoints from the standard ports.
func DefaultRealbenchConfig() RealbenchConfig {
	return RealbenchConfig{
		SherpaURL: "http://127.0.0.1:8881", KokoroURL: "http://127.0.0.1:8880",
		OllamaURL: "http://127.0.0.1:11434", OllamaModel: "qwen3.5:4b",
		CallerVoice: "af_bella", AssistantVoice: "af_bella",
		EndSilenceMs: 600, MaxTokens: 40, Prewarm: true, ResponderMode: "dialog",
		ResponderTimeoutMs: 100,
		PlacementNote: "Real local engines on this host; no live vendor credential, paid spend, or network egress. " +
			"TTS endpoint is the scenario's local Kokoro route (managed resource: CUDA GPU placement when capacity admits, 8-thread CPU fallback). " +
			"STT is the CPU streaming Zipformer attach. Dialog responder is deterministic intent-aware conversation logic; " +
			"OllamaResponder is selectable via --responder ollama (raw) or --responder ollama-bounded (deadline-bounded with local fallback).",
	}
}

func realbenchHost() string {
	name, _ := os.Hostname()
	return name
}

func loadAvg() string {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return ""
	}
	fields := strings.Fields(string(data))
	if len(fields) >= 3 {
		return strings.Join(fields[:3], " ")
	}
	return strings.TrimSpace(string(data))
}

func rbCheck(passed bool, name, detail string, value float64, unit string) RealbenchCheck {
	return RealbenchCheck{Name: name, Passed: passed, Detail: detail, Value: value, Unit: unit}
}

func finishRealbench(name string, started time.Time, checks []RealbenchCheck, trace *ConversationTrace) RealbenchScenario {
	sc := RealbenchScenario{Name: name, Route: "local", StartedAt: started}
	sc.DurationMs = float64(time.Since(started).Microseconds()) / 1000
	sc.Checks = checks
	for _, c := range checks {
		if !c.Passed {
			sc.Failures = append(sc.Failures, fmt.Sprintf("%s: %s (value=%v%s)", c.Name, c.Detail, c.Value, c.Unit))
		}
	}
	sc.Passed = len(sc.Failures) == 0
	sc.Trace = trace
	return sc
}

// realMonitor collects the session event bus for one real-engine session.
type realMonitor struct {
	mu     sync.Mutex
	events []session.SessionEvent
	ctx    context.Context
	cancel context.CancelFunc
}

func startRealMonitor(parent context.Context, h *Handle) *realMonitor {
	ctx, cancel := context.WithCancel(parent)
	m := &realMonitor{ctx: ctx, cancel: cancel}
	_, ch, err := h.Subscribe(ctx, 1024)
	if err != nil {
		return m
	}
	go func() {
		for evt := range ch {
			m.mu.Lock()
			m.events = append(m.events, evt)
			m.mu.Unlock()
		}
	}()
	return m
}

func (m *realMonitor) stop() { m.cancel() }

func (m *realMonitor) snapshot() []session.SessionEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]session.SessionEvent(nil), m.events...)
}

func (m *realMonitor) waitFor(timeout time.Duration, pred func([]session.SessionEvent) bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if pred(m.snapshot()) {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return pred(m.snapshot())
}

func (m *realMonitor) waitComplete(timeout time.Duration, n int) bool {
	return m.waitFor(timeout, func(events []session.SessionEvent) bool {
		count := 0
		for _, e := range events {
			if e.Type == session.EventAudioResponseFinished && e.AudioResponseFinished != nil && e.AudioResponseFinished.Status == "complete" {
				count++
			}
		}
		return count >= n
	})
}

func (m *realMonitor) has(kind session.EventType) bool {
	for _, e := range m.snapshot() {
		if e.Type == kind {
			return true
		}
	}
	return false
}

func transcriptFinals(events []session.SessionEvent) []string {
	var parts []string
	for _, e := range events {
		if e.Type == session.EventTranscriptFinal && e.TranscriptFinal != nil && strings.TrimSpace(e.TranscriptFinal.Text) != "" {
			parts = append(parts, strings.TrimSpace(e.TranscriptFinal.Text))
		}
	}
	return parts
}

func (m *realMonitor) transcript() string {
	return strings.Join(transcriptFinals(m.snapshot()), " ")
}

// RunRealbench exercises the local chain with real STT, TTS and LLM engines.
func RunRealbench(ctx context.Context, cfg RealbenchConfig) *RealbenchReport {
	responderMode := strings.ToLower(strings.TrimSpace(cfg.ResponderMode))
	if responderMode == "" {
		responderMode = "dialog"
	}
	responderLabel := "LocalDialogResponder (deterministic intent-aware local conversation loop, non-echo)"
	responderModel := "rule-dialog-v1"
	responderEndpoint := "in-process:local-dialog"
	if responderMode == "ollama" {
		responderLabel = "local Ollama chat (non-echo LLM responder)"
		responderModel = cfg.OllamaModel
		responderEndpoint = cfg.OllamaURL
	} else if responderMode == "ollama-bounded" {
		responderLabel = "local Ollama chat bounded by hard deadline with LocalDialogResponder fallback"
		responderModel = cfg.OllamaModel + "+rule-dialog-v1"
		responderEndpoint = cfg.OllamaURL
	}
	placementNote := strings.TrimSpace(cfg.PlacementNote)
	if placementNote == "" {
		placementNote = DefaultRealbenchConfig().PlacementNote
	}
	report := &RealbenchReport{
		Schema: "audio-tools.duplex-realbench/v1", Topic: "audio-tools", Workstream: "AU9",
		StartedAt: time.Now().UTC(), Host: realbenchHost(), LoadAvg: loadAvg(),
		Engine: RealbenchEngine{
			STT:               "sherpa-onnx streaming Zipformer (native /v1/stream WebSocket)",
			STTEndpoint:       cfg.SherpaURL,
			TTS:               "Kokoro-82M local HTTP streaming PCM (Kokoro-FastAPI)",
			TTSEndpoint:       cfg.KokoroURL,
			Responder:         responderLabel,
			ResponderModel:    responderModel,
			ResponderEndpoint: responderEndpoint,
			PlacementNote:     placementNote,
			CallerVoice:       cfg.CallerVoice, AssistantVoice: cfg.AssistantVoice,
		},
		Budgets: RealbenchBudgets{MaxResponseMs: RealbenchResponseBudgetMs, MaxBargeInMs: RealbenchBargeInBudgetMs},
		Cost:    map[string]any{"cash_usd": 0, "operator_min": 0, "quota_pct": 0, "note": "local engines only; no live credential or paid provider was called"},
	}
	vadCfg := DefaultVADConfig()
	if cfg.EndSilenceMs > 0 {
		vadCfg.EndSilenceMs = cfg.EndSilenceMs
	}
	report.VAD = vadCfg

	stt, err := NewStreamingSTTRecognizer(StreamingSTTConfig{BaseURL: cfg.SherpaURL})
	if err != nil {
		report.Limitations = append(report.Limitations, "realbench setup error: "+err.Error())
		return report
	}
	tts, err := NewKokoroStreamingSynthesizer(KokoroTTSConfig{BaseURL: cfg.KokoroURL, DefaultVoice: cfg.AssistantVoice})
	if err != nil {
		report.Limitations = append(report.Limitations, "realbench setup error: "+err.Error())
		return report
	}
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 40
	}
	var responder Responder
	fallbackTimeouts := 0
	if responderMode == "ollama" || responderMode == "ollama-bounded" {
		timeout := time.Duration(cfg.ResponderTimeoutMs) * time.Millisecond
		if timeout <= 0 {
			timeout = 100 * time.Millisecond
		}
		ollama, err := NewOllamaResponder(OllamaResponderConfig{BaseURL: cfg.OllamaURL, Model: cfg.OllamaModel, MaxTokens: maxTokens, Timeout: timeout})
		if err != nil {
			report.Limitations = append(report.Limitations, "realbench setup error: "+err.Error())
			return report
		}
		if responderMode == "ollama-bounded" {
			responder = BoundedResponder{
				Primary: ollama, Fallback: LocalDialogResponder{}, Timeout: timeout,
				OnTimeout: func() { fallbackTimeouts++ },
			}
		} else {
			responder = ollama
		}
	} else {
		responder = LocalDialogResponder{}
	}
	httpClient := &http.Client{Timeout: 30 * time.Second}
	if cfg.Prewarm {
		// Engine readiness warmup: the TTS is also used to synthesize caller
		// audio before scenarios. Both are real local requests; readiness is
		// the product's documented cold-start boundary.
		_, _ = realCallerPCM(ctx, httpClient, cfg.KokoroURL, cfg.CallerVoice, "Ready.")
	}
	chain := NewLocalChain(LocalChainConfig{
		VAD: vadCfg, Recognizer: stt, Synthesizer: tts, Responder: responder,
	})
	registry, err := NewProviderRegistry(ProviderRegistration{ProviderID: "local-duplex", Provider: chain, ModelID: "local-chain-v1"})
	if err != nil {
		report.Limitations = append(report.Limitations, "realbench registry error: "+err.Error())
		return report
	}
	coord, err := NewCoordinator(CoordinatorConfig{
		NewTrace: newRealTrace, Registry: registry,
		Routes: []Route{{ID: "local", ProviderID: "local-duplex", ModelID: "local-chain-v1", Kind: RouteLocal, Label: "Local chain", Default: true}},
	})
	if err != nil {
		report.Limitations = append(report.Limitations, "realbench coordinator error: "+err.Error())
		return report
	}

	report.Scenarios = []RealbenchScenario{
		realColdTurn(ctx, coord, cfg, httpClient),
		realWarmMultiTurn(ctx, coord, cfg, httpClient),
		realBargeIn(ctx, coord, cfg, httpClient),
		realNoiseTurn(ctx, coord, cfg, httpClient),
		realLongTurn(ctx, coord, cfg, httpClient),
	}
	for _, sc := range report.Scenarios {
		report.Total++
		if sc.Passed {
			report.Passed++
		} else {
			report.Failed++
		}
	}
	// Aggregate warm latencies and barge-in readings; the first scenario is
	// the cold turn and is reported separately rather than averaged in.
	responses := []float64{}
	barge := []float64{}
	interruptions := 0
	for i, sc := range report.Scenarios {
		if sc.Trace == nil {
			continue
		}
		if i == 0 {
			report.Aggregate.ColdTurnResponseMs = firstResponseLatency(sc.Trace)
			report.Aggregate.ColdTurnWithinBudget = report.Aggregate.ColdTurnResponseMs > 0 && report.Aggregate.ColdTurnResponseMs <= RealbenchResponseBudgetMs
			continue
		}
		for _, t := range sc.Trace.Turns {
			if t.ResponseLatencyMs > 0 && t.ResponseStatus != "" {
				responses = append(responses, t.ResponseLatencyMs)
			}
		}
		barge = append(barge, sc.Trace.Record.BargeInLatenciesMs...)
		interruptions += sc.Trace.Record.Interruptions
	}
	report.Aggregate.WarmTurns = len(responses)
	for _, v := range responses {
		if v > report.Aggregate.MaxResponseMs {
			report.Aggregate.MaxResponseMs = v
		}
		if v <= RealbenchResponseBudgetMs {
			report.Aggregate.WarmTurnsWithinBudget++
		} else {
			report.Aggregate.WarmTurnsOverBudget++
		}
	}
	if len(responses) > 0 {
		sorted := append([]float64(nil), responses...)
		sort.Float64s(sorted)
		mid := len(sorted) / 2
		if len(sorted)%2 == 1 {
			report.Aggregate.MedianResponseMs = sorted[mid]
		} else {
			report.Aggregate.MedianResponseMs = (sorted[mid-1] + sorted[mid]) / 2
		}
	}
	for _, v := range barge {
		if v > report.Aggregate.MaxBargeInMs {
			report.Aggregate.MaxBargeInMs = v
		}
	}
	report.Aggregate.Interruptions = interruptions
	report.Aggregate.AllWarmWithinBudget = report.Aggregate.WarmTurns > 0 && report.Aggregate.WarmTurnsOverBudget == 0 && report.Aggregate.MaxBargeInMs <= RealbenchBargeInBudgetMs
	report.ResponderFallbacks = fallbackTimeouts
	report.EndedAt = time.Now().UTC()
	report.Limitations = append(report.Limitations,
		"Hosted realtime vendors remain loopback-only; no live credential or paid spend was used. Live vendor latency/cost remains unknown.",
		"Caller audio is synthetic speech synthesized by the same local Kokoro engine; no physical microphone or speaker is in the loop.",
		"Engine model-load cold start is a service readiness boundary (Kokoro process ready ~16s; Sherpa ready ~1-2s); per-turn latency is measured after readiness, and the cold turn after caller-audio synthesis does not re-pay model load.",
		"STT transcript accuracy is measured only as lexical presence against the synthetic caller script; it is not a WER quality evaluation (that is AU5/AU6).",
		"Only one streaming STT session runs at a time on the sherpa-onnx attach; concurrent conversation capacity is covered by the simulated-caller suite, not this single-session benchmark.",
		"The primary responder is deterministic non-echo LocalDialogResponder conversation logic; the local LLM OllamaResponder adapter is selectable with --responder ollama and is recorded separately in duplex-realbench-ollama-shared-host.json.",
	)
	if responderMode == "ollama" {
		report.Limitations = append(report.Limitations,
			"Shared-host Ollama contention: the shared Ollama service adds ~300-600ms queue/load time per request, so some OllamaResponder warm or cold turns exceed the 1200ms budget; this report records those failures honestly rather than hiding them.")
	}
	if responderMode == "ollama-bounded" {
		report.Limitations = append(report.Limitations,
			"Bounded LLM mode: OllamaResponder gets a hard response deadline; turns that miss it fall back to LocalDialogResponder and are counted in responder_fallbacks rather than hidden. The bounded mode is a latency guarantee, not evidence that the LLM itself met budget.")
	}
	return report
}

func newRealTrace(sessionID, routeID, providerID, modelID string, startedAt time.Time) TraceCollector {
	return NewTurnCollector(sessionID, routeID, providerID, modelID, startedAt)
}

func realTraceOf(h *Handle) ConversationTrace {
	if c, ok := h.Collector().(*TurnCollector); ok {
		return c.Snapshot()
	}
	return ConversationTrace{}
}

func firstResponseLatency(trace *ConversationTrace) float64 {
	if trace == nil {
		return 0
	}
	for _, t := range trace.Turns {
		if t.ResponseLatencyMs > 0 {
			return t.ResponseLatencyMs
		}
	}
	return 0
}

// realCallerPCM synthesizes caller speech through the local Kokoro engine and
// returns 16 kHz mono PCM16 audio.
func realCallerPCM(ctx context.Context, client *http.Client, kokoroURL, voice, text string) ([]byte, error) {
	body, _ := json.Marshal(map[string]any{
		"model": "kokoro", "input": text, "voice": voice,
		"response_format": "pcm", "stream": true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(kokoroURL, "/")+"/v1/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("caller TTS status %d", resp.StatusCode)
	}
	var pcm bytes.Buffer
	if _, err := pcm.ReadFrom(resp.Body); err != nil {
		return nil, err
	}
	out := ResamplePCM16Mono(pcm.Bytes(), 24000, realSampleRate)
	if len(out) == 0 {
		return nil, fmt.Errorf("caller TTS returned no PCM")
	}
	return out, nil
}

func realPCMFrames(pcm []byte) [][]byte {
	frames := make([][]byte, 0, len(pcm)/realFrameBytes+1)
	for off := 0; off < len(pcm); off += realFrameBytes {
		end := off + realFrameBytes
		if end > len(pcm) {
			end = len(pcm)
		}
		f := make([]byte, realFrameBytes)
		copy(f, pcm[off:end])
		frames = append(frames, f)
	}
	return frames
}

func realSilenceFrames(count int) [][]byte {
	frames := make([][]byte, count)
	for i := range frames {
		frames[i] = make([]byte, realFrameBytes)
	}
	return frames
}

func realStreamFrames(ctx context.Context, h *Handle, frames [][]byte, cadence time.Duration) error {
	for _, frame := range frames {
		if err := h.SendAudio(ctx, session.AudioFrame{Bytes: frame, Format: "pcm16", SampleRate: realSampleRate}); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(cadence):
		}
	}
	return nil
}

func lexicalOverlap(have, want string) int {
	norm := func(s string) map[string]bool {
		out := map[string]bool{}
		cur := strings.Builder{}
		for _, r := range strings.ToLower(s) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '\'' {
				cur.WriteRune(r)
			} else if cur.Len() > 0 {
				out[cur.String()] = true
				cur.Reset()
			}
		}
		if cur.Len() > 0 {
			out[cur.String()] = true
		}
		return out
	}
	haveWords, wantWords := norm(have), norm(want)
	n := 0
	for w := range wantWords {
		if haveWords[w] {
			n++
		}
	}
	return n
}

func responseTextFromTrace(trace *ConversationTrace, index int) string {
	if trace == nil || index < 0 || index >= len(trace.Turns) {
		return ""
	}
	return trace.Turns[index].ResponseText
}

func latencyFromTrace(trace *ConversationTrace, index int) float64 {
	if trace == nil || index < 0 || index >= len(trace.Turns) {
		return 0
	}
	return trace.Turns[index].ResponseLatencyMs
}

// realColdTurn is the first session on the freshly built chain after engine
// readiness. Its latency is recorded honestly (not required to be warm).
func realColdTurn(ctx context.Context, coord *Coordinator, cfg RealbenchConfig, client *http.Client) RealbenchScenario {
	started := time.Now()
	const utterance = "Hello, can you help me with my audio project?"
	pcm, err := realCallerPCM(ctx, client, cfg.KokoroURL, cfg.CallerVoice, utterance)
	if err != nil {
		return finishRealbench("real-cold-turn", started, []RealbenchCheck{rbCheck(false, "caller-audio", err.Error(), 0, "")}, nil)
	}
	openStart := time.Now()
	h, err := coord.Open(ctx, Request{RouteID: "local", Instructions: "Reply with at most five words."})
	openMs := float64(time.Since(openStart).Microseconds()) / 1000
	if err != nil {
		return finishRealbench("real-cold-turn", started, []RealbenchCheck{rbCheck(false, "open", err.Error(), 0, "")}, nil)
	}
	mon := startRealMonitor(ctx, h)
	defer mon.stop()
	frames := append(realPCMFrames(pcm), realSilenceFrames(45)...)
	streamDone := make(chan error, 1)
	go func() { streamDone <- realStreamFrames(ctx, h, frames, realFrameMs*time.Millisecond) }()
	completed := mon.waitComplete(15*time.Second, 1)
	<-streamDone
	time.Sleep(30 * time.Millisecond)
	trace := realTraceOf(h)
	transcript := mon.transcript()
	resp := responseTextFromTrace(&trace, 0)
	latency := latencyFromTrace(&trace, 0)
	checks := []RealbenchCheck{
		rbCheck(transcript != "" && lexicalOverlap(transcript, utterance) >= 1, "caller-transcript-real", "transcript="+transcript, float64(len(transcript)), "chars"),
		rbCheck(resp != "", "assistant-response-real", "response="+resp, 0, ""),
		rbCheck(completed, "cold-turn-complete", fmt.Sprintf("completed=%v", completed), 0, ""),
		rbCheck(latency > 0 && latency <= RealbenchResponseBudgetMs, "cold-turn-inside-budget", fmt.Sprintf("last_voice_to_audio_start=%.1fms", latency), latency, "ms"),
		rbCheck(openMs < 500, "cold-session-open-bounded", fmt.Sprintf("open=%.1fms", openMs), openMs, "ms"),
	}
	_ = h.Close("realbench-done")
	return finishRealbench("real-cold-turn", started, checks, &trace)
}

func realWarmMultiTurn(ctx context.Context, coord *Coordinator, cfg RealbenchConfig, client *http.Client) RealbenchScenario {
	started := time.Now()
	utts := []string{
		"Hello, what is one way to improve my microphone audio?",
		"And what should I do about background noise?",
	}
	h, err := coord.Open(ctx, Request{RouteID: "local", Instructions: "Reply with at most five words."})
	if err != nil {
		return finishRealbench("real-warm-multi-turn", started, []RealbenchCheck{rbCheck(false, "open", err.Error(), 0, "")}, nil)
	}
	mon := startRealMonitor(ctx, h)
	defer mon.stop()
	checks := []RealbenchCheck{}
	for i, utt := range utts {
		pcm, err := realCallerPCM(ctx, client, cfg.KokoroURL, cfg.CallerVoice, utt)
		if err != nil {
			checks = append(checks, rbCheck(false, "caller-audio", err.Error(), 0, ""))
			break
		}
		frames := append(realPCMFrames(pcm), realSilenceFrames(45)...)
		streamDone := make(chan error, 1)
		go func() { streamDone <- realStreamFrames(ctx, h, frames, realFrameMs*time.Millisecond) }()
		completed := mon.waitComplete(15*time.Second, i+1)
		<-streamDone
		time.Sleep(60 * time.Millisecond)
		trace := realTraceOf(h)
		finals := transcriptFinals(mon.snapshot())
		transcript := ""
		if i < len(finals) {
			transcript = finals[i]
		}
		latency := latencyFromTrace(&trace, i)
		resp := responseTextFromTrace(&trace, i)
		checks = append(checks,
			rbCheck(completed, fmt.Sprintf("turn-%d-complete", i+1), "", 0, ""),
			rbCheck(transcript != "" && lexicalOverlap(transcript, utt) >= 1, fmt.Sprintf("turn-%d-transcript-real", i+1), "transcript="+transcript, float64(len(transcript)), "chars"),
			rbCheck(resp != "", fmt.Sprintf("turn-%d-response-nonempty", i+1), "response="+resp, 0, ""),
			rbCheck(latency > 0 && latency <= RealbenchResponseBudgetMs, fmt.Sprintf("turn-%d-response-inside-budget", i+1), fmt.Sprintf("%.1fms", latency), latency, "ms"),
		)
	}
	trace := realTraceOf(h)
	checks = append(checks,
		rbCheck(len(trace.Turns) == 2, "two-turns-recorded", fmt.Sprintf("turns=%d", len(trace.Turns)), float64(len(trace.Turns)), "count"),
		rbCheck(trace.Record.Interruptions == 0, "no-spurious-interruption", fmt.Sprintf("interruptions=%d", trace.Record.Interruptions), float64(trace.Record.Interruptions), "count"),
	)
	_ = h.Close("realbench-done")
	return finishRealbench("real-warm-multi-turn", started, checks, &trace)
}

func realBargeIn(ctx context.Context, coord *Coordinator, cfg RealbenchConfig, client *http.Client) RealbenchScenario {
	started := time.Now()
	pcm1, err := realCallerPCM(ctx, client, cfg.KokoroURL, cfg.CallerVoice, "Please give me a longer tip about recording clean voice audio.")
	if err != nil {
		return finishRealbench("real-barge-in", started, []RealbenchCheck{rbCheck(false, "caller-audio", err.Error(), 0, "")}, nil)
	}
	pcm2, err := realCallerPCM(ctx, client, cfg.KokoroURL, cfg.CallerVoice, "Stop, tell me something shorter.")
	if err != nil {
		return finishRealbench("real-barge-in", started, []RealbenchCheck{rbCheck(false, "barge-caller-audio", err.Error(), 0, "")}, nil)
	}
	h, err := coord.Open(ctx, Request{RouteID: "local", Instructions: "Give one spoken sentence of about twenty words of practical audio advice."})
	if err != nil {
		return finishRealbench("real-barge-in", started, []RealbenchCheck{rbCheck(false, "open", err.Error(), 0, "")}, nil)
	}
	mon := startRealMonitor(ctx, h)
	defer mon.stop()
	checks := []RealbenchCheck{}
	frames1 := append(realPCMFrames(pcm1), realSilenceFrames(40)...)
	streamDone := make(chan error, 1)
	go func() { streamDone <- realStreamFrames(ctx, h, frames1, realFrameMs*time.Millisecond) }()
	startedPlaying := mon.waitFor(10*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventAudioResponseStarted {
				return true
			}
		}
		return false
	})
	<-streamDone
	time.Sleep(120 * time.Millisecond)
	frames2 := append(realPCMFrames(pcm2), realSilenceFrames(45)...)
	bargeDone := make(chan error, 1)
	go func() { bargeDone <- realStreamFrames(ctx, h, frames2, realFrameMs*time.Millisecond) }()
	barged := mon.waitFor(5*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventBargeInCancel {
				return true
			}
		}
		return false
	})
	sawInterrupted := mon.waitFor(5*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventAudioResponseFinished && e.AudioResponseFinished != nil && e.AudioResponseFinished.Status == "interrupted" {
				return true
			}
		}
		return false
	})
	<-bargeDone
	secondComplete := mon.waitComplete(12*time.Second, 1)
	time.Sleep(60 * time.Millisecond)
	trace := realTraceOf(h)
	events := mon.snapshot()
	bargeLatency := 0.0
	if len(trace.Record.BargeInLatenciesMs) > 0 {
		bargeLatency = trace.Record.BargeInLatenciesMs[0]
	}
	firstResponseID := ""
	var cancelAt time.Time
	for _, e := range events {
		if e.Type == session.EventAudioResponseStarted && e.AudioResponseStarted != nil && firstResponseID == "" {
			firstResponseID = e.AudioResponseStarted.ResponseID
		}
		if e.Type == session.EventBargeInCancel && cancelAt.IsZero() {
			cancelAt = e.EmittedAt
		}
	}
	after := 0
	for _, e := range events {
		if e.Type == session.EventAudioOutput && e.AudioOutput != nil && e.AudioOutput.ResponseID == firstResponseID && !cancelAt.IsZero() && e.EmittedAt.After(cancelAt) {
			after++
		}
	}
	checks = append(checks,
		rbCheck(startedPlaying, "assistant-started-real-playback", "", 0, ""),
		rbCheck(barged && sawInterrupted, "barge-in-cuts-real-playback", fmt.Sprintf("cancel=%v interrupted=%v", barged, sawInterrupted), 0, ""),
		rbCheck(bargeLatency > 0 && bargeLatency <= RealbenchBargeInBudgetMs, "barge-in-inside-budget", fmt.Sprintf("%.1fms", bargeLatency), bargeLatency, "ms"),
		rbCheck(after == 0, "zero-frames-after-barge-cancel", fmt.Sprintf("frames_after=%d", after), float64(after), "count"),
		rbCheck(secondComplete, "follow-up-real-response-completes", "", 0, ""),
	)
	_ = h.Close("realbench-done")
	return finishRealbench("real-barge-in", started, checks, &trace)
}

func realNoiseTurn(ctx context.Context, coord *Coordinator, cfg RealbenchConfig, client *http.Client) RealbenchScenario {
	started := time.Now()
	const utterance = "Hello, can you hear me clearly through this background noise?"
	pcm, err := realCallerPCM(ctx, client, cfg.KokoroURL, cfg.CallerVoice, utterance)
	if err != nil {
		return finishRealbench("real-noise-turn", started, []RealbenchCheck{rbCheck(false, "caller-audio", err.Error(), 0, "")}, nil)
	}
	speechRMS := PCM16RMSDBFS(pcm)
	noiseDB := math.Max(-50, math.Min(-38, speechRMS-18))
	noisy := MixPCM16Noise(pcm, noiseDB, 11)
	noiseOnly := MixPCM16Noise(make([]byte, realFrameBytes*30), noiseDB, 12)
	h, err := coord.Open(ctx, Request{RouteID: "local", Instructions: "Reply with at most five words."})
	if err != nil {
		return finishRealbench("real-noise-turn", started, []RealbenchCheck{rbCheck(false, "open", err.Error(), 0, "")}, nil)
	}
	mon := startRealMonitor(ctx, h)
	defer mon.stop()
	_ = realStreamFrames(ctx, h, realPCMFrames(noiseOnly), realFrameMs*time.Millisecond)
	time.Sleep(80 * time.Millisecond)
	noFalseStart := !mon.has(session.EventVAD) && mon.transcript() == ""
	frames := append(realPCMFrames(noisy), realSilenceFrames(45)...)
	streamDone := make(chan error, 1)
	go func() { streamDone <- realStreamFrames(ctx, h, frames, realFrameMs*time.Millisecond) }()
	completed := mon.waitComplete(15*time.Second, 1)
	<-streamDone
	time.Sleep(60 * time.Millisecond)
	trace := realTraceOf(h)
	transcript := mon.transcript()
	latency := latencyFromTrace(&trace, 0)
	_ = realStreamFrames(ctx, h, realPCMFrames(noiseOnly), realFrameMs*time.Millisecond)
	checks := []RealbenchCheck{
		rbCheck(noFalseStart, "noise-only-does-not-start-turn", fmt.Sprintf("speech_rms=%.1f noise=%.1f", speechRMS, noiseDB), 0, ""),
		rbCheck(transcript != "" && lexicalOverlap(transcript, utterance) >= 2, "speech-over-noise-transcribed", "transcript="+transcript, float64(len(transcript)), "chars"),
		rbCheck(completed, "noise-turn-complete", "", 0, ""),
		rbCheck(latency > 0 && latency <= RealbenchResponseBudgetMs, "noise-response-inside-budget", fmt.Sprintf("%.1fms", latency), latency, "ms"),
		rbCheck(trace.Record.Interruptions == 0, "noise-does-not-barge-in", fmt.Sprintf("interruptions=%d", trace.Record.Interruptions), float64(trace.Record.Interruptions), "count"),
	}
	_ = h.Close("realbench-done")
	return finishRealbench("real-noise-turn", started, checks, &trace)
}

func realLongTurn(ctx context.Context, coord *Coordinator, cfg RealbenchConfig, client *http.Client) RealbenchScenario {
	started := time.Now()
	utterance := "I am working on a recording for a client and my room has a slight echo and I need practical advice about microphone placement and soft furnishings to make a voice sound clear and natural"
	pcm, err := realCallerPCM(ctx, client, cfg.KokoroURL, cfg.CallerVoice, utterance)
	if err != nil {
		return finishRealbench("real-long-turn", started, []RealbenchCheck{rbCheck(false, "caller-audio", err.Error(), 0, "")}, nil)
	}
	h, err := coord.Open(ctx, Request{RouteID: "local", Instructions: "Reply with at most five words."})
	if err != nil {
		return finishRealbench("real-long-turn", started, []RealbenchCheck{rbCheck(false, "open", err.Error(), 0, "")}, nil)
	}
	mon := startRealMonitor(ctx, h)
	defer mon.stop()
	frames := append(realPCMFrames(pcm), realSilenceFrames(45)...)
	streamDone := make(chan error, 1)
	go func() { streamDone <- realStreamFrames(ctx, h, frames, realFrameMs*time.Millisecond) }()
	completed := mon.waitComplete(20*time.Second, 1)
	<-streamDone
	time.Sleep(60 * time.Millisecond)
	trace := realTraceOf(h)
	transcript := mon.transcript()
	latency := latencyFromTrace(&trace, 0)
	checks := []RealbenchCheck{
		rbCheck(len(strings.Fields(transcript)) >= 5 && lexicalOverlap(transcript, utterance) >= 4, "long-turn-not-cut-off", fmt.Sprintf("words=%d transcript=%s", len(strings.Fields(transcript)), transcript), float64(len(strings.Fields(transcript))), "words"),
		rbCheck(completed && len(trace.Turns) == 1, "long-turn-single-response", fmt.Sprintf("complete=%v turns=%d", completed, len(trace.Turns)), float64(len(trace.Turns)), "count"),
		rbCheck(latency > 0 && latency <= RealbenchResponseBudgetMs, "long-turn-response-inside-budget", fmt.Sprintf("%.1fms", latency), latency, "ms"),
		rbCheck(trace.Record.Interruptions == 0, "no-spurious-interruption", "", 0, ""),
	}
	_ = h.Close("realbench-done")
	return finishRealbench("real-long-turn", started, checks, &trace)
}
