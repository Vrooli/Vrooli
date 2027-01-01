package prose

import "strings"

func buildNovelStagePlan(r *Run, w wordRange, contract novelContract) novelStagePlan {
	actions, constraints, outcome := novelStageDirectives(r, contract)
	// Terminal directives ("End at ...") and the required outcome belong to the
	// final beat. Keeping them out of the earlier pool prevents a penultimate
	// beat from resolving the scene before the closing lead-in has been written.
	bodyActions, terminalActions := novelPlanActionPools(actions, outcome)
	n := novelStageBeatCount(w)
	// Split long non-terminal directive sentences on semicolons when there are
	// fewer directives than beats, so every beat can carry concrete ordered
	// action. Terminal directives and the outcome are never split.
	bodyActions = novelSplitStageActions(bodyActions, terminalActions, n)
	actions = append(append([]string{}, bodyActions...), terminalActions...)
	if len(actions) == 0 {
		actions = []string{"Continue the scene from the supplied brief with concrete action and dialogue."}
	}
	beats := make([]novelStageBeat, n)
	starts, ends := novelBeatSpans(n, len(bodyActions), len(actions))
	for i := 0; i < n; i++ {
		action := novelBeatPlanAction(i, n, bodyActions, terminalActions, actions, starts, ends)
		later := novelBeatPlanLater(i, n, bodyActions, terminalActions, starts, ends)
		beats[i] = novelStageBeat{
			index:   i,
			action:  action,
			later:   later,
			final:   i == n-1,
			anchors: novelStageAnchorsIn(action, contract.anchors),
			details: novelStageDetailsIn(action),
		}
	}
	openings := novelOpeningMemoryFromPrompt(r.Request.Message)
	if len(openings) == 0 {
		openings = novelOpeningMemoryFromPrompt(r.Request.Context)
	}
	plan := novelStagePlan{actions: actions, constraints: constraints, outcome: outcome, closing: contract.ending, previousEnding: novelPreviousEndingFromPrompt(r.Request.Message), openings: openings, beats: beats}
	if len(beats) > 0 {
		plan.openingClock, plan.openingPeriod = novelOpeningClock(beats[0].action)
	}
	return plan
}

func novelPlanActionPools(actions []string, outcome string) (body, terminal []string) {
	for _, action := range actions {
		if isNovelTerminalDirective(action) {
			terminal = append(terminal, action)
		} else {
			body = append(body, action)
		}
	}
	if outcome != "" {
		terminal = append(terminal, outcome)
	}
	if len(terminal) == 0 && len(body) > 0 {
		terminal = append(terminal, body[len(body)-1])
		body = body[:len(body)-1]
	}
	if len(body) == 0 && len(terminal) == 0 {
		body = []string{"Continue the scene from the supplied brief with concrete action and dialogue."}
	}
	return body, terminal
}

func novelSplitStageActions(body, terminal []string, n int) []string {
	if len(body)+len(terminal) >= n {
		return body
	}
	var split []string
	for _, action := range body {
		for _, part := range strings.Split(action, ";") {
			if part = strings.TrimSpace(part); part != "" {
				split = append(split, part)
			}
		}
	}
	if len(split) > len(body) {
		return split
	}
	return body
}

func novelBeatSpans(n, earlierCount, totalActions int) (starts, ends []int) {
	starts = make([]int, n)
	ends = make([]int, n)
	cursor := 0
	for i := 0; i < n-1; i++ {
		base := earlierCount / max(1, n-1)
		rem := earlierCount % max(1, n-1)
		size := base
		if i < rem {
			size++
		}
		starts[i] = cursor
		cursor += size
		ends[i] = cursor
	}
	starts[n-1] = earlierCount
	ends[n-1] = totalActions
	return starts, ends
}

func novelBeatPlanAction(i, n int, bodyActions, terminalActions, actions []string, starts, ends []int) string {
	var parts []string
	final := i == n-1
	if final {
		parts = actions[starts[i]:ends[i]]
	} else {
		parts = bodyActions[starts[i]:ends[i]]
	}
	action := strings.Join(parts, " ")
	if action == "" {
		if final {
			if len(terminalActions) > 0 {
				action = strings.Join(terminalActions, " ")
			} else {
				action = actions[len(actions)-1]
			}
		} else {
			action = "Continue directly from the previous beat and develop the immediately preceding moment with concrete behavior, sensory detail and dialogue. Do not begin a later reserved action yet."
		}
	}
	return action
}

func novelBeatPlanLater(i, n int, bodyActions, terminalActions []string, starts, ends []int) string {
	var laterParts []string
	for j := i + 1; j < n; j++ {
		if j == n-1 {
			laterParts = append(laterParts, terminalActions...)
			continue
		}
		if starts[j] < ends[j] && starts[j] < len(bodyActions) {
			laterParts = append(laterParts, strings.Join(bodyActions[starts[j]:ends[j]], " "))
		}
	}
	return strings.Join(laterParts, " ")
}
