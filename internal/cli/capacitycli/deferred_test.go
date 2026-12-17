package capacitycli

import (
	"bytes"
	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
	"strings"
	"testing"
	"time"
)

// (h) A job with no demand is refused, self-admitting or not: an unknown size
// is not zero. One pool at 0 is fine.
func TestDeferRefusesAJobWithNoDemand(t *testing.T) {
	_, err := ParseDeferRequest([]string{"--run", "45m", "--", "sh", "-c", "echo hi"}, time.Now())
	if err == nil || !strings.Contains(err.Error(), "unknown size is not zero") {
		t.Fatalf("err = %v, want the unknown-size refusal", err)
	}
	for _, args := range [][]string{
		{"--self-admits", "--run", "45m", "--", "true"},
		{"--self-admits", "--vram", "0", "--ram", "0", "--cpu", "0", "--run", "45m", "--", "true"},
	} {
		if _, err := ParseDeferRequest(args, time.Now()); err == nil || !strings.Contains(err.Error(), "name at least one pool") {
			t.Fatalf("%v: err = %v, want the unknown-size refusal", args, err)
		}
	}
	if _, err := ParseDeferRequest([]string{"--self-admits", "--vram", "0", "--ram", "8GiB", "--run", "45m", "--", "true"}, time.Now()); err != nil {
		t.Fatalf("a self-admitting job with one sized pool was refused: %v", err)
	}
}

func TestParseDeferRequest(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	req, err := ParseDeferRequest([]string{
		"--vram", "9GiB", "--ram", "16GiB", "--cpu", "2000", "--run", "45m", "--after", "2h",
		"--by", "2026-12-11T06:00:00Z", "--no-reclaim", "--env", "A=1", "--env", "B=x=y", "--dir", "/srv",
		"--", "resource-model-forge", "jobs", "run", "--id", "J",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if req.Demand.VRAMBytes != 9<<30 || req.Demand.RAMBytes != 16<<30 || req.Demand.CPUMilli != 2000 {
		t.Fatalf("demand = %+v", req.Demand)
	}
	if req.Run != 45*time.Minute || !req.After.Equal(now.Add(2*time.Hour)) || req.By.IsZero() || !req.NoReclaim {
		t.Fatalf("request = %+v", req)
	}
	if strings.Join(req.Argv, " ") != "resource-model-forge jobs run --id J" || req.Env["B"] != "x=y" || req.Dir != "/srv" {
		t.Fatalf("command = %v env = %v dir = %q; flags after -- belong to the command", req.Argv, req.Env, req.Dir)
	}
	if _, err := ParseDeferRequest([]string{"--ram", "1GiB", "sh"}, now); err == nil {
		t.Fatal("a command without -- was accepted")
	}
}

func TestParseQueueAndRunRequests(t *testing.T) {
	for _, args := range [][]string{nil, {"show", "j1"}, {"cancel", "j1"}, {"run", "--once"}} {
		if _, err := ParseQueueRequest(args); err != nil {
			t.Fatalf("queue %v: %v", args, err)
		}
	}
	for _, args := range [][]string{{"show"}, {"bogus"}, {"--once"}} {
		if _, err := ParseQueueRequest(args); err == nil {
			t.Fatalf("queue %v was accepted", args)
		}
	}
	if _, err := ParseRunRequest([]string{"--", "make", "build"}); err == nil {
		t.Fatal("capacity run without a demand was accepted")
	}
	req, err := ParseRunRequest([]string{"--ram", "8GiB", "--cpu", "4000", "--", "make", "build"})
	if err != nil || req.Demand.RAMBytes != 8<<30 || req.Demand.CPUMilli != 4000 || strings.Join(req.Argv, " ") != "make build" {
		t.Fatalf("run = %+v err = %v", req, err)
	}
}

// The exact form Model Forge submits: zero pools mean "not needed", plain
// integers are bytes and millicores, --by takes a delay, and everything after
// -- belongs to the command.
func TestParseDeferRequestModelForgeContract(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	req, err := ParseDeferRequest([]string{
		"--id", "model-forge:j1", "--owner", "model-forge", "--series", "lora-sdxl", "--tier", "batch",
		"--vram", "0", "--ram", "17179869184", "--cpu", "0", "--run", "45m", "--self-admits", "--by", "8h", "--after", "2026-12-10T23:00:00Z",
		"--", "resource-model-forge", "jobs", "run", "--id", "j1", "--admit", "--allow-reclaim", "--deferred", "--timeout", "2h",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if req.ID != "model-forge:j1" || req.Owner != "model-forge" || req.Series != "lora-sdxl" || req.Tier != "batch" || !req.SelfAdmits {
		t.Fatalf("request = %+v", req)
	}
	if req.Demand.VRAMBytes != 0 || req.Demand.RAMBytes != 17179869184 || req.Demand.CPUMilli != 0 {
		t.Fatalf("demand = %+v, want 16 GiB of RAM and no other pool", req.Demand)
	}
	if !req.By.Equal(now.Add(8*time.Hour)) || !req.After.Equal(time.Date(2026, 12, 10, 23, 0, 0, 0, time.UTC)) {
		t.Fatalf("by = %s after = %s", req.By, req.After)
	}
	if strings.Join(req.Argv, " ") != "resource-model-forge jobs run --id j1 --admit --allow-reclaim --deferred --timeout 2h" {
		t.Fatalf("argv = %v", req.Argv)
	}
}

func TestParseQueueReschedule(t *testing.T) {
	req, err := ParseQueueRequest([]string{"reschedule", "build", "--after", "2030-01-01T12:00:00Z"})
	if err != nil || req.ID != "build" || req.After.UTC().Hour() != 12 {
		t.Fatalf("%+v %v", req, err)
	}
	for _, args := range [][]string{{"reschedule", "id"}, {"reschedule", "--after", "2h"}, {"show", "id", "--after", "2h"}, {"reschedule", "id", "--once", "--after", "2h"}} {
		if _, err := ParseQueueRequest(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestQueueReceiptsExcludeEnvironmentWithoutChangingRunner(t *testing.T) {
	job := schedule.Job{ID: "task", Command: &schedule.Command{Argv: []string{"build"}, Env: map[string]string{"KEY": "private-value"}}}
	var out bytes.Buffer
	if err := RenderDefer(&out, cliout.FormatJSON, capacityapp.DeferOutput{Job: job}); err != nil {
		t.Fatal(err)
	}
	if err := RenderQueueJob(&out, cliout.FormatJSON, capacityapp.QueueJobDetail{Job: job}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "private-value") || strings.Contains(out.String(), `"env"`) || job.Command.Env["KEY"] != "private-value" {
		t.Fatal("environment leaked into receipts or was removed from the job")
	}
}
