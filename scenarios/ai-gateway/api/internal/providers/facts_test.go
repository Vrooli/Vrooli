package providers

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingRunner answers every command with its own call number, so a test can
// tell a reused answer from a fresh one. A non-nil gate holds every call until
// it is closed.
type countingRunner struct {
	calls atomic.Int32
	fail  atomic.Bool
	gate  chan struct{}
}

func (r *countingRunner) Run(ctx context.Context, command Command) (Result, error) {
	n := r.calls.Add(1)
	if r.gate != nil {
		<-r.gate
	}
	if r.fail.Load() {
		return Result{}, &CommandError{Code: "exit_error", Command: command.String(), ExitCode: 1, Stderr: "refused"}
	}
	return Result{Stdout: string(rune('0' + n))}, nil
}

type factClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *factClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *factClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// testLifetime refreshes after 15 seconds and serves for two minutes.
var testLifetime = FactLifetime{RefreshAfter: 15 * time.Second, MaxAge: 2 * time.Minute}

func newFactFixture() (*FactCache, *countingRunner, *factClock) {
	runner := &countingRunner{}
	clock := &factClock{now: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)}
	return NewFactCache(runner, testLifetime, WithFactClock(clock.Now)), runner, clock
}

var rolesFact = Command{Name: "resource-ollama", Args: []string{"policy", "roles", "--json"}, Fact: true}

// waitForCalls waits for background refreshes, which run off the caller's path.
func waitForCalls(t *testing.T, runner *countingRunner, want int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for runner.calls.Load() < want && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := runner.calls.Load(); got != want {
		t.Fatalf("resource calls = %d, want %d", got, want)
	}
}

func TestFactCacheReusesFactsWithinTheirLifetime(t *testing.T) {
	cache, runner, clock := newFactFixture()
	first, err := cache.Run(context.Background(), rolesFact)
	if err != nil || first.Stdout != "1" {
		t.Fatalf("first read = %q, %v", first.Stdout, err)
	}
	clock.Advance(10 * time.Second)
	again, err := cache.Run(context.Background(), rolesFact)
	if err != nil || again.Stdout != "1" {
		t.Fatalf("read inside the lifetime = %q, %v; want the reused answer", again.Stdout, err)
	}
	if runner.calls.Load() != 1 {
		t.Fatalf("resource calls = %d, want 1", runner.calls.Load())
	}
	clock.Advance(testLifetime.MaxAge)
	fresh, err := cache.Run(context.Background(), rolesFact)
	if err != nil || fresh.Stdout != "2" {
		t.Fatalf("read past the maximum age = %q, %v; want a fresh answer", fresh.Stdout, err)
	}
}

// Callers that arrive a minute or more apart still plan without waiting: a
// fact past its refresh age but within its maximum age is served at once
// while it is re-read in the background.
func TestFactCacheServesAcrossIdleGapsWithoutWaiting(t *testing.T) {
	cache, runner, clock := newFactFixture()
	if _, err := cache.Run(context.Background(), rolesFact); err != nil {
		t.Fatal(err)
	}
	runner.gate = make(chan struct{})
	clock.Advance(90 * time.Second)
	served, err := cache.Run(context.Background(), rolesFact)
	if err != nil || served.Stdout != "1" {
		t.Fatalf("read after an idle gap = %q, %v; want the held answer at once", served.Stdout, err)
	}
	waitForCalls(t, runner, 2)
	close(runner.gate)
}

func TestFactCacheNeverReusesActions(t *testing.T) {
	cache, runner, _ := newFactFixture()
	action := Command{Name: "resource-ollama", Args: []string{"gateway", "embed", "--role", "embedding.default"}}
	for range 3 {
		if _, err := cache.Run(context.Background(), action); err != nil {
			t.Fatal(err)
		}
	}
	if runner.calls.Load() != 3 {
		t.Fatalf("an action ran %d times for 3 calls; actions must always reach the resource", runner.calls.Load())
	}
}

