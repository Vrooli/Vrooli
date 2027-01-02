//go:build rehearsal && linux

package rehearsal

import (
	"context"
	"encoding/json"
	"fmt"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	authv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	authconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

const (
	email    = "person@example.test"
	password = "A long rehearsal password 7!"
)

// startSignIn adds the real sign-in service, with the account this person made
// in the packaged app.
func (t *town) startSignIn() {
	t.Helper()
	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	home := t.home("home")
	env := append(t.common("home", port), "VROOLI_AUTH_LOCAL_TOKEN_FILE="+filepath.Join(home, "session"))
	// Which app a sign-in is for is written down in the service's own manifest.
	var manifest struct {
		Env map[string]string `json:"environment"`
	}
	check(t, json.Unmarshal(must[[]byte](t)(os.ReadFile(filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios/scenario-authenticator/.vrooli/service.json"))), &manifest))
	env = append(env, "VROOLI_AUTH_RESOURCE_AUDIENCES="+manifest.Env["VROOLI_AUTH_RESOURCE_AUDIENCES"])
	env = append(env, "VROOLI_AUTH_SERVICE_PRINCIPALS="+t.principals())
	p := t.start("the sign-in service", filepath.Join(home, "sign-in"), env, bin+"/scenario-authenticator-api")
	t.healthy(p, base)
	t.publish("home", "scenario-authenticator", p.cmd.Process.Pid, map[string]int{"api": port})
	accounts := authconnect.NewAccountsServiceClient(http.DefaultClient, base, t.signedIn())
	t.signIn = accounts
	_, err := accounts.Register(t.Context(), connect.NewRequest(&authv1.RegisterRequest{Email: email, Password: password, Username: "person"}))
	check(t, err)
	t.bearer = must[*connect.Response[authv1.LoginResponse]](t)(accounts.Login(t.Context(), connect.NewRequest(&authv1.LoginRequest{Email: email, Password: password}))).Msg.GetTokens().GetAccessToken()
}

// browse walks one story on Compute Manager's page at both sizes, each in a
// town of its own.
func browse(real *testing.T, story string, before, after func(person)) {
	real.Helper()
	browseAt(real, story, person.startPages, before, after)
}

func browseAt(real *testing.T, story string, open func(person) string, before, after func(person)) {
	real.Helper()
	for _, size := range []string{"wide", "phone"} {
		real.Run(size, func(one *testing.T) {
			p := person{town: buildTown(one, true)}
			p.hands = byAPI{p.town}
			p.startMonitor()
			p.keyPage(&atomic.Bool{})
			pages := open(p)
			before(p)
			ctx, stop := context.WithTimeout(p.Context(), 4*time.Minute)
			defer stop()
			walk := exec.CommandContext(ctx, box+"/node", "scripts/real.mjs", story, "--size", size, "--base", pages, "--control", p.control,
				"--email", email, "--password", password, "--look", pretend.LookKey, "--full", pretend.FullKey, "--pictures", os.Getenv(pictures))
			walk.Dir = filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios/compute-manager/ui")
			walk.Env = append(p.common("home", 1), "TMPDIR=/tmp")
			said, err := walk.CombinedOutput()
			for line := range strings.Lines(string(said)) {
				if strings.HasPrefix(line, "FAIL ") {
					p.Errorf("%s", strings.TrimSpace(line))
				}
			}
			p.Logf("---- the browser said\n%s", said)
			if err != nil {
				p.Errorf("the browser: %v", err)
			}
			after(p)
		})
	}
}

// fromHome is the same page as another device at home opens it, without https.
func fromHome(base string) string { return strings.Replace(base, "127.0.0.1", homeAddress, 1) }

func TestRentingFromAnotherDeviceAtHome(real *testing.T) {
	browseAt(real, "from another device at home", func(p person) string { p.Helper(); return fromHome(p.startPages()) }, func(p person) {
		p.otherApps() // Nothing on the page is missing an app.
		p.mayRent()
	}, person.nothingLeft)
}

func TestTheFirstRental(real *testing.T) {
	browse(real, "the first rental", func(p person) {
		p.startKeeper() // Its files can come home, so the page says when they won't.
		for _, field := range []string{"hetzner-look-token", "hetzner-api-token"} {
			p.forget("home", field)
		}
	}, person.nothingLeft)
}

// mayRent is a person who connected Hetzner and chose a limit before.
func (p person) mayRent() { p.Helper(); p.connect(hetzner); p.setLimit("USD", 50) }

func (p person) nothingLeft() { p.Helper(); p.agree() }

// endsAll ends what the story left on, which was not what it is about.
func (p person) endsAll(most int) {
	p.Helper()
	made := 0
	for _, c := range p.cloud(hetzner).Charges {
		if c.Kind == "server" {
			made++
		}
	}
	if made > most {
		p.Errorf("%d servers were made, not %d", made, most)
	}
	for _, task := range p.planned() {
		if len(task.GetNextRounds()) > 0 {
			p.change(task.GetId(), &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}})
		}
	}
	for _, c := range p.list() {
		if c.GetRental() != nil {
			p.over(c.GetId(), 40*time.Second)
		}
	}
	// A server that is gone is not left listed in Bridge.
	p.until("Bridge has let go of what ended", time.Minute, func() bool {
		db := p.database("bridge")
		defer db.Close()
		var listed int
		check(p, db.QueryRow(`SELECT COUNT(*) FROM machines WHERE lifecycle<>'removed'`).Scan(&listed))
		return listed == 0
	})
	p.agree()
}

func TestAPriceRisesOnThePage(real *testing.T) {
	browse(real, "the price rises before the press", person.mayRent, func(p person) { p.endsAll(0) })
}

func TestTwoTabsOnThePage(real *testing.T) {
	browse(real, "two tabs press the same button", person.mayRent, func(p person) { p.endsAll(2) })
}

func TestACopyOrNone(real *testing.T) {
	browse(real, "a copy, or none", person.mayRent, func(p person) { p.endsAll(1) })
}

func TestStillChargingOnThePage(real *testing.T) {
	browse(real, "still charging", func(p person) { p.mayRent(); p.rented(small, "Graphics box", time.Hour) }, person.nothingLeft)
}

func TestAnUnusualLanguage(real *testing.T) {
	browse(real, "a browser with an unusual language", person.mayRent, person.nothingLeft)
}

func TestARentalThatRepeats(real *testing.T) {
	browse(real, "a rental that repeats", person.mayRent, func(p person) { p.endsAll(1) })
}

func TestATaskOfYourOwnOnThePage(real *testing.T) {
	browse(real, "a task of your own", person.mayRent, func(p person) {
		all := p.planned()
		if len(all) != 1 {
			p.Fatalf("%d tasks were planned: %v", len(all), all)
		}
		p.becomes(all[0].GetId(), tasksv1.TaskState_TASK_STATE_DONE, time.Minute)
		p.agree()
	})
}

// The design's `undo_is_exact`: what undo takes back is what was done, and
// only until something else changes.
func TestUndoIsExactOnThePage(real *testing.T) {
	var attic, task string
	browse(real, "undo is exact", func(p person) {
		attic, task = p.busyAttic()
	}, func(p person) {
		// The second Remove was not taken back.
		if p.computer(attic).GetLeaving() == nil {
			p.Errorf("Attic is not on its way out")
		}
		if now := p.task(task); now.GetState() != tasksv1.TaskState_TASK_STATE_RUNNING || now.GetComputerId() != attic {
			p.Errorf("removing later and undoing changed the task: %v", now)
		}
	})
}

// From the design's `when_things_break`: every task on a silent computer is
// named, with where it would go, and one press starts it over there. The run
// left behind is ended when its computer is back.
func TestAComputerStopsAnsweringOnThePage(real *testing.T) {
	var attic, task string
	var old int
	browse(real, "a computer stops answering", func(p person) {
		// The command leaves its process id where it runs.
		spec := command("Website tests", little(), "/bin/sh", "-c", "echo $$ > $HOME/pid; exec /bin/sleep 600")
		attic, task = p.startedOnAttic(spec)
		p.until("the run on Attic to have said who it is", time.Minute, func() bool {
			raw, err := os.ReadFile(filepath.Join(p.home("attic"), "pid"))
			old, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
			return err == nil && old > 0
		})
		p.agent.kill()
		p.until("Attic to be known as off", time.Minute, func() bool { return p.computer(attic).GetState() != computersv1.ComputerState_COMPUTER_STATE_ON })
	}, func(p person) {
		p.becomes(task, tasksv1.TaskState_TASK_STATE_RUNNING, time.Minute)
		if now := p.task(task); now.GetComputerId() != p.studio() || !strings.Contains(now.GetHoldDetail(), "Attic") {
			p.Errorf("after the press: on %q, saying %q", now.GetComputerId(), now.GetHoldDetail())
		}
		if syscall.Kill(old, 0) != nil {
			p.Errorf("the run on Attic ended before anything could reach it")
		}
		p.comeOn()
		p.until("the run left on Attic to be ended", 2*time.Minute, func() bool { return syscall.Kill(old, 0) != nil })
		if now := p.task(task); now.GetComputerId() != p.studio() || now.GetState() != tasksv1.TaskState_TASK_STATE_RUNNING {
			p.Errorf("ending the old run changed the new one: %v", now)
		}
	})
}

func TestAProviderLocksUsOutOnThePage(real *testing.T) {
	browse(real, "a provider locks us out", func(p person) {
		p.mayRent()
		p.tell(pretend.Control{Provider: hetzner, Keys: map[string]pretend.Key{pretend.FullKey: {}, pretend.LookKey: {}}})
		_, _ = p.accounts.CheckAccount(p.Context(), connect.NewRequest(&accountsv1.CheckAccountRequest{ProviderId: hetzner}))
	}, func(person) {})
}

func TestARentalNeverStartsOnThePage(real *testing.T) {
	browse(real, "a rental never starts", person.mayRent, func(p person) {
		// The one that took its place is ended.
		for _, c := range p.list() {
			if c.GetRental() != nil && c.GetState() != computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED {
				p.over(c.GetId(), 40*time.Second)
			}
		}
		p.agree()
	})
}

// From the design's `when_things_break`: a task that runs past its time is a
// choice with a price, and keeping it keeps the computer.
func TestATaskRunsLongOnThePage(real *testing.T) {
	var id, task string
	var ends time.Time
	browse(real, "a task runs long", func(p person) {
		p.studio()
		p.install.works.Store(true)
		p.mayRent()
		planned, _ := p.rentFor(command("Website tests", little(), "/bin/sleep", "900"))
		task = planned.GetId()
		p.becomes(task, tasksv1.TaskState_TASK_STATE_RUNNING, 90*time.Second)
		id = planned.GetComputerId()
		ends = p.ends(id)
	}, func(p person) {
		if now := p.ends(id); !now.After(ends) {
			p.Errorf("its computer ended at %v and still ends at %v", ends, now)
		}
		if kept := p.task(task); kept.GetState() != tasksv1.TaskState_TASK_STATE_RUNNING || kept.TimeLeft != nil {
			p.Errorf("kept, it is still a choice to make: %v", kept)
		}
		p.endsAll(1)
	})
}

// busyAttic is a second computer of the person's own with a long task running.
func (p person) busyAttic() (attic, task string) {
	p.Helper()
	return p.startedOnAttic(command("Website tests", little(), "/bin/sleep", "600"))
}

// startedOnAttic joins that computer and starts this task there.
func (p person) startedOnAttic(spec *tasksv1.TaskSpec) (attic, task string) {
	p.Helper()
	attic = p.atticTakes(spec)
	task = p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: attic}).GetId()
	p.becomes(task, tasksv1.TaskState_TASK_STATE_RUNNING, time.Minute)
	return attic, task
}

// A task nobody has room for gets a computer from the page, runs there, and
// that computer ends by itself.
func TestAWaitingTaskOnThePage(real *testing.T) {
	browse(real, "a task that waits", func(p person) {
		p.mayRent()
		task := command("Train the voice model", little(), "/bin/true")
		// A computer of the person's own that is set to run none.
		attic, never := p.atticTakes(task), true
		_, err := p.computers.UpdateComputer(p.Context(), connect.NewRequest(&computersv1.UpdateComputerRequest{Id: attic, NeverRunTasks: &never}))
		check(p, err)
		p.install.works.Store(true)
		p.plan(&tasksv1.PlanTaskRequest{Spec: task})
	}, func(p person) {
		all := p.planned()
		if len(all) != 1 {
			p.Fatalf("%d tasks were planned: %v", len(all), all)
		}
		p.becomes(all[0].GetId(), tasksv1.TaskState_TASK_STATE_DONE, 2*time.Minute)
		if on := all[0].GetComputerId(); on == "" || on == p.studio() {
			p.Errorf("it ran on %q", on)
		}
		p.until("its computer to end by itself", 2*time.Minute, func() bool { return len(p.cloud(hetzner).Machines) == 0 })
		p.endsAll(1)
	})
}
