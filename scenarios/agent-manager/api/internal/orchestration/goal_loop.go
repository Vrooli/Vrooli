// Interprets goal verdicts and applies turn and uncertainty limits.
package orchestration

import (
	"strings"

	agentconfig "agent-manager/internal/config"
)

// Engine goal loop — the non-interactive mimic of a harness `/goal`.
//
// A harness `/goal` does two jobs: re-inject the objective after compaction, and
// decide continue vs stop. Both are reproducible engine-side for any codec-pipe
// runner (OpenCode; Codex/Claude non-interactive), so goal pursuit no longer
// requires an interactive session or a provider goal. Design and seam:
// .vrooli/work/engine-goal-loop/README.md. This file is the pure, testable core;
// goal_loop_driver.go applies it at settled invocation boundaries.

// GoalVerdict is the completion judgement at a turn boundary.
type GoalVerdict string

const (
	GoalPending  GoalVerdict = "pending_verification"
	GoalAchieved GoalVerdict = "achieved"
	GoalBlocked  GoalVerdict = "blocked"
	GoalContinue GoalVerdict = "continue"
	GoalUnknown  GoalVerdict = "unknown"
)

// GoalStatusMarker is the terminal-line marker a completion contract asks the
// agent to emit, so the engine can classify the run's own output with no extra
// model call. One line, at the end of the final message.
const GoalStatusMarker = "GOAL-STATUS:"

const blockerPlaceholder = "<the one decision you need>"

// GoalMarkerInstruction is appended to a completion contract (initial prompt and
// every restatement) so the loop always has a signal to read.
const GoalMarkerInstruction = "A failed route or a large change is not a reason to stop. Use the relevant planning or design method, record the revised approach and test it. " +
	"Hold actions that require approval and their dependents. Advance independent work first. Report blocked only when no authorized route remains. " +
	"Explain the failed attempts, evidence and who can clear the obstacle. Replace the placeholders below.\n" +
	"End your final message with exactly one line: \"" +
	GoalStatusMarker + " achieved\", \"" + GoalStatusMarker + " blocked - " + blockerPlaceholder + "\", or \"" +
	GoalStatusMarker + " continue - <what is next>\"."

// CompletionVerdict classifies the run's own final assistant text against its
// completion contract: the last GoalStatusMarker line decides. No marker, or an
// unrecognized value, is GoalUnknown with a reason (the loop treats unknown as
// one more turn, then stops - it never loops forever).
func CompletionVerdict(assistantText string) (GoalVerdict, string) {
	value, reason, ok := lastGoalStatus(assistantText)
	if !ok {
		return GoalUnknown, "no " + GoalStatusMarker + " marker in the final message"
	}
	switch strings.ToLower(value) {
	case "achieved", "complete", "completed", "done", "met", "satisfied":
		return GoalAchieved, reason
	case "blocked", "block":
		return GoalBlocked, reason
	case "continue", "ongoing", "in-progress", "in_progress", "wip":
		return GoalContinue, reason
	default:
		return GoalUnknown, "unrecognized " + GoalStatusMarker + " value: " + value
	}
}

// Only the final line is a control signal. Quoted or embedded examples are prose.
func lastGoalStatus(text string) (value, reason string, ok bool) {
	text = strings.TrimSpace(text)
	line := strings.TrimSpace(text[strings.LastIndexByte(text, '\n')+1:])
	if len(line) < len(GoalStatusMarker) || !strings.EqualFold(line[:len(GoalStatusMarker)], GoalStatusMarker) {
		return "", "", false
	}
	value, reason = splitVerdict(strings.TrimSpace(line[len(GoalStatusMarker):]))
	return value, reason, value != ""
}

