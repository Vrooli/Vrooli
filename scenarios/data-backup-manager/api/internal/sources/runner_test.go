package sources

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// TestMain lets this program also be the command that the test below stops.
func TestMain(m *testing.M) {
	file := os.Getenv("DBM_TEST_STOPPED_COMMAND")
	if file == "" {
		os.Exit(m.Run())
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	_ = os.WriteFile(file, []byte("started"), 0o600)
	<-stop
	_ = os.WriteFile(file, []byte("asked"), 0o600)
	if os.Getenv("DBM_TEST_IGNORES") != "" {
		time.Sleep(time.Minute)
	}
}

func TestAStoppedCommandMayEndItsWorkAndIsKilledIfItDoesNot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ends a command without asking")
	}
	for name, ignores := range map[string]string{"ends itself": "", "ignores it": "yes"} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "said")
			t.Setenv("DBM_TEST_STOPPED_COMMAND", file)
			t.Setenv("DBM_TEST_IGNORES", ignores)
			ctx, stop := context.WithCancel(t.Context())
			go func() {
				for said := ""; said == ""; time.Sleep(time.Millisecond) {
					raw, _ := os.ReadFile(file)
					said = string(raw)
				}
				stop()
			}()
			patience := 20 * time.Second
			if ignores != "" {
				patience = 200 * time.Millisecond
			}
			began := time.Now()
			_, err := runCommand(ctx, patience, os.Args[0])
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("the stopped command says %v", err)
			}
			if took := time.Since(began); took > 10*time.Second {
				t.Fatalf("it took %s", took)
			}
			if said, _ := os.ReadFile(file); string(said) != "asked" {
				t.Fatalf("the command was not asked to stop: %q", said)
			}
		})
	}
}
