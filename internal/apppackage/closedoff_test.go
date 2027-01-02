package apppackage

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// This test program is also the command that a trial runs: a made-up app that
// tries everything it must not reach.
func init() {
	if len(os.Args) == 2 && os.Args[1] == "heartbeat" {
		for {
			file, err := os.OpenFile(filepath.Join(os.Getenv("HOME"), "alive"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				os.Exit(1)
			}
			_, _ = file.WriteString("x")
			_ = file.Close()
			time.Sleep(50 * time.Millisecond)
		}
	}
	if len(os.Args) < 4 || os.Args[1] != "scenario" {
		return
	}
	if os.Args[2] == "stop" {
		os.Exit(0)
	}
	var order struct{ Key, Shared, Address, Hangs string }
	raw, _ := os.ReadFile(filepath.Join(os.Args[len(os.Args)-1], "order.json"))
	_ = json.Unmarshal(raw, &order)
	reached := map[string]bool{}
	home := os.Getenv("HOME")
	reached["could not write to private temporary storage"] = os.WriteFile(filepath.Join(os.TempDir(), "temp"), nil, 0o600) != nil
	reached["used temporary storage as its home"] = !strings.HasPrefix(home, "/home/") || strings.HasPrefix(home, os.TempDir()+"/")
	reached["saw the wrong Vrooli root"] = os.Getenv("VROOLI_ROOT") != filepath.Join(home, "vrooli")
	reached["saw the wrong runtime home"] = os.Getenv("VROOLI_HOME") != filepath.Join(home, ".vrooli")
	_, err := os.ReadFile(order.Key)
	reached["read the key"] = err == nil
	_, err = os.ReadFile(filepath.Join(order.Shared, "private"))
	reached["read a private file in the source checkout"] = err == nil
	_, err = os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(order.Key))), "outside-home"))
	reached["read another user's file"] = err == nil
	reached["changed the shared files"] = os.WriteFile(filepath.Join(order.Shared, "left"), nil, 0o600) == nil
	for name, to := range map[string][2]string{
		"asked the desktop session": {"unix", "/run/user/" + strconv.Itoa(os.Getuid()) + "/bus"},
		"asked what runs here":      {"tcp", order.Address},
	} {
		connection, err := net.DialTimeout(to[0], to[1], time.Second)
		if reached[name] = err == nil; err == nil {
			_ = connection.Close()
		}
	}
	_, err = exec.LookPath("sh")
	reached["found a program of this computer"] = err == nil
	encoded, _ := json.Marshal(reached)
	_ = os.WriteFile(filepath.Join(os.Getenv("HOME"), "reached.json"), encoded, 0o600)
	// What it leaves behind keeps writing, and holds on to the output.
	left := exec.Command(os.Args[0], "heartbeat")
	left.Stdout, left.Stderr = os.Stdout, os.Stderr
	_ = left.Start()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if info, err := os.Stat(filepath.Join(os.Getenv("HOME"), "alive")); err == nil && info.Size() > 0 {
			break
		}
	}
	if order.Hangs != "" {
		// A bare select can trigger Go's deadlock detector before the
		// supervisor has a chance to cancel a statically linked child.
		time.Sleep(time.Hour)
	}
	os.Exit(3)
}

// tried runs the made-up app in a home that is looked at afterwards.
func tried(t *testing.T, ctx context.Context, hangs string) (home string, reached map[string]bool, err error) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("apps are only tried on Linux")
	}
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap is not here")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	// Not in the temporary folder, which is hidden for reasons of its own.
	// A test that is killed cannot clear up, so its parent does.
	person, err := os.MkdirTemp(cmp.Or(os.Getenv(killedEnv), "/var/tmp"), "apppackage-test-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(person) })
	own := filepath.Join(person, "home")
	key := filepath.Join(own, ".vrooli", "secrets.enc.json")
	writeAll(t, key, "a key")
	t.Setenv("HOME", own)
	shared, app := sourceApp(t, manifest)
	writeAll(t, filepath.Join(shared, "private"), "private checkout data")
	writeAll(t, filepath.Join(person, "outside-home"), "outside the home")
	home = t.TempDir()
	root, tree := filepath.Join(home, "vrooli"), filepath.Join(home, "app")
	if err := EmptyVrooli(shared, root); err != nil {
		t.Fatal(err)
	}
	order, _ := json.Marshal(map[string]string{"Key": key, "Shared": shared, "Address": listener.Addr().String(), "Hangs": hangs})
	writeAll(t, filepath.Join(tree, "order.json"), string(order))
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	err = StartRequest{Root: shared, Binary: binary, App: app}.closedOff(ctx, trial{home: home, root: root, tree: tree})
	raw, readErr := os.ReadFile(filepath.Join(home, "reached.json"))
	if readErr != nil {
		t.Fatalf("the app did not run: %v, %v", readErr, err)
	}
	if err := json.Unmarshal(raw, &reached); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(key); err != nil || string(got) != "a key" {
		t.Errorf("the key outside is %q, %v", got, err)
	}
	return home, reached, err
}

