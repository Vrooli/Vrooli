package setup

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/internal/process"
)

// TestStarterProgram is what the next test runs inside a scope of its own.
func TestStarterProgram(t *testing.T) {
	if os.Getenv("VROOLI_TEST_START_OWNED") == "" {
		t.Skip("only as a program of another test")
	}
	cmd := exec.Command("sleep", "120")
	if err := startOwned(cmd, placeAPI); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("pid=%d\n", cmd.Process.Pid)
	time.Sleep(time.Minute) // the scope is ended while its command still runs
}

func TestAPIOutlivesTheScopeOfItsStarter(t *testing.T) {
	if testing.Short() {
		t.Skip("makes a real scope")
	}
	if err := exec.Command("systemd-run", "--user", "--scope", "--quiet", "true").Run(); err != nil {
		t.Skipf("no user scopes here: %v", err)
	}
	unit := fmt.Sprintf("vrooli-test-starter-%d.scope", os.Getpid())
	starter := exec.Command("systemd-run", "--user", "--scope", "--quiet", "--unit", unit, os.Args[0], "-test.run=^TestStarterProgram$")
	starter.Env = append(os.Environ(), "VROOLI_TEST_START_OWNED=1")
	out, err := starter.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := starter.Start(); err != nil {
		t.Fatal(err)
	}
	pid := 0
	for lines := bufio.NewScanner(out); pid == 0 && lines.Scan(); {
		if text, ok := strings.CutPrefix(lines.Text(), "pid="); ok {
			pid, _ = strconv.Atoi(text)
		}
	}
	if pid == 0 {
		t.Fatal("the starter started nothing")
	}
	t.Cleanup(func() {
		if err := process.Stop(pid, true); err != nil {
			t.Error(err)
		}
	})
	where, err := platform.ProcessScope(pid)
	if err != nil || !strings.Contains(where, platform.ServicesSlice+"/vrooli-service-vrooli-api-") {
		t.Errorf("it lives in %q (%v)", where, err)
	}
	if out, err := exec.Command("systemctl", "--user", "kill", "--signal=KILL", unit).CombinedOutput(); err != nil {
		t.Fatalf("end the scope: %v %s", err, out)
	}
	_ = starter.Wait()
	time.Sleep(300 * time.Millisecond)
	if !process.IsPIDRunning(pid) {
		t.Fatal("it ended with its starter")
	}
}
