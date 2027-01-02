package qual

import (
	. "audio-tools/internal/duplex"
	. "audio-tools/testsupport/duplexfixture"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"audio-tools/internal/session"
)

// --- unit-2 broadening: noise bursts, pauses, context, concurrency, spend ---

// scenarioLocalNoiseBurst proves an impulsive sound shorter than the minimum
// speech duration does not open a turn, while real speech over background
// noise still turns and plays through the noise without barge-in.
func scenarioLocalNoiseBurst(_ context.Context) SuiteScenario {
	started := time.Now()
	longReply := "noise and impulses do not interrupt this reply"
	chain := localChainFixture(ScriptedResponder{Replies: map[string]string{"hello": longReply}}, 0)
	coord, _ := newLocalCoordinator(chain)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	h, _ := coord.Open(ctx, Request{RouteID: "local"})
	mon := startMonitor(ctx, h)
	checks := []SuiteCheck{}
	// 60 ms loud transient (below the 100 ms minimum speech duration) then quiet.
	burst := EncodeToneSpeech("!", -120, 0.65)
	_ = streamFrames(ctx, h, append(burst, SilenceFrames(25, -40, 21)...), 20*time.Millisecond)
	time.Sleep(40 * time.Millisecond)
	noFalseStart := !hasEvent(mon.snapshot(), session.EventVAD) && !hasEvent(mon.snapshot(), session.EventTranscriptFinal)
	// Speech over steady -40 dBFS background noise.
	_ = streamFrames(ctx, h, callerFrames("hello", 34, -40, 22), 20*time.Millisecond)
	startedPlaying := mon.waitFor(5*time.Second, func(events []session.SessionEvent) bool {
		return hasEvent(events, session.EventAudioResponseStarted)
	})
	// Continue noise through playback; it must not barge in.
	_ = streamFrames(ctx, h, SilenceFrames(60, -40, 23), 20*time.Millisecond)
	completed := waitCompleteResponse(mon, 6*time.Second)
	time.Sleep(40 * time.Millisecond)
	trace := traceOf(h)
	transcript := ""
	for _, e := range mon.snapshot() {
		if e.Type == session.EventTranscriptFinal && e.TranscriptFinal != nil {
			transcript = e.TranscriptFinal.Text
		}
	}
	latency := 0.0
	if len(trace.Record.ResponseLatenciesMs) > 0 {
		latency = trace.Record.ResponseLatenciesMs[0]
	}
	checks = append(checks,
		check(noFalseStart, "impulse-below-min-speech-does-not-start-turn", "", 0, ""),
		check(transcript == "hello", "speech-over-noise-transcribed", "transcript="+transcript, 0, ""),
		check(startedPlaying && latency > 0 && latency <= DefaultSuiteBudgets.MaxResponseMs, "response-inside-budget", fmt.Sprintf("%.1fms", latency), latency, "ms"),
		check(completed && trace.Record.Interruptions == 0, "noise-does-not-barge-in", fmt.Sprintf("interruptions=%d", trace.Record.Interruptions), float64(trace.Record.Interruptions), "count"),
	)
	_ = h.Close("suite-done")
	mon.stop()
	return finishScenario("local-noise-burst", "local", started, checks, &trace, nil, nil)
}