// Steady traffic should never wait on a fact refresh: past its refresh age a
// fact keeps serving while one background read replaces it.
func TestFactCacheRefreshesAheadOfExpiryWithoutBlocking(t *testing.T) {
	cache, runner, clock := newFactFixture()
	if _, err := cache.Run(context.Background(), rolesFact); err != nil {
		t.Fatal(err)
	}
	clock.Advance(20 * time.Second)
	served, err := cache.Run(context.Background(), rolesFact)
	if err != nil || served.Stdout != "1" {
		t.Fatalf("read past the refresh age = %q, %v; want the current answer served immediately", served.Stdout, err)
	}
	waitForCalls(t, runner, 2)
	clock.Advance(11 * time.Second) // younger than the refresh age again
	refreshed, err := cache.Run(context.Background(), rolesFact)
	if err != nil || refreshed.Stdout != "2" {
		t.Fatalf("read after refresh = %q, %v; want the refreshed answer", refreshed.Stdout, err)
	}
	if runner.calls.Load() != 2 {
		t.Fatalf("resource calls = %d, want 2", runner.calls.Load())
	}
}

func TestFactCacheSharesOneReadAmongConcurrentCallers(t *testing.T) {
	cache, runner, _ := newFactFixture()
	runner.gate = make(chan struct{})
	var wg sync.WaitGroup
	results := make([]string, 8)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := cache.Run(context.Background(), rolesFact)
			if err != nil {
				t.Error(err)
			}
			results[i] = result.Stdout
		}()
	}
	waitForCalls(t, runner, 1)
	close(runner.gate)
	wg.Wait()
	for _, result := range results {
		if result != "1" {
			t.Fatalf("concurrent readers saw %v; want one shared answer", results)
		}
	}
}

// A caller that gives up must not fail the others sharing its read.
func TestFactCacheCallerCancellationDoesNotFailSharedRead(t *testing.T) {
	cache, runner, _ := newFactFixture()
	runner.gate = make(chan struct{})
	cancelled, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() {
		_, err := cache.Run(cancelled, rolesFact)
		errs <- err
	}()
	waitForCalls(t, runner, 1)
	cancel()
	if err := <-errs; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller error = %v", err)
	}
	done := make(chan Result, 1)
	go func() {
		result, _ := cache.Run(context.Background(), rolesFact)
		done <- result
	}()
	close(runner.gate)
	if result := <-done; result.Stdout != "1" {
		t.Fatalf("waiting caller got %q; want the shared read's answer", result.Stdout)
	}
}

func TestFactCacheRemembersFailuresBriefly(t *testing.T) {
	cache, runner, clock := newFactFixture()
	runner.fail.Store(true)
	for range 3 {
		if _, err := cache.Run(context.Background(), rolesFact); err == nil {
			t.Fatal("a failed fact read must fail")
		}
	}
	if runner.calls.Load() != 1 {
		t.Fatalf("resource calls = %d; a failure inside its window must not be repeated", runner.calls.Load())
	}
	runner.fail.Store(false)
	clock.Advance(factFailureTTL)
	if result, err := cache.Run(context.Background(), rolesFact); err != nil || result.Stdout != "2" {
		t.Fatalf("read after the failure window = %q, %v; want recovery", result.Stdout, err)
	}
}

// A failed background refresh keeps serving the good fact it was replacing.
func TestFactCacheKeepsGoodFactWhenRefreshFails(t *testing.T) {
	cache, runner, clock := newFactFixture()
	if _, err := cache.Run(context.Background(), rolesFact); err != nil {
		t.Fatal(err)
	}
	runner.fail.Store(true)
	clock.Advance(20 * time.Second)
	if _, err := cache.Run(context.Background(), rolesFact); err != nil {
		t.Fatal(err)
	}
	waitForCalls(t, runner, 2)
	if result, err := cache.Run(context.Background(), rolesFact); err != nil || result.Stdout != "1" {
		t.Fatalf("read after a failed refresh = %q, %v; want the good fact", result.Stdout, err)
	}
}

