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
	if once, err := ParseQueueRun([]string{"--once"}); err != nil || !once {
		t.Fatalf("queue-run --once = %v, %v", once, err)
	}
	if err := ParseNone(CommandQueue, []string{"cancel", "j1"}); err == nil {
		t.Fatal("the listing verb took an action; Bridge grants it as read only")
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

// When to start is one choice, for a new job and for a waiting one.
func TestWhenToStartIsOneChoice(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	in2h := now.Add(2 * time.Hour)
	for _, tc := range []struct {
		flags []string
		start schedule.StartMode
		after time.Time
	}{
		{[]string{"--now"}, schedule.StartNow, time.Time{}},
		{[]string{"--at", "2h"}, schedule.StartAt, in2h},
		{[]string{"--after", "2h"}, schedule.StartQuiet, in2h},
	} {
		req, err := ParseDeferRequest(append(append([]string{"--ram", "1GiB"}, tc.flags...), "--", "true"), now)
		if err != nil || req.Start != tc.start || !req.After.Equal(tc.after) {
			t.Errorf("defer %v = %q %s, %v", tc.flags, req.Start, req.After, err)
		}
		if tc.start == schedule.StartNow {
			continue
		}
		job, err := ParseJobRequest(CommandJobReschedule, append([]string{"build"}, tc.flags...), now)
		if err != nil || job.ID != "build" || job.Start != tc.start || !job.After.Equal(tc.after) {
			t.Errorf("job-reschedule %v = %+v, %v", tc.flags, job, err)
		}
	}
	if _, err := ParseDeferRequest([]string{"--ram", "1GiB", "--now", "--at", "2h", "--", "true"}, now); err == nil {
		t.Error("a job was given two starts")
	}
	for _, args := range [][]string{{"id"}, {"--after", "2h"}, {"id", "--quiet", "--at", "2h"}, {"id", "--quiet", "--after", "2h"}} {
		if _, err := ParseJobRequest(CommandJobReschedule, args, now); err == nil {
			t.Errorf("job-reschedule %v was accepted", args)
		}
	}
	if job, err := ParseJobRequest(CommandJobReschedule, []string{"id", "--quiet"}, now); err != nil || job.Start != schedule.StartQuiet || !job.After.IsZero() {
		t.Errorf("job-reschedule --quiet = %+v, %v", job, err)
	}
}

func TestExtendNeedsTheNewLimit(t *testing.T) {
	if _, err := ParseJobRequest(CommandJobExtend, []string{"train"}, time.Now()); err == nil {
		t.Fatal("job-extend without --limit was accepted")
	}
	req, err := ParseJobRequest(CommandJobExtend, []string{"train", "--limit", "3h"}, time.Now())
	if err != nil || req.Limit != 3*time.Hour {
		t.Fatalf("job-extend = %+v, %v", req, err)
	}
}

func TestParseDeferKindRequest(t *testing.T) {
	req, err := ParseDeferKindRequest([]string{"build", "--input", "folder=/srv/a=b", "--asked-by", "agent:codex", "--now"}, time.Now())
	if err != nil || req.Kind != "build" || req.Inputs["folder"] != "/srv/a=b" || req.AskedByKind != schedule.AskedByAgent || req.AskedBy != "codex" {
		t.Fatalf("defer-kind = %+v, %v", req, err)
	}
	for _, args := range [][]string{nil, {"build", "--input", "folder"}, {"build", "--asked-by", "robot:x"}, {"build", "--dir", "/x"}, {"build", "--next-round"}} {
		if _, err := ParseDeferKindRequest(args, time.Now()); err == nil {
			t.Errorf("defer-kind %v was accepted", args)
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
