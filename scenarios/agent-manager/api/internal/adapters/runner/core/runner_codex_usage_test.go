package core

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/codecs"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

func TestDurableCodexPreservesBillingAndTerminalUsage(t *testing.T) {
	for _, continuation := range []bool{false, true} {
		t.Run(fmt.Sprintf("continue=%v", continuation), func(t *testing.T) {
			codec := availableTestCodec{codecs.NewCodexForTest()}
			launcher := &fakeLauncher{stdout: "{\"type\":\"turn.started\"}\n{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":11,\"output_tokens\":3,\"cached_input_tokens\":2}}\n"}
			r := newRunnerForTest(t, codec, launcher)
			sink := &recordingSink{}
			stdout, err := os.CreateTemp(t.TempDir(), "transcript-*.ndjson")
			if err != nil {
				t.Fatal(err)
			}
			defer stdout.Close()
			if continuation {
				if _, err := io.WriteString(stdout, "{\"type\":\"turn.completed\",\"usage\":{\"input_tokens\":999}}\n"); err != nil {
					t.Fatal(err)
				}
			}
			cfg := domain.DefaultRunConfig()
			cfg.Model = "saved-model"
			cfg.Billing = domain.BillingSnapshot{Basis: domain.ChargeBasisSubscription, Mode: domain.BillingModeSubscription, Source: "saved-owner-policy"}
			transcript := &runner.TranscriptConfig{TranscriptPath: stdout.Name(), StdoutFile: stdout}
			var result *runner.ExecuteResult
			if continuation {
				result, err = r.Continue(t.Context(), runner.ContinueRequest{RunID: uuid.New(), SessionID: "same-session", Prompt: "continue", EventSink: sink, ResolvedConfig: cfg, Transcript: transcript})
			} else {
				result, err = r.Execute(t.Context(), runner.ExecuteRequest{RunID: uuid.New(), Prompt: "fixture", EventSink: sink, ResolvedConfig: cfg, Transcript: transcript})
			}
			if err != nil || result == nil || !result.Success {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			usageCount, chargeCount := 0, 0
			for _, event := range sink.snapshot() {
				switch data := event.Data.(type) {
				case *domain.UsageEventData:
					usageCount++
					// A fresh execution owns the thread counter from zero; a
					// continuation's counter covers earlier turns, so no amount.
					counter, amount := domain.UsageCounters{InputTokens: 9, OutputTokens: 3, CacheReadTokens: 2}, domain.UsageCounters{}
					if !continuation {
						amount = counter
					}
					if data.Model != "saved-model" || !data.ReconciliationAuthority || data.Cumulative == nil || *data.Cumulative != counter || data.Counters() != amount || data.Turns != 1 {
						t.Fatalf("lost terminal usage attribution: %+v", data)
					}
					// The receipt carries the authoritative zero charge once.
					if data.Charge == nil || data.Charge.Model != "saved-model" || data.Charge.Basis != domain.ChargeBasisSubscription || data.Charge.AmountMicroUSD == nil || *data.Charge.AmountMicroUSD != 0 {
						t.Fatalf("lost terminal billing attribution: %+v", data.Charge)
					}
				case *domain.ChargeEventData:
					chargeCount++
				}
			}
			if usageCount != 1 || chargeCount != 0 {
				t.Fatalf("usage=%d charge=%d", usageCount, chargeCount)
			}
		})
	}
}

func TestDurableCodexContinueNamesSessionAndNeverCountsPriorCumulative(t *testing.T) {
	// A continuation's first counter covers earlier turns: no amount, never usage.
	stdout := strings.Join([]string{
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":155,"cached_input_tokens":50,"output_tokens":35}}}}`,
		`{"type":"event_msg","payload":{"type":"task_complete"}}`,
	}, "\n") + "\n"
	codec := availableTestCodec{codecs.NewCodexForTest()}
	r := newRunnerForTest(t, codec, &fakeLauncher{stdout: stdout})
	sink := &recordingSink{}
	file, err := os.CreateTemp(t.TempDir(), "transcript-*.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	result, err := r.Continue(t.Context(), runner.ContinueRequest{
		RunID: uuid.New(), SessionID: "same-session", Prompt: "continue", EventSink: sink,
		ResolvedConfig: domain.DefaultRunConfig(),
		Transcript:     &runner.TranscriptConfig{TranscriptPath: file.Name(), StdoutFile: file},
	})
	if err != nil || result == nil || !result.Success {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	want, reports := domain.UsageCounters{InputTokens: 105, CacheReadTokens: 50, OutputTokens: 35}, 0
	for _, event := range sink.snapshot() {
		usage, ok := event.Data.(*domain.UsageEventData)
		if !ok {
			continue
		}
		reports++
		if usage.SessionID != "same-session" || usage.Cumulative == nil || *usage.Cumulative != want || usage.Counters().Total() != 0 {
			t.Fatalf("continuation usage = %+v cumulative=%+v; want the named session's counter with no amount", usage, usage.Cumulative)
		}
	}
	if reports == 0 {
		t.Fatal("continuation emitted no usage report")
	}
}

// recoveringCodexCodec exposes the concrete Codex codec, including its
// optional interrupted-usage recovery, with availability forced for tests.
type recoveringCodexCodec struct{ *codecs.Codex }

func (recoveringCodexCodec) Available(context.Context) (bool, string) { return true, "fixture" }

// TestDurableCodexRecoversUsageOfAStoppedTurn covers a park: the process ends
// mid-turn, so the stream never prints turn.completed and the turn's usage is
// read back from the run-scoped rollout. A completed turn keeps only its
// streamed receipt.
func TestDurableCodexRecoversUsageOfAStoppedTurn(t *testing.T) {
	const session = "01a116b2-513b-7492-bb3f-bcbb2f784da8"
	for _, completed := range []bool{false, true} {
		t.Run(fmt.Sprintf("completed=%v", completed), func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, "sessions", "2026", "10", "07")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			rollout := strings.Join([]string{
				`{"timestamp":"` + now.Add(time.Second).Format(time.RFC3339Nano) + `","type":"event_msg","payload":{"type":"task_started","turn_id":"t"}}`,
				`{"timestamp":"` + now.Add(2*time.Second).Format(time.RFC3339Nano) + `","type":"token_usage_record","payload":{"turn_id":"t","turn_token_usage":{"input_tokens":50,"cached_input_tokens":20,"output_tokens":5}}}`,
				`{"timestamp":"` + now.Add(3*time.Second).Format(time.RFC3339Nano) + `","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c","output":"PARKED"}}`,
			}, "\n") + "\n"
			if err := os.WriteFile(filepath.Join(dir, "rollout-x-"+session+".jsonl"), []byte(rollout), 0o600); err != nil {
				t.Fatal(err)
			}
			stdout := `{"type":"thread.started","thread_id":"` + session + `"}` + "\n" + `{"type":"turn.started"}` + "\n"
			if completed {
				stdout += `{"type":"turn.completed","usage":{"input_tokens":11,"output_tokens":3,"cached_input_tokens":2}}` + "\n"
			}
			r := newRunnerForTest(t, recoveringCodexCodec{codecs.NewCodexForTest()}, &fakeLauncher{stdout: stdout})
			sink := &recordingSink{}
			transcript, err := os.CreateTemp(t.TempDir(), "transcript-*.ndjson")
			if err != nil {
				t.Fatal(err)
			}
			defer transcript.Close()
			cfg := domain.DefaultRunConfig()
			cfg.Model = "gpt-6-luna"
			result, err := r.Execute(t.Context(), runner.ExecuteRequest{
				RunID: uuid.New(), Prompt: "fixture", EventSink: sink, ResolvedConfig: cfg,
				Environment: map[string]string{"CODEX_HOME": home},
				Transcript:  &runner.TranscriptConfig{TranscriptPath: transcript.Name(), StdoutFile: transcript},
			})
			if err != nil || result == nil {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			var usage []*domain.UsageEventData
			for _, event := range sink.snapshot() {
				if data, ok := event.Data.(*domain.UsageEventData); ok {
					usage = append(usage, data)
				}
			}
			if len(usage) != 1 {
				t.Fatalf("usage events = %d, want exactly one: %+v", len(usage), usage)
			}
			if completed {
				if usage[0].InputTokens != 9 || !usage[0].ReconciliationAuthority || usage[0].ReconciliationSource != "" {
					t.Fatalf("a completed turn must keep only its streamed receipt: %+v", usage[0])
				}
				return
			}
			if usage[0].InputTokens != 30 || usage[0].CacheReadTokens != 20 || usage[0].OutputTokens != 5 || usage[0].ReconciliationAuthority {
				t.Fatalf("stopped turn usage = %+v, want the rollout's completed calls as a lower bound", usage[0])
			}
			if result.Metrics.TokensInput != 30 || result.Metrics.TokensOutput != 5 {
				t.Fatalf("recovered usage missing from invocation metrics: %+v", result.Metrics)
			}
		})
	}
}

