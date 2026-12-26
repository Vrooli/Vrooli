package control

import (
	"fmt"
	"strconv"
	"strings"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// directAgentGoalPlan handles an explicitly named, exact package launch with
// no inference. Other natural-language goals remain on the decision path.
func directAgentGoalPlan(goal string, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	return directAgentGoalPlanForAssertion(goal, "", allowed)
}

func directAgentGoalPlanForAssertion(goal, expectedForeground string, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	lowerGoal := strings.ToLower(strings.TrimSpace(goal))
	if lowerGoal == "return_home" && allowed["key"] {
		return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, true
	}
	if lowerGoal == "open_camera" && allowed["launch"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "launch", Action: strings.TrimSpace(expectedForeground)}, true
	}
	if lowerGoal == "open_wifi_settings" && allowed["settings-open"] && strings.TrimSpace(expectedForeground) == "com.android.settings" {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "wifi"}, true
	}
	if lowerGoal == "open_network_settings" && allowed["settings-open"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "network"}, true
	}
	if lowerGoal == "open_display_settings" && allowed["settings-open"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "display"}, true
	}
	if (lowerGoal == "open_accessibility" || lowerGoal == "open_accessibility_settings") && allowed["settings-open"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
		return internalflows.AgentPlan{StepKind: "settings-open", Action: "accessibility"}, true
	}
	for goal, action := range map[string]string{
		"open_sound_settings":    "sound",
		"open_battery_settings":  "battery",
		"open_storage_settings":  "storage",
		"open_app_settings":      "apps",
		"open_security_settings": "security",
		"open_location_settings": "location",
		"open_about_settings":    "about",
	} {
		if lowerGoal == goal && allowed["settings-open"] && androidPackageName.MatchString(strings.TrimSpace(expectedForeground)) {
			return internalflows.AgentPlan{StepKind: "settings-open", Action: action}, true
		}
	}
	if !allowed["launch"] {
		return internalflows.AgentPlan{}, false
	}
	value := strings.TrimSpace(goal)
	lower := strings.ToLower(value)
	var packageName string
	matched := false
	for _, prefix := range []string{"open package:", "launch package:", "start package:"} {
		if strings.HasPrefix(lower, prefix) {
			matched = true
			packageName = strings.TrimSpace(value[len(prefix):])
			break
		}
	}
	if !matched {
		return internalflows.AgentPlan{}, false
	}
	// Keep malformed explicit routes on the typed route so validation fails
	// closed instead of asking a model to reinterpret them.
	return internalflows.AgentPlan{StepKind: "launch", Action: packageName}, true
}

func directAgentHomeBeforeSemanticTarget(world internalflows.AgentWorld, expectedForeground string, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	if !allowed["key"] || strings.TrimSpace(expectedForeground) == "" {
		return internalflows.AgentPlan{}, false
	}
	goal := normalizeAgentMatchText(world.Goal)
	if !strings.Contains(goal, "home screen") {
		return internalflows.AgentPlan{}, false
	}
	if agentHasCompletedHome(world.History) {
		return internalflows.AgentPlan{}, false
	}
	return internalflows.AgentPlan{StepKind: "key", Value: "KEYCODE_HOME"}, true
}

func agentHasCompletedHome(history []internalflows.AgentHistory) bool {
	for _, entry := range history {
		if entry.StepKind == "key" && entry.Target == "KEYCODE_HOME" && entry.Outcome == "completed" {
			return true
		}
	}
	return false
}

func isDirectHomeIntermediateStep(plan internalflows.AgentPlan, goal, expectedForeground string, hasTypedAssertion bool) bool {
	return hasTypedAssertion && strings.TrimSpace(expectedForeground) != "" && plan.StepKind == "key" && fmt.Sprint(plan.Value) == "KEYCODE_HOME" && strings.Contains(normalizeAgentMatchText(goal), "home screen")
}

