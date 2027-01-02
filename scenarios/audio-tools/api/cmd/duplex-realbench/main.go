// Command duplex-realbench runs the bounded real-engine local conversation
// benchmark: real streaming STT (sherpa-onnx), real local TTS (Kokoro) and a
// real non-echo local LLM responder (Ollama). It records timestamped traces,
// response and barge-in latencies, and honest pass/fail against the shared
// 1200 ms / 600 ms conversation budgets.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	qual "audio-tools/cmd/duplex-realbench/qual"
)

func main() {
	cfg := qual.DefaultRealbenchConfig()
	out := flag.String("out", "", "path to write the JSON report")
	flag.StringVar(&cfg.SherpaURL, "sherpa-url", cfg.SherpaURL, "sherpa-onnx local streaming STT base URL")
	flag.StringVar(&cfg.KokoroURL, "kokoro-url", cfg.KokoroURL, "Kokoro local TTS base URL")
	flag.StringVar(&cfg.OllamaURL, "ollama-url", cfg.OllamaURL, "Ollama local responder base URL")
	flag.StringVar(&cfg.OllamaModel, "ollama-model", cfg.OllamaModel, "local Ollama model")
	flag.StringVar(&cfg.CallerVoice, "caller-voice", cfg.CallerVoice, "Kokoro voice for the simulated caller")
	flag.StringVar(&cfg.AssistantVoice, "assistant-voice", cfg.AssistantVoice, "Kokoro voice for assistant playback")
	flag.IntVar(&cfg.EndSilenceMs, "vad-end-silence-ms", cfg.EndSilenceMs, "VAD silence window ending a turn")
	flag.IntVar(&cfg.MaxTokens, "max-tokens", cfg.MaxTokens, "Ollama response token bound")
	flag.StringVar(&cfg.ResponderMode, "responder", cfg.ResponderMode, "local responder adapter: dialog, ollama, or ollama-bounded")
	flag.IntVar(&cfg.ResponderTimeoutMs, "responder-timeout-ms", cfg.ResponderTimeoutMs, "hard deadline for the bounded Ollama responder before local fallback")
	flag.StringVar(&cfg.PlacementNote, "placement-note", cfg.PlacementNote, "engine placement description recorded in the report")
	flag.BoolVar(&cfg.Prewarm, "prewarm", cfg.Prewarm, "warm the local TTS before scenarios")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	report := qual.RunRealbench(ctx, cfg)
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "marshal:", err)
		os.Exit(1)
	}
	if *out != "" {
		if err := os.WriteFile(*out, data, 0o600); err != nil {
			fmt.Fprintln(os.Stderr, "write:", err)
			os.Exit(1)
		}
	}
	fmt.Printf("duplex-realbench: %d scenarios, %d passed, %d failed\n", report.Total, report.Passed, report.Failed)
	for _, sc := range report.Scenarios {
		status := "PASS"
		if !sc.Passed {
			status = "FAIL"
		}
		fmt.Printf("  %s %-24s %.0fms\n", status, sc.Name, sc.DurationMs)
		for _, f := range sc.Failures {
			fmt.Printf("      - %s\n", f)
		}
		for _, c := range sc.Checks {
			if c.Unit == "ms" {
				fmt.Printf("      %s: %s %.1fms\n", c.Name, map[bool]string{true: "PASS", false: "FAIL"}[c.Passed], c.Value)
			}
		}
	}
	fmt.Printf("aggregate: warm_turns=%d max_response=%.1fms median=%.1fms max_barge_in=%.1fms within_budget=%d over=%d all_warm=%v cold_response=%.1fms\n",
		report.Aggregate.WarmTurns, report.Aggregate.MaxResponseMs, report.Aggregate.MedianResponseMs,
		report.Aggregate.MaxBargeInMs, report.Aggregate.WarmTurnsWithinBudget, report.Aggregate.WarmTurnsOverBudget,
		report.Aggregate.AllWarmWithinBudget, report.Aggregate.ColdTurnResponseMs)
	if report.Failed > 0 {
		os.Exit(2)
	}
}
