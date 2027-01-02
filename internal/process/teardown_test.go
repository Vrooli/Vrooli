package process

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"

	platform "github.com/vrooli/platform-go"
)

func TestTeardownFixture(t *testing.T) {
	if os.Getenv("VROOLI_TEARDOWN_FIXTURE") == "1" {
		_, _ = os.Stdout.Write([]byte("x"))
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
}

// Start a native process without a shell or any HTTP services. Its launch
// identity must survive duplicate records and become ineligible on exit.
func TestTeardownTreeTracksOriginalLaunchOnly(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestTeardownFixture$")
	cmd.Env = append(os.Environ(), "VROOLI_TEARDOWN_FIXTURE=1", "VROOLI_COMPONENT_GENERATION=current", "VROOLI_PROCESS_ID=fixture")
	if err := platform.ConfigureCommand(cmd, platform.ProcessOptions{Detached: true}); err != nil {
		t.Fatal(err)
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = in.Close()
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	if _, err := io.ReadFull(out, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	id, err := Incarnation(pid)
	if err != nil {
		t.Fatal(err)
	}
	current := Record{PID: pid, PGID: pid, Generation: "current", Incarnation: id}
	legacy := Record{PID: pid, ProcessID: "fixture"}
	tree, err := VerifyTeardownTree([]Record{current, legacy}, func(r Record) bool { return r.Generation == "" })
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(tree.PIDs, []int{pid}) {
		t.Fatalf("snapshot PIDs = %v", tree.PIDs)
	}
	if groups, err := tree.LiveGroups(); err != nil || !slices.Equal(groups, []int{pid}) {
		t.Fatalf("live groups = %v err=%v", groups, err)
	}
	tree.members[0].incarnation = "superseded"
	if groups, err := tree.LiveGroups(); !errors.Is(err, ErrOwnershipUnknown) || len(groups) != 0 {
		t.Fatalf("stale groups = %v err=%v", groups, err)
	}
	tree.members[0].incarnation = id
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if groups, err := tree.LiveGroups(); err != nil || len(groups) != 0 {
		t.Fatalf("departed groups = %v err=%v", groups, err)
	}
}
