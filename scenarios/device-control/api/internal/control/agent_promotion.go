package control

import (
	"fmt"
	"slices"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (s *Service) PromoteAgent(id string) (AgentRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.agents[id]
	if !ok {
		return AgentRun{}, fmt.Errorf("agent run %q not found", id)
	}
	if a.State != "completed" || a.Result.Disposition != "passed" || a.Result.Incomplete {
		return AgentRun{}, fmt.Errorf("agent run %q is not eligible for promotion", id)
	}
	if a.DryRun {
		return AgentRun{}, fmt.Errorf("agent run %q was a dry-run and has no executable actuation history", id)
	}
	if len(a.PlannedSteps) == 0 {
		return AgentRun{}, fmt.Errorf("agent run %q has no executable steps to promote", id)
	}
	if err := validatePromotionTargets(a.Result); err != nil {
		return AgentRun{}, err
	}
	if !slices.ContainsFunc(a.PlannedSteps, func(step Step) bool { return !strategy.Operation(step.Kind).Assertion }) {
		return AgentRun{}, fmt.Errorf("agent run %q has no executable action to promote", id)
	}
	flowID := "agent-flow-" + a.ID
	steps := append([]Step(nil), a.PlannedSteps...)
	terminalStep, terminalOK := promotedAgentTerminalAssertion(a)
	if !terminalOK {
		return AgentRun{}, fmt.Errorf("promotion requires a replayable foreground-package or selected-control terminal outcome assertion")
	}
	if !strategy.Operation(steps[len(steps)-1].Kind).Assertion {
		steps = append(steps, terminalStep)
	} else if steps[len(steps)-1].Kind != terminalStep.Kind || steps[len(steps)-1].Target != terminalStep.Target {
		return AgentRun{}, fmt.Errorf("agent flow terminal assertion does not match the independently verified outcome")
	} else {
		steps[len(steps)-1] = terminalStep
	}
	flow := Flow{ID: flowID, Name: "Promoted agent goal: " + a.Goal, Steps: steps}
	if err := ValidatePromotionCandidate(flow); err != nil {
		return AgentRun{}, err
	}
	// Model completion and agent narrative chapters do not prove that a
	// reusable flow's assertions ran. Require actual matching flow chapters.
	for _, step := range flow.Steps[:len(flow.Steps)-1] {
		verified := slices.ContainsFunc(a.Result.Chapters, func(chapter Chapter) bool {
			return chapter.ID == step.ID && chapter.Disposition == "passed" && chapter.Outcome != nil &&
				chapter.Outcome.Action == step.Kind && chapter.Outcome.DispatchStatus == "acknowledged"
		})
		if !verified {
			return AgentRun{}, fmt.Errorf("promotion requires a verified flow chapter for step %q", step.ID)
		}
	}
	if !a.GoalVerified {
		return AgentRun{}, fmt.Errorf("promotion requires independently verified goal completion")
	}
	chapters := append([]Chapter(nil), a.Result.Chapters...)
	chapters = append(chapters, Chapter{ID: terminalStep.ID, Title: terminalStep.Kind, Disposition: "passed", Message: "terminal typed assertion was independently verified by this agent run and is included in the promoted replay flow"})
	s.runs[flowID] = RunResult{RunID: flowID, Disposition: "passed", Chapters: chapters}
	s.flowRuns[flowID] = flow
	a.PromotedFlowID = flowID
	a.State = "promoted"
	s.agents[id] = a
	return a, nil
}

func promotedAgentTerminalAssertion(agent AgentRun) (Step, bool) {
	const assertionID = "agent-terminal-assertion"
	switch {
	case agent.ExpectedForegroundPackage != "" && androidPackageName.MatchString(agent.ExpectedForegroundPackage):
		return Step{ID: assertionID, Kind: "assert-foreground", Target: agent.ExpectedForegroundPackage, RequiredCapabilities: []string{strategy.CapAppLifecycle}}, true
	case agent.ExpectedSelectedControl != "":
		return Step{ID: assertionID, Kind: "semantic-assert", Target: agent.ExpectedSelectedControl, Arguments: map[string]any{"selected": true}, RequiredCapabilities: []string{strategy.CapSemanticTree}}, true
	default:
		return Step{}, false
	}
}
