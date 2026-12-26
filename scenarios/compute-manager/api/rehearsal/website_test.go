//go:build rehearsal && linux

package rehearsal

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/timestamppb"

	"compute-manager/internal/pretend"
)

// page is what a visitor of a website gets, or "" when it is offline.
func page(url string) string {
	visitor := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	got, err := visitor.Get(url)
	if err != nil {
		return ""
	}
	defer got.Body.Close()
	raw, err := io.ReadAll(got.Body)
	if err != nil || got.StatusCode != http.StatusOK {
		return ""
	}
	return string(raw)
}

// A website on a rented computer is never taken away unsaid, and is online
// again with everything it had after its computer was parked.
func TestAWebsiteIsParkedAndBack(real *testing.T) { // [REQ:COMPUTEM-P2-002]
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	p.install.works.Store(true)
	seen := must[*rentalv1.Review](p)(p.review(keep(small, "Web server")))
	id := must[*rentalv1.Operation](p)(p.apply(seen.GetDigest(), uuid.NewString())).GetComputerId()
	first := p.joined(id)

	site := filepath.Join(p.dir, "shop")
	awkward(p, site)
	check(p, os.WriteFile(filepath.Join(site, "index.html"), []byte("Cedar shop"), 0o600))
	port := freePort(p)
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	// It keeps its orders beside its pages, as a small shop does.
	shop := command("Cedar shop website", &tasksv1.Need{Cores: 1, MemoryBytes: gigabyte / 2, Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED},
		"/bin/sh", "-c", fmt.Sprintf("echo started >> starts; exec /usr/bin/python3 -m http.server %d --bind 127.0.0.1", port))
	shop.AlwaysOn = true
	shop.Files = &tasksv1.Files{SendPath: site}
	task := p.plan(&tasksv1.PlanTaskRequest{Spec: shop, ComputerId: id})
	p.until("the website to be online", 90*time.Second, func() bool { return page(url) == "Cedar shop" })
	orders := filepath.Join(p.files(first), "task-*", "orders")
	folder := must[[]string](p)(filepath.Glob(filepath.Dir(orders)))
	if len(folder) != 1 {
		p.Fatalf("the website is in %v", folder)
	}
	check(p, os.WriteFile(filepath.Join(folder[0], "orders"), []byte("two mugs\n"), 0o600))

	for what, c := range map[string]*rentalv1.Change{"ending": endNow(id), "parking": {ComputerId: id, Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}}} {
		if says(must[*rentalv1.Review](p)(p.review(c)), "website_offline") == nil {
			p.Errorf("%s takes the website offline, and doesn't say so", what)
		}
	}
	if page(url) == "" {
		p.Error("looking at a review took the website offline")
	}

	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}})
	p.until("it to be parked", 90*time.Second, func() bool {
		p.tell(pretend.Control{Provider: hetzner, Advance: 5})
		return p.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_PARKED
	})
	p.until("the website to be offline", 5*time.Second, func() bool { return page(url) == "" })
	want := tree(p, folder[0])
	if state := p.cloud(hetzner); len(state.Machines) != 0 || len(state.Images) != 1 {
		p.Errorf("parked with %d servers and %d images", len(state.Machines), len(state.Images))
	}
	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Keep: true}}})
	if second := p.joined(id); second == first {
		p.Fatalf("it is still the old server, %s", first)
	}
	p.until("the website to be online again", 2*time.Minute, func() bool { return page(url) == "Cedar shop" })
	got := tree(p, folder[0])
	delete(want, "starts") // One line for each start.
	delete(got, "starts")
	p.same("the website after parking", want, got)
	p.until("its image to be gone", time.Minute, func() bool { return len(p.cloud(hetzner).Images) == 0 })

	p.change(task.GetId(), &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_Stop{Stop: true}})
	p.until("the website to be offline", time.Minute, func() bool { return page(url) == "" })
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

