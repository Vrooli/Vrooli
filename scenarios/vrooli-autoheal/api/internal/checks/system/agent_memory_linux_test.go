package system

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/platform"
)

func incidentSample() memorySample {
	return memorySample{Worker: workerID{Scope: "vrooli-agent-codex-fixture.scope", PID: 202090, Parent: 201954, Start: "5", ParentStart: "4"}, Program: "MainThread", Current: 9176162304, High: 8 << 30, HighEvents: 1677957, FullAvg10: 54.89, RSS: 7220392 << 10, Swap: 9270736 << 10, TestWorker: true}
}

func replayMemory(s *memorySample, now *time.Time) *AgentMemoryCheck {
	c := NewAgentMemoryCheck()
	c.now = func() time.Time { return *now }
	c.scan = func(context.Context) ([]memorySample, error) { return []memorySample{*s}, nil }
	c.open = func(int) (process.Handle, error) { return nil, errors.New("must not open a real incident PID") }
	return c
}

type memoryPolicy bool

func (memoryPolicy) IsCheckEnabled(string) bool      { return true }
func (p memoryPolicy) IsAutoHealEnabled(string) bool { return bool(p) }
func (memoryPolicy) GetAutoHealOn(string) string     { return "critical" }

func TestAgentMemoryIncidentRecovery(t *testing.T) {
	// A disposable sleeping child exercises the real pidfd and exit path.
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	now := time.Now()
	s := incidentSample()
	s.Worker.PID = cmd.Process.Pid
	c := replayMemory(&s, &now)
	c.open = process.OpenHandle
	ctx := context.Background()
	if r := c.Run(ctx); r.Status != checks.StatusWarning || len(c.RecoveryActions(&r)) != 0 {
		t.Fatal(r)
	}
	now = now.Add(15 * time.Second)
	s.HighEvents++
	r := c.Run(ctx)
	if r.Status != checks.StatusCritical || len(c.RecoveryActions(&r)) != 1 {
		t.Fatal(r)
	}
	reg := checks.NewRegistry(&platform.Capabilities{Platform: platform.Linux})
	reg.Register(c)
	policy, err := checks.NewAutoHealPolicyFromGlobal(300, 3, 30, 300, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.SetAutoHealPolicy(policy); err != nil {
		t.Fatal(err)
	}
	reg.SetConfigProvider(memoryPolicy(false))
	if a := reg.RunAutoHeal(ctx, []checks.Result{r}); len(a) != 1 || a[0].Attempted {
		t.Fatal(a)
	}
	reg.SetConfigProvider(memoryPolicy(true))
	if a := reg.RunAutoHeal(ctx, []checks.Result{r}); len(a) != 1 || !a[0].Attempted || !a[0].ActionResult.Success {
		t.Fatal(a)
	}
	if a := c.ExecuteAction(ctx, stopWorker); a.Success {
		t.Fatal("replayed decision")
	}
	s.Current = 1 << 30
	if r := c.Run(ctx); r.Status != checks.StatusOK {
		t.Fatal(r)
	}
}

type inertWorker struct{ signaled bool }

func (*inertWorker) Alive() (bool, error) { return true, nil }
func (w *inertWorker) Signal(bool) error  { w.signaled = true; return errors.New("unexpected signal") }
func (*inertWorker) Close() error         { return nil }

func TestAgentMemoryRefusals(t *testing.T) {
	for name, change := range map[string]func(*memorySample){
		"agent or unknown workload": func(s *memorySample) { s.TestWorker = false },
		"reused PID":                func(s *memorySample) { s.Worker.Start = "6" },
		"new runner":                func(s *memorySample) { s.Worker.ParentStart = "6" },
		"different scope":           func(s *memorySample) { s.Worker.Scope = "other" },
		"healthy":                   func(s *memorySample) { s.FullAvg10 = 0 },
		"below threshold":           func(s *memorySample) { s.Current = 6 << 30 },
		"smaller worker":            func(s *memorySample) { s.Swap = 0 },
		"cold pages only":           func(s *memorySample) { s.RSS = 1 << 30 },
		"counter reset":             func(s *memorySample) { s.HighEvents = 1 },
		"new budget":                func(s *memorySample) { s.High = 7 << 30 },
	} {
		for _, late := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				now := time.Now()
				s := incidentSample()
				c := replayMemory(&s, &now)
				w := new(inertWorker)
				c.open = func(int) (process.Handle, error) { return w, nil }
				ctx := context.Background()
				c.Run(ctx)
				now = now.Add(15 * time.Second)
				s.HighEvents++
				if !late {
					change(&s)
				}
				r := c.Run(ctx)
				if late {
					change(&s)
				} else if len(c.RecoveryActions(&r)) > 0 {
					t.Fatal(r)
				}
				if a := c.ExecuteAction(ctx, stopWorker); a.Success || w.signaled {
					t.Fatal(a)
				}
			})
		}
	}
}
func TestAgentMemoryNeedsFreshEvidence(t *testing.T) {
	for _, step := range []time.Duration{time.Second, 15 * time.Second, 2 * time.Minute} {
		now := time.Now()
		s := incidentSample()
		c := replayMemory(&s, &now)
		ctx := context.Background()
		c.Run(ctx)
		now = now.Add(step)
		if step != 15*time.Second {
			s.HighEvents++
		}
		if r := c.Run(ctx); len(c.RecoveryActions(&r)) != 0 || r.Status != checks.StatusWarning {
			t.Fatal(r)
		}
		c.scan = func(context.Context) ([]memorySample, error) { return nil, errors.New("pressure unreadable") }
		if r := c.Run(ctx); r.Status != checks.StatusWarning || len(c.previous) > 0 {
			t.Fatal(r)
		}
	}
}
func TestAgentMemoryKernelAndWorkerSignatures(t *testing.T) {
	if v, e := fullMemoryStall("some avg10=80.0\nfull avg10=54.89 avg60=54.63"); e != nil || v != 54.89 {
		t.Fatal(v, e)
	}
	for _, raw := range []string{"some avg10=95", "full avg10=NaN", "full avg10=103", "full avg10=-1"} {
		if _, e := fullMemoryStall(raw); e == nil {
			t.Fatal(raw)
		}
	}
	runner := []string{"node", "./node_modules/.bin/../vitest/vitest.mjs", "run", "--maxWorkers", "1"}
	child := []string{"node", "--experimental-import-meta-resolve", "--require", "/repo/node_modules/vitest/suppress-warnings.cjs", "--conditions", "node", "--conditions", "development", "/repo/node_modules/vitest/dist/workers/forks.js"}
	if !vitestFork(child, runner) {
		t.Fatal("missed captured Vitest 4 invocation")
	}
	if vitestFork([]string{"node", "server.js", child[8]}, runner) || vitestFork(child, runner[:2]) || vitestFork(child, []string{"node", runner[1], "watch"}) || vitestFork([]string{"node", "--require", child[8]}, runner) {
		t.Fatal("accepted unrelated or ambiguous entry point")
	}
}
