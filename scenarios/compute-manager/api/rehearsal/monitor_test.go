//go:build rehearsal && linux

package rehearsal

import (
	"net/http"
	"strings"
	"testing"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

// monitorPages is System Monitor's own page, at this computer.
func (p person) monitorPages() string { p.Helper(); return p.pagesOf("system-monitor", p.monitor) }

func TestPlanningOnSystemMonitorsPage(real *testing.T) {
	browseAt(real, "planning on System Monitor's page", person.monitorPages, func(person) {}, func(p person) {
		all := p.planned()
		if len(all) == 0 {
			p.Fatalf("nothing was planned")
		}
		for _, task := range all {
			p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_DONE, time.Minute)
		}
		p.agree()
	})
}

// A queue that ends while a task runs can't say how the task ended.
func TestATaskNobodySawEndOnThePage(real *testing.T) {
	browseAt(real, "a task nobody saw end", person.monitorPages, func(p person) {
		task := p.plan(&tasksv1.PlanTaskRequest{ComputerId: p.studio(), Spec: command("Copy the archive", little(), "/bin/sleep", "20")})
		p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_RUNNING, time.Minute)
		p.queue.kill()
		p.leaseRunsOut()
		p.queue = p.startQueue("home")
		p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_FAILED, time.Minute)
	}, person.nothingLeft)
}

// leaseRunsOut moves the end of what the queue was running into the past. By
// itself that takes five minutes, with nothing to see in them.
func (t *town) leaseRunsOut() {
	t.Helper()
	db := t.database("capacity-schedule")
	defer db.Close()
	done, err := db.Exec(`UPDATE schedule_jobs SET lease_expires_at=? WHERE state='running' AND lease_expires_at IS NOT NULL`, time.Now().UTC().Add(-time.Second).Format("2006-01-02T15:04:05.000000000Z"))
	check(t, err)
	if n := must[int64](t)(done.RowsAffected()); n != 1 {
		t.Fatalf("the queue was running %d tasks, not 1", n)
	}
}

func TestAComputerThatDoesNotAnswerOnThePage(real *testing.T) {
	browseAt(real, "a computer that doesn't answer", person.monitorPages, func(p person) {
		attic := p.atticTakes(command("Website tests", little(), "/bin/true"))
		p.agent.kill()
		p.until("Attic to be known as off", time.Minute, func() bool { return p.computer(attic).GetState() != computersv1.ComputerState_COMPUTER_STATE_ON })
	}, person.nothingLeft)
}

// Another device at home sees the figures. Plans are for the person, so it asks.
func TestSystemMonitorFromAnotherAddress(real *testing.T) {
	browseAt(real, "System Monitor from another address", func(p person) string { p.Helper(); return fromHome(p.monitorPages()) }, func(p person) {
		// It collects nothing until a person starts it.
		ask := must[*http.Request](p)(http.NewRequestWithContext(p.Context(), http.MethodPost, p.monitor+"/vrooli.system_monitor.v1.settings.SettingsService/SetMaintenanceState", strings.NewReader(`{"maintenanceState":"active"}`)))
		ask.Header.Set("Content-Type", "application/json")
		ask.Header.Set("Authorization", "Bearer "+p.bearer)
		answer := must[*http.Response](p)(http.DefaultClient.Do(ask))
		answer.Body.Close()
		if answer.StatusCode != http.StatusOK {
			p.Fatalf("starting to collect: %s", answer.Status)
		}
		spec := command("Water the plants", little(), "/bin/true")
		spec.When = at(time.Now().Add(20 * time.Hour))
		p.plan(&tasksv1.PlanTaskRequest{ComputerId: p.studio(), Spec: spec})
	}, person.nothingLeft)
}