func exactVisibleLabel(snapshot strategy.SemanticSnapshot, target string) (string, bool) {
	if snapshot.Truncated || strings.TrimSpace(target) == "" {
		return "", false
	}
	match := ""
	for _, e := range snapshot.Elements {
		if !strings.EqualFold(strings.TrimSpace(e.Text), target) && !strings.EqualFold(strings.TrimSpace(e.Description), target) {
			continue
		}
		if match != "" || !e.Enabled || (!e.Clickable && !e.Focusable) || e.Editable || e.Checked != nil || e.TextRedacted {
			return "", false
		}
		match = strings.TrimSpace(e.Text)
		if !strings.EqualFold(match, target) {
			match = strings.TrimSpace(e.Description)
		}
	}
	return match, match != ""
}

func directAgentSemanticLabelPlan(goal string, snapshot strategy.SemanticSnapshot, allowed map[string]bool) (internalflows.AgentPlan, bool) {
	if !allowed["semantic-target"] || snapshot.Truncated {
		return internalflows.AgentPlan{}, false
	}
	goalText := normalizeAgentMatchText(goal)
	if !directAgentSemanticGoalSafe(goalText) {
		return internalflows.AgentPlan{}, false
	}
	words := strings.Fields(goalText)
	if len(words) < 2 {
		return internalflows.AgentPlan{}, false
	}
	navigationIntent := false
	for _, verb := range []string{"open", "launch", "choose", "select", "tap", "click", "navigate"} {
		if containsAgentMatchPhrase(goalText, verb) {
			navigationIntent = true
			break
		}
	}
	if !navigationIntent {
		return internalflows.AgentPlan{}, false
	}
	matchText := normalizeAgentMatchText(directAgentSemanticTargetClause(goal))
	matches := map[string]int{}
	for _, element := range snapshot.Elements {
		if !element.Enabled || (!element.Clickable && !element.Focusable) || element.Editable || element.Checked != nil || element.TextRedacted {
			continue
		}
		label := strings.TrimSpace(element.Text)
		if label == "" {
			label = strings.TrimSpace(element.Description)
		}
		if label == "" {
			label = strings.TrimSpace(element.ResourceID)
		}
		labelText := normalizeAgentMatchText(label)
		if labelText == "" || len(strings.Fields(labelText)) > 5 {
			continue
		}
		if containsAgentMatchPhrase(matchText, labelText) {
			matches[label]++
		}
	}
	if len(matches) != 1 {
		return internalflows.AgentPlan{}, false
	}
	for label, occurrences := range matches {
		if occurrences == 1 {
			return internalflows.AgentPlan{StepKind: "semantic-target", Action: label}, true
		}
	}
	return internalflows.AgentPlan{}, false
}

// directAgentSemanticTargetClause excludes a named source app from a
// navigation request. Source and target controls can both be visible on a
// launcher; use the explicit target clause for either ordering.
func directAgentSemanticTargetClause(goal string) string {
	text := normalizeAgentMatchText(goal)
	from := strings.LastIndex(text, " from ")
	if from < 0 {
		return text
	}
	prefix := strings.TrimSpace(text[:from])
	remainder := text[from+len(" from "):]
	to := strings.Index(remainder, " to ")
	if to >= 0 {
		if prefix != "navigate" {
			// Two possible destinations are present in this compound wording.
			// Preserve the whole goal so the unique-label matcher fails closed.
			return text
		}
		target := remainder[to+len(" to "):]
		for _, boundary := range []string{" with ", " using ", " via ", " through ", " then "} {
			if end := strings.Index(target, boundary); end >= 0 {
				target = target[:end]
			}
		}
		return strings.TrimSpace(target)
	}
	// Also accept target-first requests such as "Open Gmail from Camera".
	// Keep this grammar deliberately narrow: a recognized safe navigation verb
	// must introduce the target clause before the source marker.
	for _, verb := range []string{"open", "launch", "choose", "select", "tap", "click", "navigate"} {
		if strings.HasPrefix(prefix, verb+" ") {
			candidate := strings.TrimSpace(strings.TrimPrefix(prefix, verb+" "))
			candidate = strings.TrimPrefix(candidate, "the ")
			if candidate != "" {
				return candidate
			}
		}
	}
	return text
}