// scenarioLocalLongTurnPause proves a natural mid-sentence pause longer than
// the silence window is held open when the partial transcript ends with a
// continuation cue (comma), keeping one complete caller turn and one response.
func scenarioLocalLongTurnPause(_ context.Context) SuiteScenario {
	started := time.Now()
	text := "this is a long turn, and it continues after a brief pause until the caller finishes speaking"
	comma := strings.Index(text, ",")
	part1, part2 := text[:comma+1], text[comma+1:]
	chain := localChainFixture(ScriptedResponder{Replies: map[string]string{text: "got the whole turn"}}, 0)
	coord, _ := newLocalCoordinator(chain)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h, _ := coord.Open(ctx, Request{RouteID: "local"})
	mon := startMonitor(ctx, h)
	checks := []SuiteCheck{}
	frames := EncodeToneSpeech(part1, -120, 0.24)
	// Cross the production silence window on a whole tone symbol. A partial
	// symbol misaligns every later character in this fixed-width test codec.
	pauseSymbols := DefaultVADConfig().EndSilenceMs/(localFrameMs*localFramesChar) + 1
	frames = append(frames, SilenceFrames(pauseSymbols*localFramesChar, -120, 31)...)
	frames = append(frames, EncodeToneSpeech(part2, -120, 0.24)...)
	frames = append(frames, SilenceFrames(34, -120, 32)...)
	_ = streamFrames(ctx, h, frames, 20*time.Millisecond)
	completed := waitCompleteResponse(mon, 8*time.Second)
	time.Sleep(40 * time.Millisecond)
	trace := traceOf(h)
	transcript := ""
	finals := 0
	for _, e := range mon.snapshot() {
		if e.Type == session.EventTranscriptFinal && e.TranscriptFinal != nil {
			finals++
			transcript = e.TranscriptFinal.Text
		}
	}
	latency := 0.0
	if len(trace.Record.ResponseLatenciesMs) > 0 {
		latency = trace.Record.ResponseLatenciesMs[0]
	}
	checks = append(checks,
		check(transcript == text && finals == 1, "mid-sentence-pause-held-open", fmt.Sprintf("finals=%d transcript=%q", finals, transcript), float64(len(transcript)), "chars"),
		check(completed && len(trace.Turns) == 1, "single-complete-response", fmt.Sprintf("complete=%v turns=%d", completed, len(trace.Turns)), float64(len(trace.Turns)), "count"),
		check(latency > 0 && latency <= DefaultSuiteBudgets.MaxResponseMs, "response-inside-budget", fmt.Sprintf("%.1fms", latency), latency, "ms"),
		check(trace.Record.Interruptions == 0, "no-spurious-interruption", fmt.Sprintf("interruptions=%d", trace.Record.Interruptions), float64(trace.Record.Interruptions), "count"),
	)
	_ = h.Close("suite-done")
	mon.stop()
	return finishScenario("local-long-turn-pause", "local", started, checks, &trace, nil, nil)
}

// scenarioLocalMultiTurnContext proves two turns share one session thread and
// the responder receives the retained history for the follow-up.
func scenarioLocalMultiTurnContext(_ context.Context) SuiteScenario {
	started := time.Now()
	responder := responderFunc(func(_ context.Context, _ Request, transcript string, history []Turn) (string, error) {
		if transcript == "hello" {
			return "first reply", nil
		}
		if len(history) > 0 {
			return "after " + history[len(history)-1].User, nil
		}
		return "no history", nil
	})
	chain := localChainFixture(responder, 0)
	coord, _ := newLocalCoordinator(chain)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	h, _ := coord.Open(ctx, Request{RouteID: "local"})
	mon := startMonitor(ctx, h)
	checks := []SuiteCheck{}
	_ = streamFrames(ctx, h, callerFrames("hello", 34, -120, 41), 20*time.Millisecond)
	firstDone := waitCompleteResponse(mon, 5*time.Second)
	_ = streamFrames(ctx, h, callerFrames("again", 34, -120, 42), 20*time.Millisecond)
	secondDone := mon.waitFor(5*time.Second, func(events []session.SessionEvent) bool {
		count := 0
		for _, e := range events {
			if e.Type == session.EventAudioResponseFinished && e.AudioResponseFinished != nil && e.AudioResponseFinished.Status == "complete" {
				count++
			}
		}
		return count >= 2
	})
	time.Sleep(40 * time.Millisecond)
	trace := traceOf(h)
	maxLatency := 0.0
	for _, v := range trace.Record.ResponseLatenciesMs {
		if v > maxLatency {
			maxLatency = v
		}
	}
	secondResponse := ""
	if len(trace.Turns) >= 2 {
		secondResponse = trace.Turns[1].ResponseText
	}
	checks = append(checks,
		check(firstDone && secondDone && len(trace.Turns) == 2, "two-turns-complete", fmt.Sprintf("first=%v second=%v turns=%d", firstDone, secondDone, len(trace.Turns)), float64(len(trace.Turns)), "count"),
		check(secondResponse == "after hello", "follow-up-uses-retained-history", "response="+secondResponse, 0, ""),
		check(maxLatency > 0 && maxLatency <= DefaultSuiteBudgets.MaxResponseMs, "both-responses-inside-budget", fmt.Sprintf("max=%.1fms", maxLatency), maxLatency, "ms"),
		check(trace.Record.Interruptions == 0, "no-spurious-interruption", "", 0, ""),
	)
	_ = h.Close("suite-done")
	mon.stop()
	return finishScenario("local-multi-turn-context", "local", started, checks, &trace, nil, nil)
}