// splitVerdict splits "achieved - because ..." into ("achieved", "because ...").
func splitVerdict(rest string) (value, reason string) {
	rest = strings.TrimLeft(rest, " \t-:\u2014\u2013")
	// Preserve the hyphen inside the supported in-progress alias.
	if len(rest) >= len("in-progress") && strings.EqualFold(rest[:len("in-progress")], "in-progress") {
		rest = "in_progress" + rest[len("in-progress"):]
	}
	if cut := strings.IndexAny(rest, " \t-:\u2014\u2013"); cut >= 0 {
		return strings.TrimSpace(rest[:cut]), strings.TrimSpace(strings.TrimLeft(rest[cut:], " \t-:\u2014\u2013"))
	}
	return strings.TrimSpace(rest), ""
}

// GoalLoopPolicy bounds the engine loop so it can never run forever. When the loop
// is wired it moves into config.Levers (the "no literal thresholds" rule); it
// lives here now so the pure core is testable without a live run.
type GoalLoopPolicy struct {
	// MaxTurns caps the number of engine-issued continuation turns after the
	// initial turn. Reached -> terminal reason "budget".
	MaxTurns int
	// MaxUnknown bounds consecutive GoalUnknown verdicts (a run that never emits
	// the marker) before stopping as "no_verdict".
	MaxUnknown int
}

// DefaultGoalLoopPolicy is the bounded default; MaxUnknown 2 is the design's
// "one grace turn on a missing marker, then stop".
func DefaultGoalLoopPolicy() GoalLoopPolicy { return GoalLoopPolicy{MaxTurns: 40, MaxUnknown: 2} }

// GoalPolicyFromLevers is the one mapping from the declared control surface
// (config.GoalLoopLevers) to the loop's bounds, so the loop has no hidden
// thresholds.
func GoalPolicyFromLevers(l agentconfig.Levers) GoalLoopPolicy {
	return GoalLoopPolicy{MaxTurns: l.GoalLoop.MaxTurns, MaxUnknown: l.GoalLoop.MaxConsecutiveUnknown}
}

// GoalLoopEnabled reports whether the engine loop is on for this lever set.
func GoalLoopEnabled(l agentconfig.Levers) bool { return l.GoalLoop.Enabled }

// Decide applies the verdict to the policy state and says whether to run another
// turn. turns is the number already issued; unknown is the consecutive-unknown
// count after this verdict. done=false means issue another turn; the returned
// reason is the terminal reason when done=true.
func (p GoalLoopPolicy) Decide(verdict GoalVerdict, turns, unknown int) (done bool, reason string) {
	switch verdict {
	case GoalPending, GoalAchieved:
		return true, "pending_verification"
	case GoalBlocked:
		return true, "goal_blocked"
	}
	if p.MaxUnknown > 0 && unknown >= p.MaxUnknown {
		return true, "no_verdict"
	}
	if p.MaxTurns <= 0 {
		p.MaxTurns = DefaultGoalLoopPolicy().MaxTurns
	}
	if turns >= p.MaxTurns {
		return true, "budget"
	}
	return false, ""
}

// GoalTurnCondition classifies what a turn boundary needs, so the continuation
// matches the operator's supervision protocol instead of a single generic push.
// The engine conditions it on what it can observe without a model call - the
// verdict and the number of continuations already issued. Richer judgement
// (diminishing returns, a repeated failure, a change of approach) stays with the
// manager and its charter; the engine is the mechanical floor.
type GoalTurnCondition int

const (
	// GoalConditionNormal is the first continuations: a plain ambitious push.
	GoalConditionNormal GoalTurnCondition = iota
	// GoalConditionRepeated is several continuations without a completion: the
	// operator's "keep going, do not shrink, this is the most important thing"
	// escalation, which also states that a no-change turn is under-delivery.
	GoalConditionRepeated
	// GoalConditionMissingMarker is a turn that reported no GOAL-STATUS line:
	// ask again for the one-line completion status the loop reads.
	GoalConditionMissingMarker
	GoalConditionVerify
)

// goalContinuationTurn is how many continuations run before the restatement
// escalates from the plain push to the "do not shrink" push.
const goalContinuationTurn = 3

