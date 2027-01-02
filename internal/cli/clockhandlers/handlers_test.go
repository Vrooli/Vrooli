package clockhandlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.RunWithIsolatedStorage(m)) }

func jobs(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root, home := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "scenarios"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	run := RootHandler(rootcli.HandlerDeps[context.Context]{
		Root:             func(context.Context) string { return root },
		Globals:          func(context.Context) rootcli.GlobalOptions { return rootcli.GlobalOptions{} },
		HomeDir:          func(context.Context) (string, error) { return home, nil },
		OperationContext: func(ctx context.Context) context.Context { return ctx },
		Stdout:           func(context.Context) io.Writer { return &out },
		Stderr:           func(context.Context) io.Writer { return io.Discard },
	})
	err := run(t.Context(), args)
	return out.String(), err
}

func TestANewComputerHasNoJobsAndNoHistory(t *testing.T) {
	for command, key := range map[string]string{"list": "jobs", "history": "runs"} {
		said, err := jobs(t, command, "--json")
		if err != nil {
			t.Fatalf("%s: %v", command, err)
		}
		var answer map[string][]any
		if err := json.Unmarshal([]byte(said), &answer); err != nil || answer[key] == nil || len(answer[key]) != 0 {
			t.Errorf("%s = %s, want an empty list in %q (%v)", command, said, key, err)
		}
	}
}

func TestWrongJobRequestsSayWhatIsWrong(t *testing.T) {
	for line, want := range map[string]string{
		"run nightly":       "there is no job with that name",
		"run":               "job",
		"history --limit 0": "--limit",
	} {
		if _, err := jobs(t, strings.Fields(line)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("jobs %s = %v, want %q", line, err, want)
		}
	}
}