func directAgentSemanticLabelIntent(goal string, allowed map[string]bool) bool {
	if !allowed["semantic-target"] {
		return false
	}
	text := normalizeAgentMatchText(goal)
	if strings.Contains(text, "package:") || text == "open wifi settings" || text == "open wi-fi settings" || !directAgentSemanticGoalSafe(text) {
		return false
	}
	for _, prefix := range []string{"open ", "launch ", "choose ", "select ", "tap ", "click ", "navigate "} {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return strings.Contains(text, " choose ") || strings.Contains(text, " select ") || strings.Contains(text, " navigate ")
}

func directAgentSemanticGoalSafe(goal string) bool {
	for _, restricted := range []string{"accessibility", "accept", "allow", "agree", "consent", "permission", "pair", "install", "uninstall", "grant", "enable", "disable", "turn off", "turn on", "revoke", "delete", "remove", "purchase", "buy", "send", "share", "factory reset"} {
		if containsAgentMatchPhrase(goal, restricted) {
			return false
		}
	}
	return true
}

func normalizeAgentMatchText(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(value)), " ")
}

func containsAgentMatchPhrase(text, phrase string) bool {
	return strings.Contains(" "+text+" ", " "+phrase+" ")
}

func chooseAgentStep(goal string, allowed map[string]bool) (kind, action string, value any) {
	lower := normalizeAgentMatchText(goal)
	if containsAgentMatchPhrase(lower, "pause") && allowed["media-pause"] {
		return "media-pause", "pause", nil
	}
	if containsAgentMatchPhrase(lower, "play") && allowed["media-play"] {
		return "media-play", "play", nil
	}
	if containsAgentMatchPhrase(lower, "next") && allowed["media-next"] {
		return "media-next", "next", nil
	}
	if containsAgentMatchPhrase(lower, "previous") && allowed["media-previous"] {
		return "media-previous", "previous", nil
	}
	if containsAgentMatchPhrase(lower, "volume") && allowed["media-volume"] {
		for _, direction := range []string{"up", "down", "mute"} {
			if containsAgentMatchPhrase(lower, direction) {
				return "media-volume", "volume", direction
			}
		}
		return "media-volume", "volume", valueFromGoal(lower)
	}
	if containsAgentMatchPhrase(lower, "down") && allowed["key"] {
		return "key", "", "DPAD_DOWN"
	}
	if allowed["observe"] {
		return "observe", "", nil
	}
	return "", "", nil
}

// declaredAgentStepPlan resolves the media or key route the bounded agent and the
// plan endpoint both use when no typed direct route applies. It is the single
// source of that decision, so the plan can never promise a route the agent would
// not take (or vice versa). The observe catch-all is not a route for a goal, and
// a media step is checked against the exact command the transport advertises, so
// neither side claims a route the transport cannot dispatch.
func declaredAgentStepPlan(goal string, allowed map[string]bool, declaration strategy.Declaration) (internalflows.AgentPlan, bool) {
	kind, action, value := chooseAgentStep(goal, allowed)
	if kind == "" || kind == "observe" {
		return internalflows.AgentPlan{}, false
	}
	if strategy.Operation(kind).Route == strategy.RouteMedia {
		if _, err := declaration.MediaCommandFor(kind, value); err != nil {
			return internalflows.AgentPlan{}, false
		}
	}
	return internalflows.AgentPlan{StepKind: kind, Action: action, Value: value}, true
}

func valueFromGoal(goal string) any {
	for _, token := range strings.Fields(goal) {
		value, err := strconv.ParseFloat(strings.Trim(token, ",;:."), 64)
		if err == nil && value >= 0 && value <= 1 {
			return value
		}
	}
	return nil
}