// scenarioLocalConcurrency runs four independent local conversations in
// parallel on the shared chain and proves each gets its own exact transcript,
// reply and deadline without cross-talk.
func scenarioLocalConcurrency(_ context.Context) SuiteScenario {
	started := time.Now()
	texts := []string{"alpha", "bravo", "charlie", "delta"}
	replies := map[string]string{}
	for _, t := range texts {
		replies[t] = "reply " + t
	}
	chain := NewLocalChain(LocalChainConfig{
		VAD: DefaultVADConfig(), Recognizer: NewToneRecognizer(),
		Synthesizer: NewToneSynthesizer(), Responder: ScriptedResponder{Replies: replies},
	})
	coord, _ := newLocalCoordinator(chain)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	type result struct {
		transcript string
		response   string
		latency    float64
		completed  bool
		turns      int
		interrupt  int
		err        string
	}
	results := make([]result, len(texts))
	var wg sync.WaitGroup
	for i, text := range texts {
		wg.Add(1)
		go func(i int, text string) {
			defer wg.Done()
			h, err := coord.Open(ctx, Request{RouteID: "local"})
			if err != nil {
				results[i].err = err.Error()
				return
			}
			mon := startMonitor(ctx, h)
			defer mon.stop()
			_ = streamFrames(ctx, h, callerFrames(text, 34, -120, uint64(50+i)), 20*time.Millisecond)
			completed := waitCompleteResponse(mon, 8*time.Second)
			time.Sleep(30 * time.Millisecond)
			trace := traceOf(h)
			transcript := ""
			for _, e := range mon.snapshot() {
				if e.Type == session.EventTranscriptFinal && e.TranscriptFinal != nil {
					transcript = e.TranscriptFinal.Text
				}
			}
			res := result{transcript: transcript, completed: completed, turns: len(trace.Turns), interrupt: trace.Record.Interruptions}
			if err := trace.Qualify(chain.Route().ID); err != nil {
				res.err = err.Error()
			}
			if len(trace.Turns) > 0 {
				res.response = trace.Turns[0].ResponseText
				res.latency = trace.Turns[0].ResponseLatencyMs
			}
			results[i] = res
			_ = h.Close("suite-done")
		}(i, text)
	}
	wg.Wait()
	checks := []SuiteCheck{}
	allExact, allComplete, noCrosstalk := true, true, true
	maxLatency := 0.0
	for i, text := range texts {
		res := results[i]
		if res.err != "" || !res.completed || res.turns != 1 {
			allComplete = false
		}
		if res.transcript != text || res.response != "reply "+text {
			allExact = false
			noCrosstalk = false
		}
		if res.interrupt != 0 {
			noCrosstalk = false
		}
		if res.latency > maxLatency {
			maxLatency = res.latency
		}
	}
	checks = append(checks,
		check(allComplete, "four-concurrent-sessions-complete", fmt.Sprintf("results=%+v", results), 0, ""),
		check(allExact && noCrosstalk, "exact-transcripts-and-replies-no-crosstalk", fmt.Sprintf("results=%+v", results), 0, ""),
		check(maxLatency > 0 && maxLatency <= DefaultSuiteBudgets.MaxResponseMs, "concurrent-max-response-inside-budget", fmt.Sprintf("max=%.1fms", maxLatency), maxLatency, "ms"),
	)
	sessions := make([]map[string]any, len(results))
	for i, res := range results {
		sessions[i] = map[string]any{
			"requested": texts[i], "transcript": res.transcript, "response": res.response,
			"latency_ms": res.latency, "completed": res.completed, "turns": res.turns, "interruptions": res.interrupt,
		}
	}
	sc := finishScenario("local-concurrency", "local", started, checks, nil, nil, nil)
	sc.Evidence = map[string]any{"sessions": sessions}
	return sc
}

