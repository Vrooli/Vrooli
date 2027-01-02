package lifecycle

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// BenchmarkBlockingWait measures reader cost across two minutes of virtual
// startup. A real SQLite writer commits the result independently of the reader.
func BenchmarkBlockingWait(b *testing.B) {
	root, home := b.TempDir(), b.TempDir()
	dir := filepath.Join(root, "scenarios", "worker", ".vrooli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(`{"service":{"name":"worker"}}`), 0600); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	writer, err := scenarioruntime.NewSQLiteStore(ctx, scenarioruntime.Config{HomeDir: home})
	if err != nil {
		b.Fatal(err)
	}
	defer writer.Close()
	clock := newFakeAwaitClock()
	polls, opens := 0, 0
	runner, err := newRunnerWithDeps(root, home, io.Discard, io.Discard, lifecycleDeps{
		now: clock.Now, isPIDRunning: func(int) bool { polls++; return true },
	})
	if err != nil {
		b.Fatal(err)
	}
	open := runner.runtimeDeps().runtimeRegistry
	runner.deps.runtimeRegistry = func(ctx context.Context, home string) (scenarioRuntimeStore, error) { opens++; return open(ctx, home) }
	pid := os.Getpid()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		op, err := writer.BeginStartOperation(ctx, scenarioruntime.StartOperation{Scenario: "worker", Operation: "start", InitiatorPID: &pid})
		if err != nil {
			b.Fatal(err)
		}
		finish := clock.Now().Add(2 * time.Minute)
		runner.deps.sleep = func(d time.Duration) {
			clock.Sleep(d)
			if !clock.Now().Before(finish) {
				op.Status = scenarioruntime.StartOperationStatusFailed
				op.Error = "expected terminal result"
				op.FinishedAt = &finish
				if _, err := writer.UpdateStartOperation(ctx, op); err != nil {
					b.Fatal(err)
				}
			}
		}
		b.StartTimer()
		result, err := runner.WaitScenario("worker", WaitOptions{Timeout: 3 * time.Minute})
		if err != nil || result.Verdict != WaitVerdictFailed || result.Operation == nil || result.Operation.OperationID != op.OperationID {
			b.Fatalf("%+v %v", result, err)
		}
	}
	b.ReportMetric(float64(opens)/float64(b.N), "opens/op")
	b.ReportMetric(float64(polls)/float64(b.N), "running-reads/op")
}
