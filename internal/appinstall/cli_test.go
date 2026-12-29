package appinstall

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// vrooliThatPrints is a command that notes its arguments and prints lines.
func vrooliThatPrints(t *testing.T, code string, lines ...any) (CLI, func() string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	dir := t.TempDir()
	output, err := os.Create(filepath.Join(dir, "output"))
	if err != nil {
		t.Fatal(err)
	}
	defer output.Close()
	for _, line := range lines {
		if text, ok := line.(string); ok {
			if _, err := output.WriteString(text + "\n"); err != nil {
				t.Fatal(err)
			}
		} else if err := json.NewEncoder(output).Encode(line); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\necho \"$@\" > " + dir + "/args\ncat " + dir + "/output\necho broken >&2\nexit " + code + "\n"
	binary := filepath.Join(dir, "vrooli")
	if err := os.WriteFile(binary, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return CLI{Binary: binary}, func() string {
		data, err := os.ReadFile(filepath.Join(dir, "args"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func TestCLIFollowsProgressAndReturnsTheOutcome(t *testing.T) {
	cli, args := vrooliThatPrints(t, "0", "a note that is not for programs",
		Line{Progress: &Progress{Step: StepDownload}}, Line{Progress: &Progress{Step: StepStart}}, Line{Outcome: &Outcome{App: "tide-notes", Returned: true}})
	var steps []Step
	outcome, err := cli.Apply(t.Context(), Wish{Action: ActionRemove, App: "tide-notes", DeleteData: true}, "abc", func(p Progress) { steps = append(steps, p.Step) })
	if err != nil || !outcome.Returned || !slices.Equal(steps, []Step{StepDownload, StepStart}) {
		t.Fatalf("outcome %+v, steps %v: %v", outcome, steps, err)
	}
	if got := args(); got != "scenario remove tide-notes --delete-data --plan abc --json\n" {
		t.Fatalf("asked for %q", got)
	}
}

func TestCLIKeepsTheKindOfAFailure(t *testing.T) {
	for _, known := range []error{ErrPlanChanged, ErrBlocked, ErrBusy} {
		failure := NewFailure(known)
		cli, _ := vrooliThatPrints(t, "1", Line{Failure: &failure})
		_, err := cli.Apply(t.Context(), Wish{Action: ActionAdd, App: "tide-notes"}, "abc", nil)
		if !errors.Is(err, known) || err.Error() != known.Error() {
			t.Errorf("%v came back as %v", known, err)
		}
	}
	cli, _ := vrooliThatPrints(t, "1")
	if _, err := cli.Plan(t.Context(), Wish{Action: ActionAdd, App: "tide-notes"}); err == nil {
		t.Error("a command that failed without an answer is a success")
	}
	cli, _ = vrooliThatPrints(t, "0", Line{Outcome: &Outcome{}})
	if _, err := cli.Plan(t.Context(), Wish{Action: ActionAdd, App: "tide-notes"}); err == nil {
		t.Error("an answer to another question was taken for a plan")
	}
	if _, err := (CLI{Binary: "/does/not/exist"}).Plan(t.Context(), Wish{Action: ActionAdd, App: "--yes"}); err == nil {
		t.Error("an option was taken for an app")
	}
}

func TestWhatTheSystemSaidIsOnlyInTheDetail(t *testing.T) {
	raw := &os.PathError{Op: "write", Path: "/home/x/.vrooli/apps/alpha/trying.json", Err: syscall.ENOSPC}
	encoded, err := json.Marshal(NewFailure(whenFull(fmt.Errorf("going back failed: %w", raw))))
	if err != nil {
		t.Fatal(err)
	}
	var arrived Failure
	if err := json.Unmarshal(encoded, &arrived); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(arrived.Sentence, "The disk is full") || strings.Contains(arrived.Sentence, raw.Path) || !strings.Contains(arrived.Detail, raw.Path) {
		t.Fatalf("failure = %+v", arrived)
	}
	var more *DetailError
	if err := arrived.err(); err.Error() != arrived.Sentence || !errors.As(err, &more) || !strings.Contains(more.Detail.Error(), raw.Path) {
		t.Fatalf("err = %v", err)
	}
	// What the caller may act on is still known.
	blocked := NewFailure(errors.Join(ErrBusy, &DetailError{Sentence: "x", Detail: raw}))
	if blocked.Code != "busy" || !errors.Is(blocked.err(), ErrBusy) {
		t.Fatalf("failure = %+v", blocked)
	}
}

func TestCLIForwardsPrivateSourceArgument(t *testing.T) {
	cli, args := vrooliThatPrints(t, "0", Line{Plan: &Plan{Wish: Wish{Action: ActionAdd, App: "alpha"}, Digest: "abc"}})
	wish := Wish{Action: ActionAdd, App: "alpha", Source: "/private/source/stage"}
	plan, err := cli.Plan(t.Context(), wish)
	if err != nil || plan.Digest != "abc" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	if got := args(); got != "scenario add alpha --source /private/source/stage --json\n" {
		t.Fatalf("asked for %q", got)
	}
	if plan.Wish.Source != "" {
		t.Fatalf("private source returned in plan: %q", plan.Wish.Source)
	}
	if encoded, _ := json.Marshal(plan); strings.Contains(string(encoded), "/private/source") {
		t.Fatalf("plan JSON leaked source: %s", encoded)
	}
}