// scenarioHostedConcurrentSessions admits two hosted sessions concurrently
// through the shared capacity and wallet contracts and completes both turns.
func scenarioHostedConcurrentSessions(_ context.Context) SuiteScenario {
	started := time.Now()
	vendor := NewFakeRealtimeVendor(ShapeOpenAIRealtime, FakeVendorOptions{
		ResponseText:    func(t string) string { return "reply " + t },
		FirstChunkDelay: 10 * time.Millisecond, FrameCadence: 20 * time.Millisecond,
	})
	defer vendor.Close()
	adapter := NewOpenAIRealtimeAdapter("openai-realtime", "gpt-realtime-2.1", KeySourceFunc(func(context.Context) (string, error) { return "test-key-not-live", nil }))
	adapter.URL = vendor.URL()
	adapter.Pricing = &RealtimePricing{ActiveMicrosPerMinute: 60000}
	chain := localChainFixture(nil, 0)
	consent, capacity, wallet := &suiteConsent{}, &suiteCapacity{}, &suiteWallet{}
	coord, _, err := newHostedCoordinator(chain, adapter, consent, capacity, wallet)
	if err != nil {
		return finishScenario("hosted-concurrent-sessions", "openai-realtime", started, []SuiteCheck{check(false, "compose", err.Error(), 0, "")}, nil, nil, nil)
	}
	ctx := hostedContext()
	texts := []string{"hello", "world"}
	type result struct {
		transcript string
		response   string
		latency    float64
		completed  bool
		err        string
	}
	results := make([]result, len(texts))
	handles := make([]*Handle, len(texts))
	traces := make([]ConversationTrace, len(texts))
	var wg sync.WaitGroup
	for i, text := range texts {
		wg.Add(1)
		go func(i int, text string) {
			defer wg.Done()
			req := Request{RouteID: "openai-realtime", RemoteAllowed: true, Consent: true, ConsentReceipt: "receipt-au9", BudgetMicros: 50000}
			h, err := coord.Open(ctx, req)
			if err != nil {
				results[i].err = err.Error()
				return
			}
			handles[i] = h
			mon := startMonitor(ctx, h)
			defer mon.stop()
			_ = streamFrames(ctx, h, callerFrames(text, 34, -120, uint64(60+i)), 20*time.Millisecond)
			completed := mon.waitFor(8*time.Second, func(events []session.SessionEvent) bool {
				for _, e := range events {
					if e.Type == session.EventAudioResponseFinished && e.AudioResponseFinished != nil && e.AudioResponseFinished.Status == "complete" {
						return true
					}
				}
				return false
			})
			time.Sleep(30 * time.Millisecond)
			trace := traceOf(h)
			transcript := ""
			for _, e := range mon.snapshot() {
				if e.Type == session.EventTranscriptFinal && e.TranscriptFinal != nil && e.TranscriptFinal.Text != "" {
					transcript = e.TranscriptFinal.Text
				}
			}
			res := result{transcript: transcript, completed: completed}
			if len(trace.Turns) > 0 {
				res.response = trace.Turns[0].ResponseText
				res.latency = trace.Turns[0].ResponseLatencyMs
			}
			results[i] = res
			traces[i] = trace
		}(i, text)
	}
	wg.Wait()
	allComplete, allExact := true, true
	maxLatency := 0.0
	for i, text := range texts {
		if results[i].err != "" || !results[i].completed {
			allComplete = false
		}
		if results[i].transcript != text || results[i].response != "reply "+text {
			allExact = false
		}
		if results[i].latency > maxLatency {
			maxLatency = results[i].latency
		}
	}
	for _, h := range handles {
		if h != nil {
			_ = h.Close("suite-done")
		}
	}
	time.Sleep(60 * time.Millisecond)
	admitted, released := capacity.counts()
	reserved, dispatched, settled, _, retained := wallet.evidence()
	checks := []SuiteCheck{
		check(allComplete && allExact, "two-concurrent-hosted-turns-complete", fmt.Sprintf("results=%+v", results), 0, ""),
		check(maxLatency > 0 && maxLatency <= DefaultSuiteBudgets.MaxResponseMs, "concurrent-hosted-response-inside-budget", fmt.Sprintf("max=%.1fms", maxLatency), maxLatency, "ms"),
		check(vendor.Connections() == 2, "two-vendor-connections", fmt.Sprintf("connections=%d", vendor.Connections()), float64(vendor.Connections()), "connections"),
		check(reserved == 2 && dispatched == 2 && settled == 2 && retained == 0, "shared-wallet-admits-and-settles-both", fmt.Sprintf("reserved=%d dispatched=%d settled=%d retained=%d", reserved, dispatched, settled, retained), float64(settled), "holds"),
		check(admitted == 2 && released == 2, "shared-capacity-admitted-and-released-both", fmt.Sprintf("admitted=%d released=%d", admitted, released), float64(admitted), "leases"),
	}
	admission := &AdmissionEvidence{
		ConsentVerifications: consent.count(), CapacityAdmitted: admitted, CapacityReleased: released,
		WalletReserved: reserved, WalletDispatched: dispatched, WalletSettled: settled,
		ProviderConnections: vendor.Connections(),
	}
	sc := finishScenario("hosted-concurrent-sessions", "openai-realtime", started, checks, &traces[0], vendor.Events(), admission)
	sessions := make([]map[string]any, len(results))
	for i, res := range results {
		sessions[i] = map[string]any{
			"requested": texts[i], "transcript": res.transcript, "response": res.response,
			"latency_ms": res.latency, "completed": res.completed,
		}
	}
	sc.Evidence = map[string]any{"sessions": sessions}
	return sc
}