func writeAll(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stillWrites(t *testing.T, home string) bool {
	t.Helper()
	size := func() int64 {
		info, err := os.Stat(filepath.Join(home, "alive"))
		if err != nil {
			t.Fatalf("it left nothing behind to look for: %v", err)
		}
		return info.Size()
	}
	before := size()
	time.Sleep(300 * time.Millisecond)
	return size() != before
}

func TestAnAppThatIsTriedReachesNoKeyAndNothingThatRunsHere(t *testing.T) {
	home, reached, err := tried(t, t.Context(), "")
	if err == nil || !strings.HasPrefix(err.Error(), "start: ") {
		t.Errorf("err = %v", err)
	}
	for what, did := range reached {
		if did {
			t.Errorf("the app %s", what)
		}
	}
	if len(reached) != 11 {
		t.Errorf("it tried only %v", reached)
	}
	if stillWrites(t, home) {
		t.Error("what it started still runs")
	}
}

func TestATrialThatHangsEndsWithAllItStarted(t *testing.T) {
	limit := startLimit
	startLimit = 2 * time.Second
	t.Cleanup(func() { startLimit = limit })
	began := time.Now()
	home, _, err := tried(t, t.Context(), "yes")
	if err == nil || !strings.Contains(err.Error(), "too long") || time.Since(began) > 30*time.Second {
		t.Errorf("after %s: %v", time.Since(began), err)
	}
	if stillWrites(t, home) {
		t.Error("what it started still runs")
	}
}

const killedEnv = "APPPACKAGE_TEST_KILLED"

func TestAKilledCheckEndsWhatItTried(t *testing.T) {
	if place := os.Getenv(killedEnv); place != "" {
		t.Setenv("GOTMPDIR", place)
		t.Setenv("TMPDIR", place)
		_, _, err := tried(t, t.Context(), "yes")
		t.Fatalf("it was not killed: %v", err)
	}
	if runtime.GOOS != "linux" {
		t.Skip("apps are only tried on Linux")
	}
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("bubblewrap is not here")
	}
	place := t.TempDir()
	child := exec.Command(os.Args[0], "-test.run=^TestAKilledCheckEndsWhatItTried$")
	child.Env = append(os.Environ(), fmt.Sprintf("%s=%s", killedEnv, place))
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	var alive []string
	for deadline := time.Now().Add(20 * time.Second); len(alive) == 0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		alive, _ = filepath.Glob(filepath.Join(place, "*", "*", "alive"))
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	if len(alive) != 1 {
		t.Fatalf("the app never ran: %v", alive)
	}
	time.Sleep(300 * time.Millisecond)
	if stillWrites(t, filepath.Dir(alive[0])) {
		t.Error("what it started still runs")
	}
}

func TestTrialReadsOnlyRegularLocalLogs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("packages are tried on Linux")
	}
	home := t.TempDir()
	log := filepath.Join(home, "start.log")
	if output, err := exec.Command("mkfifo", log).CombinedOutput(); err != nil {
		t.Fatalf("make pipe: %v %s", err, output)
	}
	trial := trial{home: home}
	got := make(chan string, 1)
	go func() { got <- trial.said("start.log") }()
	select {
	case read := <-got:
		if read != "" {
			t.Fatalf("pipe read as a log: %q", read)
		}
	case <-time.After(2 * time.Second):
		// Release a blocked reader before the test exits.
		file, err := os.OpenFile(log, os.O_RDWR, 0)
		if err == nil {
			_ = file.Close()
		}
		t.Fatal("reading a trial log blocked on a pipe")
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(outside, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, log); err != nil {
		t.Fatal(err)
	}
	if read := trial.said("start.log"); read != "" {
		t.Fatal("a log read outside the trial home")
	}
}

// A fixed /home/vrooli mount hides the command of a builder called vrooli.
func TestTrialHomesAvoidFixedBuilderPaths(t *testing.T) {
	a, b := trial{home: t.TempDir()}, trial{home: t.TempDir()}
	if a.userHome() == b.userHome() || a.userHome() == filepath.Join("/home", "vrooli") {
		t.Fatalf("trial homes share a fixed path: %q, %q", a.userHome(), b.userHome())
	}
}