// ClassifyGoalTurn picks the continuation condition from the continuations
// already issued. It needs no model call and treats the first turns as normal.
func ClassifyGoalTurn(turn int) GoalTurnCondition {
	if turn >= goalContinuationTurn {
		return GoalConditionRepeated
	}
	return GoalConditionNormal
}

// GoalContinuation is the continuation message for one condition: it keeps the
// objective present at turn start (the job the native goal did after compaction)
// and pushes ambition, so the run does not shrink toward a corner. Every variant
// ends with the completion contract and the marker instruction, so the loop
// always has a signal to read.
func GoalContinuation(kernel string, condition GoalTurnCondition) string {
	var base string
	switch condition {
	case GoalConditionVerify:
		base = "No successful tool result was observed this turn. Check the claimed outcome against each completion criterion. Provide reproducible evidence from the relevant checks or existing artifacts. Change only what the checks show is missing."
	case GoalConditionRepeated:
		base = "You are still not done and this work is the most important thing in the area right now. " +
			"Do not shrink the goal and do not stop at a small, safe slice. Re-read your charter, take on the largest real piece you can complete and verify this turn, and make a real, verified change. " +
			"A turn that changes nothing is under-delivery unless you obtained decisive evidence or verified a live wait. Preserve running jobs and advance independent work. Name any remaining blocker and what clears it."
	case GoalConditionMissingMarker:
		base = "Continue the same task, then report your completion status in one line (see below). A turn with no status line leaves the loop blind to whether the goal is met, blocked or still open."
	default:
		base = "Continue the same task in this conversation. Re-read your charter; stay ambitious and do not shrink the goal. " +
			"Report what changed, what is verified and what remains, then keep working toward the destination."
	}
	if kernel = strings.TrimSpace(kernel); kernel != "" {
		base += "\n\nCompletion contract (engine-owned), unchanged:\n" + kernel
	}
	return base + "\n\n" + GoalMarkerInstruction
}

// GoalRestatement is the plain continuation for the first turns; kept as the
// stable entry point for callers that do not classify the turn.
func GoalRestatement(kernel string) string {
	return GoalContinuation(kernel, GoalConditionNormal)
}

// settledGoalVerdict classifies a settled report without trusting a self-reported success.
func settledGoalVerdict(text string, activity, repaired bool) (GoalVerdict, string, bool) {
	verdict, why := CompletionVerdict(text)
	repair := verdict == GoalAchieved && !activity && !repaired
	if repair {
		verdict, why = GoalContinue, "no observed tool success; verify the claim"
	} else if verdict == GoalAchieved {
		verdict, why = GoalPending, "independent checks required"
	}
	if verdict == GoalBlocked && (why == "" || strings.EqualFold(oneLine(why), blockerPlaceholder)) {
		verdict, why = GoalUnknown, "missing blocker"
	}

	return verdict, why, repair
}

func settledGoalPrompt(kernel string, turns int, verdict GoalVerdict, lowUsage, activity, repair, repeated bool) string {
	condition := ClassifyGoalTurn(turns)
	if lowUsage && !activity {
		condition = GoalConditionRepeated
	}
	if verdict == GoalUnknown {
		condition = GoalConditionMissingMarker
	}
	if repair {
		return GoalContinuation(kernel, GoalConditionVerify)
	}
	message := GoalContinuation(kernel, condition)
	if lowUsage && activity && verdict == GoalContinue && !repeated {
		message = "This was a short turn with successful tool activity. Identify which acceptance check advanced, then carry the largest remaining task through verification.\n" + message
	}
	if !repair && verdict == GoalContinue && repeated {
		message = "You repeated the same report or next step. Compare the last two attempts against the acceptance checks. If the target moved, show the difference and continue. If a job is still running, verify its handle and advance independent work. Otherwise change approach, address the underlying obstacle and replay the failing case. If that route also failed, leave the manager the failed approaches, evidence and a concrete alternative for reassignment.\n" + message
	}
	return message
}
