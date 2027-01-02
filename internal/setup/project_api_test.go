package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/projectapi"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
)

func portOf(t *testing.T, address string) int {
	t.Helper()
	_, text, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(text)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestAskAPITellsGoneStuckAndServingApart(t *testing.T) {
	status, asked := http.StatusOK, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if asked++; asked == 1 && status == http.StatusOK {
			w.WriteHeader(http.StatusServiceUnavailable) // one bad answer proves nothing
			return
		}
		w.WriteHeader(status)
	}))
	port := portOf(t, server.Listener.Addr().String())
	if got := askAPI(port); got != apiServes {
		t.Errorf("an API that recovers at once = %v", got)
	}
	status = http.StatusServiceUnavailable
	if got := askAPI(port); got != apiStuck {
		t.Errorf("an API that says it cannot serve = %v", got)
	}
	server.Close()
	if got := askAPI(port); got != apiGone {
		t.Errorf("nobody there = %v", got)
	}
}

func TestEnsureAPILeavesOneThatServesAlone(t *testing.T) {
	for state, touched := range map[apiState]bool{apiServes: false, apiStuck: true, apiGone: true} {
		root, home := t.TempDir(), t.TempDir()
		writeAPIProgram(t, root)
		svc, did := stubSetupDeps(t), []string(nil)
		svc.deps.askAPI = func(int) apiState { return state }
		svc.deps.stopProjectAPI = func(int) []int { did = append(did, "stop"); return nil }
		svc.deps.startProjectAPI = func(string, apiLaunchSpec, io.Writer, io.Writer) error { did = append(did, "start"); return nil }
		svc.deps.healthCheck = func(int, time.Duration) error { return nil }
		if err := svc.ensureAPI(t.Context(), root, home, 18095, nil, false, io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
		if want := []string{"stop", "start"}; touched != slices.Equal(did, want) || (!touched && did != nil) {
			t.Errorf("state %v: did %v", state, did)
		}
	}
}

// An API that answers, but isn't the installed program, can't read the records
// of the installed one. It is replaced where the API is started and kept.
func TestAnOutdatedAPIIsReplacedByTheInstalledOne(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	writeAPIProgram(t, root)
	installed := filepath.Join(home, ".vrooli", "bin", "vrooli-api")
	testkitgo.WriteExecutable(t, installed, shelltest.BashShebang()+"exit 0\n")
	svc, outdated, started := stubSetupDeps(t), projectapi.Built(root), ""
	svc.deps.askAPI = func(int) apiState { return apiServes }
	svc.deps.outdatedAPI = func(int, string, string) string { return outdated }
	svc.deps.stopProjectAPI = func(int) []int { return []int{4711} }
	svc.deps.startProjectAPI = func(_ string, spec apiLaunchSpec, _, _ io.Writer) error {
		started, outdated = spec.Command, ""
		return nil
	}
	svc.deps.healthCheck = func(int, time.Duration) error { return nil }
	ensure := func() error {
		return svc.ensureAPI(t.Context(), root, home, 18095, nil, false, io.Discard, io.Discard)
	}
	if err := ensure(); err != nil || started != installed {
		t.Fatalf("started %q, %v; want the installed one", started, err)
	}
	if started = ""; ensure() != nil || started != "" {
		t.Errorf("the installed one was started again: %q", started)
	}
	// The keeper finds it at its first look, and asks no more once it is right.
	outdated = projectapi.Built(root)
	asked, looks := 0, 0
	svc.deps.sleep = func(context.Context, time.Duration) error {
		if looks++; looks > 5 {
			return context.Canceled
		}
		return nil
	}
	starts := 0
	if err := svc.keepAPI(t.Context(), 18095, func(string, ...any) {}, func() bool { asked++; return outdated != "" }, func() error { starts++; outdated = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	if starts != 1 || asked != 2 {
		t.Errorf("%d starts, asked %d times", starts, asked)
	}
}

// keeper runs keepAPI over a list of answers and counts the starts.
func keeper(t *testing.T, answers []apiState, ensure func(start int) error) (startedAt []int, waits []time.Duration, said []string) {
	t.Helper()
	svc, look := stubSetupDeps(t), 0
	svc.deps.sleep = func(_ context.Context, wait time.Duration) error {
		if look == len(answers) {
			return context.Canceled
		}
		waits = append(waits, wait)
		return nil
	}
	svc.deps.askAPI = func(int) apiState { look++; return answers[look-1] }
	logf := func(format string, _ ...any) { said = append(said, format) }
	if err := svc.keepAPI(t.Context(), 18095, logf, func() bool { return false }, func() error {
		startedAt = append(startedAt, look)
		return ensure(len(startedAt))
	}); err != nil {
		t.Fatal(err)
	}
	return startedAt, waits, said
}

func TestTheKeeperStartsAnAPIThatIsGone(t *testing.T) {
	fine := func(int) error { return nil }
	started, waits, _ := keeper(t, []apiState{apiServes, apiGone, apiGone, apiServes, apiGone, apiServes}, fine)
	if !slices.Equal(started, []int{3}) {
		t.Errorf("started at looks %v, want the second look without an answer", started)
	}
	if within := waits[1] + waits[2]; within > time.Minute {
		t.Errorf("it took %s", within)
	}
	if started, _, _ := keeper(t, slices.Repeat([]apiState{apiStuck}, apiStuckLooks), fine); !slices.Equal(started, []int{apiStuckLooks}) {
		t.Errorf("a stuck one was started again at looks %v", started)
	}
}

func TestTheKeeperWaitsLongerAndComplainsOnceWhenItCannotStart(t *testing.T) {
	started, waits, said := keeper(t, slices.Repeat([]apiState{apiGone}, 40), func(int) error { return errors.New("no program") })
	if len(started) != 39 || len(said) != 1 {
		t.Errorf("%d tries and %d complaints", len(started), len(said))
	}
	if last := waits[len(waits)-1]; last != apiRetryLimit {
		t.Errorf("it still tries every %s", last)
	}
}

func TestAProgramThatCannotBePlacedDoesNotRun(t *testing.T) {
	out := t.TempDir() + "/ran"
	cmd := exec.Command("sh", "-c", "echo yes > "+out)
	err := startOwned(cmd, func(int) error { return errors.New("no room") })
	if err == nil || !strings.Contains(err.Error(), "no room") {
		t.Fatalf("err = %v", err)
	}
	if cmd.ProcessState == nil {
		t.Error("it was left behind")
	}
}

func TestTheInstallAsksWhetherTheAPICanReadTheRecords(t *testing.T) {
	const reads = `{"status":"healthy","records":"ok"}`
	for _, tc := range []struct {
		answer, outdated string
		works            bool
	}{
		{reads, "", true},
		{reads, "/old/vrooli-api", false}, // it reads them, and is not the installed one
		{`{"status":"degraded","records":"newer record"}`, "", false},
		{`{"status":"healthy"}`, "", false}, // one from before this question
		{`no`, "", false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, tc.answer) }))
		api := &ProjectAPI{port: portOf(t, server.Listener.Addr().String()), service: &setupService{deps: setupDeps{
			outdatedAPI: func(int, string, string) string { return tc.outdated },
		}}}
		err := api.Reads(t.Context())
		if (err == nil) != tc.works || !strings.Contains(fmt.Sprint(err), tc.outdated) {
			t.Errorf("%s from %q: %v", tc.answer, tc.outdated, err)
		}
		server.Close()
	}
}