// Parking takes the tasks out of that computer's queue before its image is
// made. Otherwise the image would bring them back a second time.
func TestTasksOfAParkedComputer(real *testing.T) { // [REQ:COMPUTEM-P2-002]
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	p.install.works.Store(true)
	seen := must[*rentalv1.Review](p)(p.review(keep(small, "Old staging")))
	id := must[*rentalv1.Operation](p)(p.apply(seen.GetDigest(), uuid.NewString())).GetComputerId()
	p.joined(id)

	// Each leaves its mark outside the computer, where no image brings it back.
	marks := func(title, what string) int {
		raw, err := os.ReadFile(filepath.Join(p.dir, title+" "+what))
		if err != nil && !os.IsNotExist(err) {
			p.Fatal(err)
		}
		return strings.Count(string(raw), "\n")
	}
	plan := func(title string, when time.Time, seconds int) string {
		p.Helper()
		mark := filepath.Join(p.dir, title)
		spec := command(title, little(), "/bin/sh", "-c", fmt.Sprintf(`echo >> "%s began"; sleep %d; echo >> "%s done"`, mark, seconds, mark))
		spec.When = at(when)
		return p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: id}).GetId()
	}
	due := time.Now().Add(2 * time.Minute)
	runs, waits, canceled := plan("Train the voice model", time.Now(), 45), plan("Website tests", due, 0), plan("Backup", due, 0)
	p.until("the first task to run", 90*time.Second, func() bool { return marks("Train the voice model", "began") == 1 })

	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_Park{Park: &rentalv1.Park{}}})
	p.until("it to be parked", 3*time.Minute, func() bool {
		p.tell(pretend.Control{Provider: hetzner, Advance: 5})
		return p.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_PARKED
	})
	p.change(canceled, &tasksv1.UpdateTaskRequest{Action: &tasksv1.UpdateTaskRequest_Cancel{Cancel: true}})
	finished := marks("Train the voice model", "done")
	// Past the time they were planned for. Nothing runs, and they stay with it.
	for end := due.Add(10 * time.Second); time.Now().Before(end); {
		pause()
	}
	if marks("Website tests", "began") != 0 || marks("Train the voice model", "done") != finished {
		p.Error("a task ran while its computer was parked")
	}
	for title, task := range map[string]string{"Train the voice model": runs, "Website tests": waits} {
		if on := p.task(task).GetComputerId(); on != id && marks(title, "done") == 0 {
			p.Errorf("%s waits for the parked computer, and is on %q", title, on)
		}
	}

	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Keep: true}}})
	p.joined(id)
	p.becomes(runs, tasksv1.TaskState_TASK_STATE_DONE, 4*time.Minute)
	p.becomes(waits, tasksv1.TaskState_TASK_STATE_DONE, 2*time.Minute)
	// A second copy in the image's own queue would start by now.
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); {
		pause()
	}
	for title, want := range map[string]int{"Train the voice model": 1, "Website tests": 1, "Backup": 0} {
		if done := marks(title, "done"); done != want {
			p.Errorf("%s finished %d times, not %d", title, done, want)
		}
	}
	if marks("Backup", "began") != 0 {
		p.Error("the task that was cancelled began")
	}
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

