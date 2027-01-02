package infra

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/parentlifetime"
)

func TestSupervisedChildCanDrainWithoutConsole(t *testing.T) {
	if os.Getenv("TEST_SUPERVISED_CHILD") == "1" {
		done, err := parentlifetime.Watch(os.Getenv(parentlifetime.Env), os.Stdin)
		if err != nil || done == nil {
			t.Fatalf("expected a private parent pipe, got %v", err)
		}
		<-done
		fmt.Print("drained")
		return
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var output, errs bytes.Buffer
	cmd, err := (RealProcessRunner{}).Start(ctx, binary,
		[]string{"-test.run=^TestSupervisedChildCanDrainWithoutConsole$"},
		[]string{"TEST_SUPERVISED_CHILD=1", parentlifetime.Env + "=" + parentlifetime.Pipe},
		t.TempDir(), &output, &errs)
	if err != nil {
		t.Fatal(err)
	}
	if err := StopProcess(cmd); err != nil {
		t.Error(err)
	}
	if err := cmd.Wait(); err != nil || !strings.Contains(output.String(), "drained") {
		t.Fatalf("expected clean shutdown, got %v, stdout %q, stderr %q", err, output.String(), errs.String())
	}
}

func TestSupervisedChildRejectsUnknownLifetimeBeforeLaunch(t *testing.T) {
	_, err := (RealProcessRunner{}).Start(t.Context(), "not-a-real-program", nil, []string{
		parentlifetime.Env + "=unknown",
	}, t.TempDir(), io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "invalid parent lifetime") {
		t.Fatalf("unexpected parent lifetime accepted, got %v", err)
	}
}