// scenarioHostedSpendCutoff proves the wallet stops a second hosted session
// when the account-credit balance is exhausted, without provider contact or a
// leaked capacity lease.
func scenarioHostedSpendCutoff(_ context.Context) SuiteScenario {
	started := time.Now()
	vendor := NewFakeRealtimeVendor(ShapeOpenAIRealtime, FakeVendorOptions{
		ResponseText: func(t string) string { return "reply " + t },
	})
	defer vendor.Close()
	adapter := NewOpenAIRealtimeAdapter("openai-realtime", "gpt-realtime-2.1", KeySourceFunc(func(context.Context) (string, error) { return "test-key-not-live", nil }))
	adapter.URL = vendor.URL()
	adapter.Pricing = &RealtimePricing{ActiveMicrosPerMinute: 60000}
	chain := localChainFixture(nil, 0)
	consent, capacity := &suiteConsent{}, &suiteCapacity{}
	wallet := &suiteWallet{creditMicros: 40500}
	coord, _, err := newHostedCoordinator(chain, adapter, consent, capacity, wallet)
	if err != nil {
		return finishScenario("hosted-spend-cutoff", "openai-realtime", started, []SuiteCheck{check(false, "compose", err.Error(), 0, "")}, nil, nil, nil)
	}
	ctx := hostedContext()
	req := Request{RouteID: "openai-realtime", RemoteAllowed: true, Consent: true, ConsentReceipt: "receipt-au9", BudgetMicros: 40000}
	h, err := coord.Open(ctx, req)
	checks := []SuiteCheck{}
	if err != nil {
		return finishScenario("hosted-spend-cutoff", "openai-realtime", started, []SuiteCheck{check(false, "first-open", err.Error(), 0, "")}, nil, nil, nil)
	}
	mon := startMonitor(ctx, h)
	_ = streamFrames(ctx, h, callerFrames("hello", 34, -120, 71), 20*time.Millisecond)
	firstComplete := mon.waitFor(6*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventAudioResponseFinished && e.AudioResponseFinished != nil && e.AudioResponseFinished.Status == "complete" {
				return true
			}
		}
		return false
	})
	time.Sleep(30 * time.Millisecond)
	trace := traceOf(h)
	mon.stop()
	_ = h.Close("suite-done")
	time.Sleep(40 * time.Millisecond)
	reserved1, dispatched1, settled1, _, _ := wallet.evidence()
	admitted1, released1 := capacity.counts()
	// Second session requests the same budget after the first settlement
	// consumed part of the account credit: the wallet must refuse before any
	// provider contact or capacity admission.
	h2, err2 := coord.Open(ctx, req)
	if h2 != nil {
		_ = h2.Close("test")
	}
	reserved2, dispatched2, settled2, _, _ := wallet.evidence()
	admitted2, released2 := capacity.counts()
	checks = append(checks,
		check(firstComplete, "first-session-completes-and-settles", fmt.Sprintf("complete=%v settled=%d spent=%d", firstComplete, settled1, wallet.spentMicros), float64(settled1), "holds"),
		check(errors.Is(err2, ErrWalletUnavailable), "exhausted-credit-refuses-second-session", fmt.Sprint(err2), 0, ""),
		check(vendor.Connections() == 1, "no-provider-contact-for-refused-session", fmt.Sprintf("connections=%d", vendor.Connections()), float64(vendor.Connections()), "connections"),
		check(reserved1 == 1 && dispatched1 == 1 && settled1 == 1 && reserved2 == 1 && dispatched2 == 1 && settled2 == 1, "wallet-not-charged-for-refused-session", fmt.Sprintf("before=(%d,%d,%d) after=(%d,%d,%d)", reserved1, dispatched1, settled1, reserved2, dispatched2, settled2), 0, ""),
		check(admitted1 == 1 && released1 == 1 && admitted2 == released2 && released2 >= released1, "capacity-not-leaked-on-refusal", fmt.Sprintf("before=(%d,%d) after=(%d,%d)", admitted1, released1, admitted2, released2), 0, ""),
	)
	admission := &AdmissionEvidence{
		ConsentVerifications: consent.count(), CapacityAdmitted: admitted2, CapacityReleased: released2,
		WalletReserved: reserved2, WalletDispatched: dispatched2, WalletSettled: settled2,
		ProviderConnections: vendor.Connections(),
	}
	refusal := ""
	if err2 != nil {
		refusal = err2.Error()
	}
	sc := finishScenario("hosted-spend-cutoff", "openai-realtime", started, checks, &trace, vendor.Events(), admission)
	sc.Evidence = map[string]any{
		"refusal_error": refusal, "second_open_succeeded": err2 == nil,
		"vendor_connections": vendor.Connections(), "wallet_spent_micros": wallet.spentMicros,
		"wallet_reserved_after": reserved2, "wallet_dispatched_after": dispatched2, "wallet_settled_after": settled2,
		"capacity_admitted_after": admitted2, "capacity_released_after": released2,
	}
	return sc
}

