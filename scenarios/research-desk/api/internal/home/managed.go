package home

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// ManagedObservation describes runtime activity only. A completed manager
// process says nothing about whether the research passed its landing checks.
type ManagedObservation struct {
	RepeatedStep  bool
	WaitAttention string
	State         State
	Detail        string
	Ended         time.Time
}
type ManagedLookup func(ctx context.Context, runID, sessionID, charter string) (ManagedObservation, error)

type ObservedManager struct {
	RunID, SessionID string
}

func (c *Commission) EngineLaunch() bool {
	if c.Launch != nil && (c.Launch.ManagerRunner == "opencode" || c.Launch.ManagedSessionID != "") {
		return true
	}
	_, exists := c.File(LaunchFile)
	return (c.Launch != nil || exists) && c.Spec != nil && c.Spec.ManagerRunner == "opencode"
}

func (c *Commission) deriveEngine(ctx context.Context, env deriveEnv, lookup ManagedLookup) {
	c.ObservedManager = nil
	l := c.Launch
	source := filepath.Join(c.Dir, LaunchFile)
	c.State, c.StateRule = StateUnknown, "OpenCode launch has no verified receipt. Check the original dispatch in Agent Manager before retrying."
	c.NeverStarted = NeverStarted{Reason: "LAUNCH.json records a managed launch attempt"}
	c.Started = Time{Evidence: Unknown("no verified managed start")}
	c.AllowanceEnd = c.Started
	c.Ended = Time{Evidence: Unknown("managed run end unconfirmed")}
	var repeated bool
	var waitAttention string
	defer func() {
		c.LastWrite, c.TouchedAfterEnd = c.writes(env)
		c.Stalled = c.State == StateLive && c.LastWrite.Known && env.now.Sub(c.LastWrite.Value) > StallAfter
		c.Flags = c.windowFlags(env.now)
		if c.State == StateLive && repeated {
			c.Flags = append(c.Flags, "Repeated next step. Compare target readings and verify live waits before redirecting the manager.")
		}
		if c.State == StateUnknown {
			c.Flags = append(c.Flags, c.StateRule)
		}
		if c.State.Running() && c.AllowanceEnd.Known && !env.now.Before(c.AllowanceEnd.Value) {
			c.Flags = append(c.Flags, "Allowance expired. Check closeout and reconcile run "+l.ManagedRunID+" through Agent Manager. The original deadline prevents further wakes.")
		} else if c.State == StatePaused && waitAttention != "" {
			c.Flags = append(c.Flags, waitAttention)
		}
	}()
	if f, ok := c.File(LaunchFile); ok {
		c.StateEvidence = append(c.StateEvidence, From(source, f.Modified))
	}
	if l == nil || l.Failed != nil || l.CommissionID != c.ID || l.LaunchedBy != "desk" || l.ManagerRuntime != "agent-manager" || l.ManagerRunner != "opencode" ||
		c.Spec == nil || c.Spec.ManagerRuntime != l.ManagerRuntime || c.Spec.ManagerRunner != l.ManagerRunner ||
		l.WebConsoleSessionID != "" || l.ThreadID != "" || l.GoalDelivery != "prompt_carried" || l.ManagedRunID == "" || strings.TrimSpace(l.ManagedSessionID) == "" ||
		l.Authority == nil || l.Authority.Operation != "research.launch" || l.Authority.Target != "research-desk:commission/"+c.ID || !slices.Contains(l.ManagedChecks, *l.Authority) {
		return
	}
	var sent, verified time.Time
	for _, step := range l.Steps {
		switch step.Step {
		case "goal_sent":
			if !sent.IsZero() {
				return
			}
			sent = step.At
		case "goal_verified":
			if !verified.IsZero() {
				return
			}
			verified = step.At
		}
	}
	if sent.IsZero() || !sent.Equal(l.Authority.CheckedAt) || verified.Before(l.Authority.CheckedAt) || verified.After(env.now) {
		return
	}
	c.Started = Time{Value: sent, Evidence: From(source, sent)}
	if c.AllowanceEv.Known {
		c.AllowanceEnd = Time{Value: sent.Add(c.Allowance), Evidence: c.AllowanceEv}
		c.AllowanceEnd.Reason = "managed goal handoff plus allowance"
		c.StateEvidence = append(c.StateEvidence, c.AllowanceEnd.Evidence)
	}
	runSource := "agent-manager:run/" + l.ManagedRunID
	c.StateRule = "Cannot confirm OpenCode run " + l.ManagedRunID + " and its session. Check Agent Manager before starting another commission."
	if lookup == nil {
		return
	}
	observation, err := lookup(ctx, l.ManagedRunID, l.ManagedSessionID, filepath.Join(c.Dir, CharterFile))
	if err != nil || (observation.State != StateLive && observation.State != StatePaused && observation.State != StateStopped) {
		return
	}
	c.ObservedManager = &ObservedManager{RunID: l.ManagedRunID, SessionID: l.ManagedSessionID}
	repeated = observation.RepeatedStep
	waitAttention = observation.WaitAttention
	c.State = observation.State
	c.StateRule = fmt.Sprintf("OpenCode run %s %s", l.ManagedRunID, observation.Detail)
	c.StateEvidence = append(c.StateEvidence, Evidence{Known: true, Source: runSource, AsOf: env.now, Reason: c.StateRule})
	if c.State == StateStopped {
		if closed, why := c.Closed(); closed {
			c.State = StateEnded
			c.StateRule += ". " + why
		}
		if !observation.Ended.Before(sent) && !observation.Ended.After(env.now) {
			c.Ended = Time{Value: observation.Ended, Evidence: From(runSource, env.now)}
		}
	}
}

// Keep the shared budget for runtime reads independent of native session
// discovery and supervision scripts. One stalled run must not mask its peers.
func deriveEngines(ctx context.Context, commissions []*Commission, env deriveEnv, lookup ManagedLookup) {
	if len(commissions) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	jobs := make(chan *Commission)
	var workers sync.WaitGroup
	for range min(4, len(commissions)) {
		workers.Go(func() {
			for c := range jobs {
				c.deriveEngine(ctx, env, lookup)
			}
		})
	}
	for _, c := range commissions {
		jobs <- c
	}
	close(jobs)
	workers.Wait()
}
