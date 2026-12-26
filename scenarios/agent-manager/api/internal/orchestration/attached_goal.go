// Evaluate attached goal observations without taking ownership of the session.
package orchestration

import (
	"fmt"
	"strings"

	"agent-manager/internal/config"
	"agent-manager/internal/domain"
)

// AttachedGoalObservation belongs to the session owner. Turn counts continuations
// already sent after the initial prompt. Tools counts successful calls this turn.
type AttachedGoalObservation struct {
	MaxFollowUps     *int              `json:"maxFollowUps,omitempty"`
	CompactPercent   *int              `json:"compactPercent,omitempty"`
	RefreshObjective bool              `json:"refreshObjective,omitempty"`
	Harness          domain.RunnerType `json:"harness,omitempty"`
	Steering         string            `json:"steering,omitempty"`
	IdleRetry        bool              `json:"idleRetry,omitempty"`
	Repaired         bool              `json:"repaired,omitempty"`
	Model            string            `json:"model,omitempty"`
	OutputTokens     int64             `json:"outputTokens,omitempty"`
	ContextTokens    int64             `json:"contextTokens,omitempty"`
	ContextLimit     int64             `json:"contextLimit,omitempty"`
	Objective        string            `json:"objective"`
	Turn             int               `json:"turn"`
	Output           string            `json:"output"`
	PreviousOutput   string            `json:"previousOutput"`
	Tools            int               `json:"tools"`
	PreviousTools    int               `json:"previousTools"`
	Initial          bool              `json:"initial"`
}

type AttachedGoalDecision struct {
	IdleRetry bool   `json:"idleRetry,omitempty"`
	Compact   bool   `json:"compact,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason"`
	Prompt    string `json:"prompt"`
	Action    string `json:"action"`
}

// DecideAttachedGoal never launches or resumes a run. The two-report window
// covers the default policy's single grace turn for an unknown verdict.
func (o *Orchestrator) DecideAttachedGoal(obs AttachedGoalObservation) AttachedGoalDecision {
	settings := config.DefaultLevers()
	if o != nil {
		settings = o.runLevers()
	}
	return decideAttachedGoal(obs, settings.GoalLoop)
}

func decideAttachedGoal(obs AttachedGoalObservation, settings config.GoalLoopLevers) AttachedGoalDecision {
	objective := strings.TrimSpace(obs.Objective)
	g := goalObservation{context: obs.ContextTokens, output: obs.OutputTokens, activity: obs.Tools > 0,
		text: obs.Output, steering: obs.Steering, original: objective}
	if obs.Harness == "" {
		obs.Harness = domain.RunnerTypeOpenCode
	}
	if obs.CompactPercent != nil {
		settings.CompactPercent = *obs.CompactPercent
	}
	g.classifyUsage(obs.Harness, obs.Model, obs.ContextLimit, settings)
	if obs.Initial {
		prompt := objective
		if g.pressure {
			prompt = g.reanchor("Resume the original goal with the latest guidance.")
		} else if obs.Steering != "" {
			prompt += "\n\nUser guidance:\n" + obs.Steering
		}
		return AttachedGoalDecision{Status: "running", Action: "start", Prompt: prompt + "\n\n" + GoalMarkerInstruction, Compact: g.pressure, Reason: g.contextReason()}
	}
	previous, step, previousRepair := settledGoalVerdict(obs.PreviousOutput, obs.PreviousTools > 0, false)
	v, why, repair := settledGoalVerdict(obs.Output, obs.Tools > 0, obs.Repaired || obs.Turn > 0 && previousRepair)
	unknown := 0
	if v == GoalUnknown {
		unknown++
		if obs.Turn > 0 && previous == GoalUnknown {
			unknown++
		}
	}
	policy := DefaultGoalLoopPolicy()
	if obs.MaxFollowUps != nil {
		policy.MaxTurns = *obs.MaxFollowUps
	}
	if done, reason := policy.Decide(v, obs.Turn, unknown); done {
		// Even a tool-backed claim requires independent verification.
		if v == GoalBlocked {
			reason = "goal_blocked: " + oneLine(why)
		}
		return AttachedGoalDecision{Status: "stalled", Action: "stop", Reason: reason}
	}
	repeated := obs.Turn > 0 && previous == GoalContinue && !previousRepair && !repair && v == GoalContinue && repeatedGoalReport(oneLine(obs.Output), oneLine(obs.PreviousOutput), oneLine(why), oneLine(step))
	if stalledGoalRetry(obs.IdleRetry && obs.PreviousTools == 0, repeated, obs.Tools > 0, oneLine(obs.Output), oneLine(obs.PreviousOutput)) {
		return AttachedGoalDecision{Status: "stalled", Action: "stop", Reason: "no_progress"}
	}
	action := "continue"
	if repair {
		action = "verify"
	}
	reason := "Next step: " + oneLine(why)
	if repeated {
		reason = "The next step repeated. Asked for a different approach."
	} else if repair {
		reason = "No tool activity supported the claim. Asked for reproducible evidence."
	} else if v == GoalUnknown {
		reason = "No clear verdict. Requested a status line."
	}
	// A measured ongoing conversation already carries the full objective.
	// Reinsert it once in the post-compaction history, or in the contract
	// when the provider cannot establish continuity.
	if obs.RefreshObjective || g.pressure || (g.context > 0 && g.window > 0 && !repair && !repeated && v == GoalContinue) {
		objective = ""
	}
	reason = strings.TrimSpace(reason + " " + g.contextReason())
	prompt := settledGoalPrompt(objective, obs.Turn+1, v, g.low, g.activity, repair, repeated)
	if g.pressure {
		prompt = g.reanchor(prompt)
	}
	if obs.RefreshObjective {
		if !g.pressure {
			prompt = "Current objective:\n" + g.original + "\n\nUser guidance:\n" + g.steering + "\n\n" + prompt
		}
		prompt = "The user updated the goal. Follow the current objective and guidance below wherever they supersede earlier user requests.\n" + prompt
	}
	return AttachedGoalDecision{Status: "running", Action: action, Reason: reason, Prompt: prompt, IdleRetry: repeated && !g.activity, Compact: g.pressure}
}

func (g goalObservation) contextReason() string {
	if g.context <= 0 || g.window <= 0 {
		return ""
	}
	return fmt.Sprintf("Context %.1f%% (%d of %d tokens). Compaction threshold %d%%.", 100*float64(g.context)/float64(g.window), g.context, g.window, g.compactPercent)
}