func TestInvalidateFactsDropsOneResourceAndReportsReuse(t *testing.T) {
	cache, runner, _ := newFactFixture()
	ollama := Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Runner: cache}
	other := Command{Name: "resource-ollaya", Args: []string{"policy", "roles", "--json"}, Fact: true}
	for _, command := range []Command{rolesFact, other} {
		if _, err := cache.Run(context.Background(), command); err != nil {
			t.Fatal(err)
		}
	}
	mark := ollama.FactMark()
	if !ollama.InvalidateFacts(mark) {
		t.Fatal("a fact read before the mark was reused")
	}
	if ollama.InvalidateFacts(AnyFact) {
		t.Fatal("a second invalidation holds nothing")
	}
	if _, err := cache.Run(context.Background(), rolesFact); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Run(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	if runner.calls.Load() != 3 {
		t.Fatalf("resource calls = %d; only the invalidated resource is read again", runner.calls.Load())
	}
	if ollama.InvalidateFacts(mark) {
		t.Fatal("a fact read after the mark is the request's own read, not a reused one")
	}
	if (Adapter{Provider: ProviderOllama, CommandName: "resource-ollama", Runner: runner}).InvalidateFacts(AnyFact) {
		t.Fatal("an adapter without a fact cache holds nothing")
	}
}

// A read that started before an invalidation must not store what it read.
func TestFactReadRacingAnInvalidationIsNotStored(t *testing.T) {
	cache, runner, _ := newFactFixture()
	runner.gate = make(chan struct{})
	done := make(chan struct{})
	go func() {
		_, _ = cache.Run(context.Background(), rolesFact)
		close(done)
	}()
	waitForCalls(t, runner, 1)
	cache.Invalidate("resource-ollama", AnyFact)
	close(runner.gate)
	<-done
	if _, err := cache.Run(context.Background(), rolesFact); err != nil {
		t.Fatal(err)
	}
	if runner.calls.Load() != 2 {
		t.Fatalf("resource calls = %d; the raced read must not have been reused", runner.calls.Load())
	}
}

func TestReportedProviderTimingReadsResourceMeasurements(t *testing.T) {
	timing := reportedProviderTiming(ProviderOllama, `{"embedding":[0.1],"admission_wait_ns":1200,"provider_duration_ns":91000000,"total_duration_ns":92000000}`)
	if timing != (ProviderTiming{AdmissionWaitNS: 1200, RuntimeNS: 91000000}) {
		t.Fatalf("timing = %+v", timing)
	}
	for _, tc := range []struct {
		output string
		want   ProviderTiming
	}{
		{`{"response":"{}","total_duration_ns":42000000,"load_duration_ns":9000000,"eval_duration_ns":18000000}`, ProviderTiming{RuntimeNS: 42_000_000}},
		{`{"response":"{}","runtime_total_duration_ns":37000000}`, ProviderTiming{RuntimeNS: 37_000_000}},
	} {
		if timing := reportedProviderTiming(ProviderOllama, tc.output); timing != tc.want {
			t.Fatalf("Ollama generate output %s reported %+v; want %+v", tc.output, timing, tc.want)
		}
	}
	if timing := reportedProviderTiming(ProviderOpenRouter, `{"total_duration_ns":42000000}`); timing != (ProviderTiming{}) {
		t.Fatalf("non-Ollama provider timing = %+v; Ollama timing fields must not be inferred for other providers", timing)
	}
	for _, output := range []string{"plain text", `{"content":"no timing"}`, `{"provider_duration_ns":-5}`, `{broken`} {
		if timing := reportedProviderTiming(ProviderOllama, output); timing != (ProviderTiming{}) {
			t.Fatalf("output %q reported %+v; want zero timing", output, timing)
		}
	}
}