// TestDurableCodexCodecPipeNativeQuotaFrame exercises the managed codec-pipe
// path: launcher stdout is written to the durable transcript, tailed by the
// runner, and parsed by Codex's stateful native rollout adapter. It does not
// launch a provider or inspect provider credentials.
func TestDurableCodexCodecPipeNativeQuotaFrame(t *testing.T) {
	codec := availableTestCodec{codecs.NewCodexForTest()}
	launcher := &fakeLauncher{stdout: `{"timestamp":"2026-09-13T12:00:00Z","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"primary":{"used_percent":42.5,"window_minutes":300,"resets_at":1789300000}}}}` + "\n" + `{"timestamp":"2026-09-13T12:00:01Z","type":"event_msg","payload":{"type":"turn_completed"}}` + "\n"}
	r := newRunnerForTest(t, codec, launcher)
	sink := &recordingSink{}
	stdout, err := os.CreateTemp(t.TempDir(), "codex-quota-transcript-*.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	cfg := domain.DefaultRunConfig()
	cfg.RunnerType = domain.RunnerTypeCodex
	cfg.Model = "codex-test-model"
	runID := uuid.New()
	result, err := r.Execute(context.Background(), runner.ExecuteRequest{
		RunID: runID, Prompt: "metadata-only native quota fixture", WorkingDir: t.TempDir(),
		ResolvedConfig: cfg, EventSink: sink,
		Transcript: &runner.TranscriptConfig{TranscriptPath: stdout.Name(), StdoutFile: stdout},
	})
	if err != nil || result == nil || !result.Success {
		t.Fatalf("durable codec-pipe result=%+v err=%v", result, err)
	}
	var quota []*domain.RateLimitEventData
	for _, event := range sink.snapshot() {
		if data, ok := event.Data.(*domain.RateLimitEventData); ok {
			quota = append(quota, data)
		}
	}
	if len(quota) != 1 {
		t.Fatalf("native quota frame count=%d, want one: %+v", len(quota), sink.snapshot())
	}
	if quota[0].Provider != "openai" || quota[0].Pool != "primary" || quota[0].UsedPercent == nil || *quota[0].UsedPercent != 42.5 || quota[0].WindowMinutes != 300 {
		t.Fatalf("native quota metadata was not retained: %+v", quota[0])
	}
}
