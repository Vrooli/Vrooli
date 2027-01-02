package capacityhandlers

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/capacitycli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
)

// queueCLI runs queue verbs against a queue of its own.
func queueCLI(t *testing.T) func(id capacitycli.CommandID, args ...string) (string, error) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	var stdout bytes.Buffer
	handlers := queueHandlers(rootcli.HandlerDeps[string]{
		HomeDir:      func(string) (string, error) { return home, nil },
		Stdout:       func(string) io.Writer { return &stdout },
		OutputFormat: func(string) (cliout.Format, error) { return cliout.FormatHuman, nil },
	})
	return func(id capacitycli.CommandID, args ...string) (string, error) {
		stdout.Reset()
		err := handlers[id]("ctx", args)
		return stdout.String(), err
	}
}

// An id is remembered for good, so repeating a submit is safe at any time: it
// queues nothing and shows the first record, also after that one ended.
func TestSubmittingAnIDTwiceShowsTheFirstRecord(t *testing.T) {
	run := queueCLI(t)
	args := []string{"--id", "big-train", "--ram", "64MiB", "--run", "1h", "--after", "24h", "--", "true"}
	if out, err := run(capacitycli.CommandDefer, args...); err != nil || !strings.Contains(out, "queued big-train") {
		t.Fatalf("first submit = %q, %v", out, err)
	}
	if out, err := run(capacitycli.CommandDefer, args...); err != nil || !strings.Contains(out, "already known") {
		t.Fatalf("second submit = %q, %v", out, err)
	}
	if out, err := run(capacitycli.CommandJobCancel, "big-train"); err != nil || !strings.Contains(out, "canceled by a person") {
		t.Fatalf("cancel = %q, %v", out, err)
	}
	if out, err := run(capacitycli.CommandDefer, args...); err != nil || !strings.Contains(out, "already known: it is canceled") {
		t.Fatalf("submit after the cancel = %q, %v", out, err)
	}
	if out, err := run(capacitycli.CommandDefer, append([]string{"--next-round"}, args...)...); err != nil || !strings.Contains(out, "queued big-train#2") {
		t.Fatalf("next round = %q, %v", out, err)
	}
	out, err := run(capacitycli.CommandQueue)
	if err != nil || !strings.Contains(out, "waiting (1)") || !strings.Contains(out, "big-train  true  canceled") {
		t.Fatalf("queue = %q, %v", out, err)
	}
}

func TestAWaitingJobCanBeMovedAndGivenMoreTime(t *testing.T) {
	run := queueCLI(t)
	if _, err := run(capacitycli.CommandDefer, "--id", "nightly", "--ram", "64MiB", "--run", "1h", "--limit", "2h", "--after", "24h", "--", "true"); err != nil {
		t.Fatal(err)
	}
	if out, err := run(capacitycli.CommandJobNow, "nightly"); err != nil || !strings.Contains(out, "starts now") {
		t.Fatalf("job-now = %q, %v", out, err)
	}
	if out, err := run(capacitycli.CommandJobReschedule, "nightly", "--at", "3h"); err != nil || !strings.Contains(out, "starts at") {
		t.Fatalf("job-reschedule = %q, %v", out, err)
	}
	if out, err := run(capacitycli.CommandJobExtend, "nightly", "--limit", "4h"); err != nil || !strings.Contains(out, "stopped after 4h") {
		t.Fatalf("job-extend = %q, %v", out, err)
	}
}

// A computer's person decides whether agents may run work on it, and has not
// said yes until they do.
func TestAnAgentsWorkIsRefusedUntilThePersonAllowsAgents(t *testing.T) {
	run := queueCLI(t)
	_, err := run(capacitycli.CommandDefer, "--ram", "64MiB", "--run", "1m", "--asked-by", "agent:codex", "--", "true")
	if !errors.Is(err, capacityapp.ErrAgentsNotAllowed) {
		t.Fatalf("err = %v, want agents refused", err)
	}
	if out, _ := run(capacitycli.CommandQueue); !strings.Contains(out, "waiting (0)") {
		t.Fatalf("queue = %q, want nothing queued", out)
	}
}