func TestReportedProviderTimingRetainsTypedResourceEnvelope(t *testing.T) {
	output := `{"response":"ok","admission_wait_ns":1200,"provider_duration_ns":91000000,"request_telemetry":{"contract_version":"ollama.resource.gateway.v1","operation":"generate","role":"chat.small","model":"qwen3.5:4b","runtime_profile_version":1,"context_window_tokens":4096,"requested_max_tokens":128,"admission_wait_ns":1200,"provider_duration_ns":91000000,"load_duration_ns":9000000,"prompt_eval_count":17,"prompt_eval_duration_ns":12000000,"eval_count":31,"eval_duration_ns":47000000,"total_duration_ns":72000000,"ttft_available":false,"ttft_status":"unavailable_buffered","gateway_queue_status":"outside_resource_scope","route_total_status":"outside_resource_scope","vram_status":"not_collected_by_resource","host_pressure_before":{"observed_at":"2026-11-25T12:00:00Z","mem_total_bytes":64000000000,"mem_available_bytes":32000000000,"swap_total_bytes":8000000000,"swap_free_bytes":7000000000,"cpu_some_avg10":0.4,"memory_some_avg10":0.1,"io_some_avg10":0.2},"host_pressure_after":{"observed_at":"2026-11-25T12:00:01Z","mem_total_bytes":64000000000,"mem_available_bytes":31000000000,"swap_total_bytes":8000000000,"swap_free_bytes":7000000000,"cpu_some_avg10":0.5,"memory_some_avg10":0.1,"io_some_avg10":0.3}}}`
	timing := reportedProviderTiming(ProviderOllama, output)
	if timing.AdmissionWaitNS != 1200 || timing.RuntimeNS != 91_000_000 || timing.RequestTelemetry == nil {
		t.Fatalf("timing = %+v; full versioned envelope should travel with the provider timing", timing)
	}
	got := timing.RequestTelemetry
	if got.ContractVersion != "ollama.resource.gateway.v1" || got.Operation != "generate" || got.Role != "chat.small" || got.Model != "qwen3.5:4b" || got.RuntimeProfileVersion != 1 || got.ContextWindowTokens != 4096 || got.RequestedMaxTokens != 128 || got.LoadDurationNS != 9_000_000 || got.PromptEvalCount != 17 || got.PromptEvalDurationNS != 12_000_000 || got.EvalCount != 31 || got.EvalDurationNS != 47_000_000 || got.TotalDurationNS != 72_000_000 || got.TTFTAvailable || got.TTFTStatus != "unavailable_buffered" || got.GatewayQueueStatus != "outside_resource_scope" || got.RouteTotalStatus != "outside_resource_scope" || got.VRAMStatus != "not_collected_by_resource" {
		t.Fatalf("typed resource timings/identity/missingness were lost: %+v", got)
	}
	if got.HostPressureBefore == nil || got.HostPressureAfter == nil || got.HostPressureBefore.MemAvailableBytes == nil || *got.HostPressureBefore.MemAvailableBytes != 32_000_000_000 || got.HostPressureAfter.CPUSomeAvg10 == nil || *got.HostPressureAfter.CPUSomeAvg10 != 0.5 || got.HostPressureBefore.SwapFreeBytes == nil || *got.HostPressureBefore.SwapFreeBytes != 7_000_000_000 {
		t.Fatalf("host pressure was lost or defaulted: before=%+v after=%+v", got.HostPressureBefore, got.HostPressureAfter)
	}
	if parsed := reportedProviderTiming(ProviderOpenRouter, output); parsed.RequestTelemetry != nil {
		t.Fatalf("non-Ollama provider inherited Ollama telemetry: %+v", parsed)
	}
	if parsed := reportedProviderTiming(ProviderOllama, `{"provider_duration_ns":42,"request_telemetry":{"contract_version":"future.version","provider_duration_ns":42}}`); parsed.RequestTelemetry != nil || parsed.RuntimeNS != 42 {
		t.Fatalf("unknown nested contract should stay unparsed while flat timing remains available: %+v", parsed)
	}
	if parsed := reportedProviderTiming(ProviderOllama, `{"request_telemetry":{"contract_version":"ollama.resource.gateway.v1","ttft_available":true,"ttft_duration_ns":12345678}}`); parsed.RequestTelemetry == nil || !parsed.RequestTelemetry.TTFTAvailable || parsed.RequestTelemetry.TTFTDurationNS != 12_345_678 {
		t.Fatalf("known versioned contract did not preserve observed TTFT: %+v", parsed)
	}
}