// otherApps stands in for the apps whose work System Monitor also lists. They
// have none.
func (t *town) otherApps() {
	t.Helper()
	empty := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"jobs":[]}`)
		}
	}))
	t.Cleanup(empty.Close)
	port := empty.Listener.Addr().(*net.TCPAddr).Port
	for _, app := range []string{"scenario-to-cloud", "agent-manager", "device-control"} {
		t.publish("home", app, os.Getpid(), map[string]int{"api": port})
	}
}

// Parking can wait for a task for days. Its image is held room for and not spent
// until it is there.
func TestParkingThatWaitsHasSpentNothingYet(real *testing.T) { // [REQ:COMPUTEM-P2-002]
	p := ready(real)
	p.rentsForTasks()
	p.startMonitor()
	p.otherApps()
	p.studio()
	p.install.works.Store(true)
	seen := must[*rentalv1.Review](p)(p.review(rent(small, "Test runner", 5*time.Hour)))
	id := must[*rentalv1.Operation](p)(p.apply(seen.GetDigest(), uuid.NewString())).GetComputerId()
	p.joined(id)
	spec := command("Website tests", little(), "/bin/sleep", "300")
	p.until("the rental to be offered", 30*time.Second, func() bool {
		return slices.ContainsFunc(p.places(spec), func(one *tasksv1.Placement) bool { return one.GetId() == id && one.GetFits() })
	})
	task := p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: id})
	p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_RUNNING, 90*time.Second)

	spent := func() int64 { return p.month().GetSoFar().GetMicros() }
	due := func() int64 { return p.due().GetDue().GetMicros() }
	was, held := spent(), due()
	park := &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndAfterTasks{EndAfterTasks: &rentalv1.EndAfterTasks{Park: true}}}
	why := ""
	defer func() {
		if p.Failed() {
			p.Logf("parking was last refused with %q", why)
		}
	}()
	// Its queue may miss one question. A person would press again.
	p.until("its tasks to be readable", 30*time.Second, func() bool {
		seen := must[*rentalv1.Review](p)(p.review(park))
		if seen.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
			why = seen.GetGateReason()
		}
		return seen.GetGate() == rentalv1.Gate_GATE_UNSPECIFIED
	})
	p.do(park)
	if due() <= held {
		p.Error("the limit holds nothing for the image it will have")
	}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); pause() {
		if now := spent(); now != was {
			p.Fatalf("no image exists, and spent went from %d to %d", was, now)
		}
	}
	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_Stay{Stay: &rentalv1.Stay{}}})
	if now := spent(); now != was || due() > held {
		p.Errorf("it stays on after all: spent went from %d to %d, and %d is held, not %d", was, now, due(), held)
	}
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

// What was on a computer is on the smaller one it moved to, and only then
// does the old one go.
func TestMovingToASmallerComputer(real *testing.T) {
	p := person{town: buildTown(real, true)}
	p.hands = byAPI{p.town}
	p.connect(hetzner)
	p.setLimit("EUR", 50)
	p.rentsForTasks()
	p.startMonitor()
	p.studio()
	p.install.works.Store(true)
	big := p.rented("hetzner/fsn1/ccx23", "Large", 5*time.Hour)
	first := p.joined(big)
	awkward(p, p.files(first))
	want := tree(p, p.files(first))
	later := command("Backup", little(), "/bin/true")
	later.When = at(time.Now().Add(2 * time.Hour))
	task := p.plan(&tasksv1.PlanTaskRequest{Spec: later, ComputerId: big})

	move := &rentalv1.Change{ComputerId: big, Action: &rentalv1.Change_MoveToSmaller{MoveToSmaller: &rentalv1.MoveToSmaller{OfferId: small, StartAt: timestamppb.Now()}}}
	if seen := must[*rentalv1.Review](p)(p.review(move)); strings.Contains(seen.GetGateReason(), "System Monitor does not answer") {
		p.Errorf("System Monitor answers, only other apps are not here, and it says %q", seen.GetGateReason())
	}
	p.otherApps()
	var seen *rentalv1.Review
	p.until("the other apps to be read", 30*time.Second, func() bool {
		seen = must[*rentalv1.Review](p)(p.review(move))
		return seen.GetGate() == rentalv1.Gate_GATE_UNSPECIFIED
	})
	if says(seen, "files_copied") == nil || says(seen, "task_moves") == nil {
		p.Errorf("it moves files and a task, and says %v", seen.GetConsequences())
	}
	_, err := p.apply(seen.GetDigest(), uuid.NewString())
	check(p, err)
	p.receipt(big, 4*time.Minute)
	next := ""
	for _, c := range p.list() {
		if c.GetRental() != nil && c.GetId() != big {
			next = c.GetId()
		}
	}
	second := p.joined(next)
	if second == first {
		p.Fatalf("it is still the old server, %s", first)
	}
	p.same("what moved", want, tree(p, p.files(second)))
	on := ""
	for end := time.Now().Add(time.Minute); on != next && time.Now().Before(end); pause() {
		on = p.task(task.GetId()).GetComputerId()
	}
	if on != next {
		p.Errorf("the review says that its task moves along, and it is %v", p.task(task.GetId()))
	}
	p.do(endNow(next))
	p.receipt(next, time.Minute)
	p.agree()
}
