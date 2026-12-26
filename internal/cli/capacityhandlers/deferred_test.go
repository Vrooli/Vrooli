package capacityhandlers

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
)

// Submitting an id that is already waiting fails (a non-zero exit) with a
// message naming the id; a cancelled id may be submitted again.
func TestDeferRefusesAnIDThatIsAlreadyQueued(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var stdout bytes.Buffer
	deps := rootcli.HandlerDeps[string]{
		HomeDir:      func(string) (string, error) { return home, nil },
		Stdout:       func(string) io.Writer { return &stdout },
		OutputFormat: func(string) (cliout.Format, error) { return cliout.FormatHuman, nil },
	}
	submit := deferHandler(deps)
	args := []string{"--id", "big-train", "--ram", "64MiB", "--run", "1h", "--after", "24h", "--", "true"}
	if err := submit("ctx", args); err != nil {
		t.Fatalf("first submit: %v", err)
	}
	err := submit("ctx", args)
	if err == nil || !strings.Contains(err.Error(), "big-train") || !strings.Contains(err.Error(), "already in the queue") {
		t.Fatalf("second submit error = %v, want a refusal naming big-train", err)
	}
	if err := queueHandler(deps)("ctx", []string{"cancel", "big-train"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "canceled: canceled by the operator") || strings.Contains(stdout.String(), "waiting:") {
		t.Fatalf("cancel output = %q, want the job shown as canceled, not waiting", stdout.String())
	}
	stdout.Reset()
	if err := queueHandler(deps)("ctx", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "waiting (0)") || !strings.Contains(stdout.String(), "big-train  true  canceled") {
		t.Fatalf("queue = %q, want big-train listed under finished as canceled", stdout.String())
	}
	if err := submit("ctx", args); err != nil {
		t.Fatalf("resubmit after cancel: %v", err)
	}
}