// A fact a caller relied on recently is re-read before it expires, so the
// caller returning after a quiet spell plans without waiting on resources.
func TestKeepWarmRereadsRecentlyUsedFactsBeforeTheyExpire(t *testing.T) {
	cache, runner, clock := newFactFixture()
	lifetime := FactLifetime{RefreshAfter: 15 * time.Second, MaxAge: 2 * time.Minute, KeepWarmFor: 10 * time.Minute}
	cache.lifetime = lifetime
	if _, err := cache.Run(context.Background(), rolesFact); err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Minute)
	cache.refreshNearingExpiry()
	if runner.calls.Load() != 1 {
		t.Fatalf("resource calls = %d; a fact far from expiry is left alone", runner.calls.Load())
	}
	clock.Advance(45 * time.Second) // within two passes of MaxAge
	cache.refreshNearingExpiry()
	waitForCalls(t, runner, 2)
	clock.Advance(90 * time.Second) // past the first read's MaxAge
	result, err := cache.Run(context.Background(), rolesFact)
	if err != nil || result.Stdout != "2" {
		t.Fatalf("read after the quiet spell = %q, %v; want the kept-warm answer without a wait", result.Stdout, err)
	}
	if runner.calls.Load() != 2 {
		t.Fatalf("resource calls = %d, want 2", runner.calls.Load())
	}
}

// Facts nobody uses expire: warming reads and long-unused facts are not kept.
func TestKeepWarmLeavesUnusedFactsToExpire(t *testing.T) {
	cache, runner, clock := newFactFixture()
	cache.lifetime = FactLifetime{RefreshAfter: 15 * time.Second, MaxAge: 2 * time.Minute, KeepWarmFor: 10 * time.Minute}
	if _, err := cache.Run(WithFactWarming(context.Background()), rolesFact); err != nil {
		t.Fatal(err)
	}
	clock.Advance(110 * time.Second)
	cache.refreshNearingExpiry()
	time.Sleep(20 * time.Millisecond)
	if runner.calls.Load() != 1 {
		t.Fatalf("resource calls = %d; a fact only warmed, never used, is not kept warm", runner.calls.Load())
	}
}

// Start-up warming reads every adapter's inventory and resolves its local
// roles, so the first request finds them held.
func TestWarmFactsReadsInventoriesAndLocalResolutions(t *testing.T) {
	inner := &scriptedRunner{results: map[string]string{
		"resource-ollama policy roles --json":                            `{"roles":[{"role":"embedding.default","model":"nomic-embed-text:latest","locality":"local","capabilities":["embedding"]}]}`,
		"resource-ollama models inventory --json":                        `{"models":[{"name":"nomic-embed-text:latest","digest":"d"}]}`,
		"resource-ollama policy resolve --role embedding.default --json": `{"role":"embedding.default","model":"nomic-embed-text:latest","locality":"local"}`,
		"resource-openrouter policy roles --json":                        `{"roles":[{"role":"chat.default","model":"m","locality":"remote","capabilities":["chat"]}]}`,
	}}
	cache := NewFactCache(inner, DefaultFactLifetime)
	adapters := []Adapter{
		{Provider: ProviderOllama, CommandName: "resource-ollama", Locality: "local", Runner: cache},
		{Provider: ProviderOpenRouter, CommandName: "resource-openrouter", Locality: "remote", Runner: cache},
	}
	WarmFacts(context.Background(), adapters)
	warmed := inner.count()
	for _, want := range []string{"resource-ollama policy roles --json", "resource-ollama policy resolve --role embedding.default --json", "resource-openrouter policy roles --json"} {
		if inner.calls(want) == 0 {
			t.Fatalf("warming did not read %q", want)
		}
	}
	if inner.calls("resource-openrouter policy resolve") != 0 {
		t.Fatal("remote roles are resolved only when routed to")
	}
	if _, err := adapters[0].ResolveRole(context.Background(), "embedding.default"); err != nil {
		t.Fatal(err)
	}
	if inner.count() != warmed {
		t.Fatal("the first request after warming must not read the resource again")
	}
}

// scriptedRunner is a minimal concurrent fixture runner keyed by command line.
type scriptedRunner struct {
	mu      sync.Mutex
	results map[string]string
	seen    []string
}

func (m *scriptedRunner) Run(_ context.Context, command Command) (Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen = append(m.seen, command.String())
	if out, ok := m.results[command.String()]; ok {
		return Result{Stdout: out}, nil
	}
	return Result{}, &CommandError{Code: "missing_fixture", Command: command.String(), ExitCode: -1}
}

func (m *scriptedRunner) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.seen)
}

func (m *scriptedRunner) calls(prefix string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, line := range m.seen {
		if len(line) >= len(prefix) && line[:len(prefix)] == prefix {
			n++
		}
	}
	return n
}