// scenarioHostedSpendCap proves a live hosted session is cut off when its
// budget-backed session cap elapses, and that an over-budget measured cost is
// conservatively retained as uncertain instead of settled.
func scenarioHostedSpendCap(_ context.Context) SuiteScenario {
	started := time.Now()
	vendor := NewFakeRealtimeVendor(ShapeOpenAIRealtime, FakeVendorOptions{
		ResponseText: func(t string) string { return "ok" },
	})
	defer vendor.Close()
	adapter := NewOpenAIRealtimeAdapter("openai-realtime", "gpt-realtime-2.1", KeySourceFunc(func(context.Context) (string, error) { return "test-key-not-live", nil }))
	adapter.URL = vendor.URL()
	// 60 USD/minute pricing makes the 1 s terminal usage exceed the 50,000
	// micro session budget; the session cap closes the socket at 1.5 s.
	adapter.Pricing = &RealtimePricing{ActiveMicrosPerMinute: 60000000}
	adapter.SessionCapSeconds = 1.5
	chain := localChainFixture(nil, 0)
	consent, capacity, wallet := &suiteConsent{}, &suiteCapacity{}, &suiteWallet{}
	coord, _, err := newHostedCoordinator(chain, adapter, consent, capacity, wallet)
	if err != nil {
		return finishScenario("hosted-spend-cap", "openai-realtime", started, []SuiteCheck{check(false, "compose", err.Error(), 0, "")}, nil, nil, nil)
	}
	ctx := hostedContext()
	req := Request{RouteID: "openai-realtime", RemoteAllowed: true, Consent: true, ConsentReceipt: "receipt-au9", BudgetMicros: 50000}
	h, err := coord.Open(ctx, req)
	if err != nil {
		return finishScenario("hosted-spend-cap", "openai-realtime", started, []SuiteCheck{check(false, "open", err.Error(), 0, "")}, nil, nil, nil)
	}
	mon := startMonitor(ctx, h)
	_ = streamFrames(ctx, h, callerFrames("hi", 34, -120, 72), 20*time.Millisecond)
	firstComplete := mon.waitFor(5*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventAudioResponseFinished && e.AudioResponseFinished != nil && e.AudioResponseFinished.Status == "complete" {
				return true
			}
		}
		return false
	})
	capped := mon.waitFor(4*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventProviderError && e.ProviderError != nil && strings.Contains(e.ProviderError.Message, "spend cap reached") {
				return true
			}
		}
		return false
	})
	closed := mon.waitFor(4*time.Second, func(events []session.SessionEvent) bool {
		for _, e := range events {
			if e.Type == session.EventClosed {
				return true
			}
		}
		return false
	})
	time.Sleep(250 * time.Millisecond)
	trace := traceOf(h)
	mon.stop()
	closedErr := h.SendAudio(context.Background(), session.AudioFrame{Bytes: make([]byte, 640), Format: "pcm16", SampleRate: 16000})
	reserved, dispatched, settled, _, retained := wallet.evidence()
	admitted, released := capacity.counts()
	checks := []SuiteCheck{
		check(firstComplete, "turn-completed-before-cap", "", 0, ""),
		check(capped && closed, "spend-cap-closes-session", fmt.Sprintf("capped=%v closed=%v", capped, closed), 0, ""),
		check(errors.Is(closedErr, ErrSessionClosed), "no-audio-accepted-after-cap", fmt.Sprint(closedErr), 0, ""),
		check(reserved == 1 && dispatched == 1 && settled == 0 && retained == 1, "over-budget-usage-retained-uncertain", fmt.Sprintf("reserved=%d dispatched=%d settled=%d retained=%d over=%d", reserved, dispatched, settled, retained, wallet.overBudget), float64(retained), "holds"),
		check(admitted == 1 && released == 1, "capacity-released-on-cap", fmt.Sprintf("admitted=%d released=%d", admitted, released), float64(released), "leases"),
		check(vendor.Connections() == 1, "provider-opened-once", fmt.Sprintf("connections=%d", vendor.Connections()), float64(vendor.Connections()), "connections"),
	}
	admission := &AdmissionEvidence{
		ConsentVerifications: consent.count(), CapacityAdmitted: admitted, CapacityReleased: released,
		WalletReserved: reserved, WalletDispatched: dispatched, WalletSettled: settled, WalletRetainedUncertain: retained,
		ProviderConnections: vendor.Connections(),
	}
	sc := finishScenario("hosted-spend-cap", "openai-realtime", started, checks, &trace, vendor.Events(), admission)
	sc.Evidence = map[string]any{
		"send_after_cap_error": closedErr.Error(), "wallet_over_budget_refusals": wallet.overBudget,
		"vendor_connections": vendor.Connections(), "capacity_admitted": admitted, "capacity_released": released,
	}
	return sc
}
