package gates

import (
	"fmt"
	"sort"
	"strings"

	"react-component-library/internal/components"
)

// keyedFinding is a finding with its stable key inside the asset, so a gate can
// route it through the debt list.
type keyedFinding struct {
	Finding Finding
	Key     string
}

// waiverVerdict separates the waiver findings that affect the verdict from the
// observations that only inform it.
type waiverVerdict struct {
	Blocking      []keyedFinding
	Informational []Finding
}

// waiverFindings judges every notApplicable waiver. A waiver is a claim that the
// component cannot be in the state, so it must say something true and specific:
//
//   - stale: no prop of the component requires the state;
//   - contradicted: a story names the state, or renders it (its args put a
//     triggering prop into the state);
//   - reachable: a state a declared prop establishes (a boolean flag, an enum
//     option, an array placed in the render, text that reaches a child) cannot be
//     waived; only a state inferred from a name or an inherited attribute can;
//   - vague: the reason names neither the state nor a prop that triggers it;
//   - duplicated: the same reason is given for more than one state.
//
// Every waiver is also reported with its text, so a reviewer sees what was
// claimed without opening the contract.
func waiverFindings(root, storyPath, assetID string, contract *components.StoryContract, requirements []storyRequirement, evidence storyEvidence) waiverVerdict {
	byState := map[string]storyRequirement{}
	for _, requirement := range requirements {
		if requirement.Kind == requireState {
			byState[requirement.State] = requirement
		}
	}
	states := make([]string, 0, len(contract.NotApplicable))
	reasonStates := map[string][]string{}
	for state, reason := range contract.NotApplicable {
		states = append(states, state)
		normalized := strings.ToLower(strings.Join(strings.Fields(reason), " "))
		reasonStates[normalized] = append(reasonStates[normalized], state)
	}
	sort.Strings(states)
	var verdict waiverVerdict
	finding := func(code, message, remediation string) Finding {
		return Finding{Code: code, AssetID: assetID, File: repoRel(root, storyPath), Message: message, Remediation: remediation, DocsRef: "docs/concepts/STORY-CONTRACT.md#coverage"}
	}
	block := func(state string, found Finding) {
		verdict.Blocking = append(verdict.Blocking, keyedFinding{Finding: found, Key: "waiver:" + state + ":" + found.Code})
	}
	for _, state := range states {
		reason := contract.NotApplicable[state]
		verdict.Informational = append(verdict.Informational, finding("catalog.story_waiver", fmt.Sprintf("notApplicable waives %q: %s", state, reason), "A reviewer should confirm the component truly cannot be in this state."))
		requirement, required := byState[state]
		if !required {
			verdict.Informational = append(verdict.Informational, finding("catalog.story_waiver_stale", fmt.Sprintf("notApplicable waives %q, but no prop of the component requires that state", state), "Delete the waiver."))
			continue
		}
		for _, story := range contract.Stories {
			if story.Role != "anatomy" && (storyNamesState(story, state) || requirement.rendersState(story, evidence)) {
				verdict.Informational = append(verdict.Informational, finding("catalog.story_waiver_contradicted", fmt.Sprintf("notApplicable waives %q, but story %q names or renders it", state, story.ID), "Delete the waiver, or delete the story that claims the state."))
				break
			}
		}
		if trigger, confirmed := requirement.confirmedTrigger(); confirmed {
			block(state, finding("catalog.story_waiver_reachable", fmt.Sprintf("notApplicable waives %q, but %s, so the component can be in that state by construction", state, trigger.Reason), "Delete the waiver and add a story whose args put the prop in that state. Only a state inferred from a name or an inherited attribute can be waived."))
		}
		if !requirement.namedBy(reason) {
			block(state, finding("catalog.story_waiver_vague", fmt.Sprintf("the waiver for %q names neither the state nor a prop that triggers it (%s)", state, requirement.triggerText()), "Say why the component cannot be in this state, naming the prop or the state."))
		}
		if sharing := reasonStates[strings.ToLower(strings.Join(strings.Fields(reason), " "))]; len(sharing) > 1 {
			block(state, finding("catalog.story_waiver_duplicated", fmt.Sprintf("the waiver for %q repeats the reason given for %s", state, strings.Join(otherStates(sharing, state), ", ")), "Give each waived state its own reason; one reason cannot explain several states."))
		}
	}
	return verdict
}

// confirmedTrigger returns a trigger the compiler established (not a name or
// inherited-attribute guess), which makes the state reachable and the waiver false.
func (r storyRequirement) confirmedTrigger() (storyTrigger, bool) {
	for _, trigger := range r.Triggers {
		if !trigger.Heuristic {
			return trigger, true
		}
	}
	return storyTrigger{}, false
}

// namedBy reports whether a waiver reason mentions the state or a triggering prop.
func (r storyRequirement) namedBy(reason string) bool {
	reason = strings.ToLower(reason)
	if strings.Contains(reason, strings.ToLower(r.State)) {
		return true
	}
	for _, trigger := range r.Triggers {
		if trigger.Prop != "" && strings.Contains(reason, strings.ToLower(trigger.Prop)) {
			return true
		}
	}
	return false
}

// rendersState reports whether the story's resolved args put a triggering prop
// into the state, which contradicts a waiver that says the state is impossible.
func (r storyRequirement) rendersState(story components.StoryDefinition, evidence storyEvidence) bool {
	render := evidence.renders.Render(story.ID)
	base := evidence.anatomyRender()
	for _, trigger := range r.Triggers {
		if trigger.Option != "" && argEqualsOption(render, trigger.Prop, trigger.Option) {
			return true
		}
		if argReachesState(r.State, trigger, render, base) {
			return true
		}
	}
	return false
}

func otherStates(states []string, state string) []string {
	var others []string
	for _, other := range states {
		if other != state {
			others = append(others, fmt.Sprintf("%q", other))
		}
	}
	sort.Strings(others)
	return others
}
