package control

import (
	"context"
	"fmt"
	"strings"
	"time"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Review an exact, typed proposal. Policy and confirmation can refuse a
// dangerous request even if the transport could not execute it. Neither
// grants a new operation or bypasses validation against this turn's offer.
func (t *agentIteration) review(ctx context.Context) bool {
	kinds := t.offered
	if t.usedDirectRoute {
		kinds = t.stepKinds
	}
	if !t.plan.GoalMet {
		if err := internalflows.AgentPolicyViolation(t.policy, t.plan, t.confirmed); err != nil {
			return t.refuse(err)
		}
	}
	if err := internalflows.ValidateAgentPlan(t.plan, kinds); err != nil {
		return t.reject(err)
	}
	if planHash, hashErr := internalflows.HashAgentPayload(t.plan); hashErr == nil {
		t.run.PlanHashes = append(t.run.PlanHashes, planHash)
	}

	if t.plan.GoalMet {
		t.verifyReportedGoal(ctx)
		return false
	}
	op := strategy.Operation(t.plan.StepKind)
	if op.Route == strategy.RouteSemanticTarget {
		if shouldBlockRepeatedSemanticAction(t.history, t.plan) {
			t.history[len(t.history)-1].RepeatBlocked = true
			t.appendChapter(fmt.Sprintf("planning-%d", t.iteration), "passed", "repeated semantic action skipped because the observed snapshot did not change")

			return false
		}
		if snapshot := t.worldModel.Semantics; snapshot != nil && !snapshot.Truncated {
			if err := validateAgentSemanticTarget(snapshot, t.plan.Action); err != nil {
				return t.reject(err)
			}
			if err := semanticTargetPolicyViolation(t.policy, snapshot, t.plan.Action, t.confirmed); err != nil {
				return t.refuse(err)
			}
		} else if !t.worldModel.FrameAvailable {
			return t.reject(fmt.Errorf("semantic target requires complete semantics or a fresh visual frame"))
		}
	}
	step := agentFlowStep(t.iteration, t.plan)
	if err := validateStepRoute(op, step, t.adapter, t.declaration); err != nil {
		return t.reject(err)
	}
	t.run.PlannedSteps = append(t.run.PlannedSteps, step)
	if t.run.DryRun {
		// Planning again would use the unchanged screen. Keep text and arbitrary values private.
		preview := AgentProposedStep{Kind: t.plan.StepKind}
		if t.plan.StepKind == "semantic-target" || t.plan.StepKind == "key" {
			preview.Target = step.Target
		}
		t.run.ProposedStep = &preview
		t.appendChapter(fmt.Sprintf("iteration-%d", t.iteration), "planned", fmt.Sprintf("proposed=%s; no actuation was sent", t.plan.StepKind))
		t.run.Result.Disposition = "planned"

		return false
	}
	return true
}

func (t *agentIteration) reject(err error) bool {
	t.fail("planning", fmt.Errorf("%w; no actuation executed", err))
	return false
}

func (t *agentIteration) refuse(err error) bool {
	disposition := "failed"
	if strings.Contains(err.Error(), "confirmation required") {
		disposition = "confirmation_required"
	}
	t.appendChapter(fmt.Sprintf("confirmation-%d", t.iteration), disposition, err.Error()+"; no actuation executed")
	t.run.Result.Disposition = disposition
	return false
}

func (t *agentIteration) verifyReportedGoal(ctx context.Context) {
	snapshot := t.worldModel.Semantics
	if !t.hasAssertion() {
		t.appendChapter(fmt.Sprintf("goal-%d", t.iteration), "unverified", "planner reported the goal satisfied, but no independent terminal outcome assertion was supplied")
		t.run.Result.Disposition = "unverified"
		return
	}
	if err := t.verifyOutcome(snapshot); err != nil {
		t.fail("goal", err)
		return
	}
	t.recordVerifiedGoal(ctx, snapshot)
}

func (r *agentExecution) hasAssertion() bool {
	return r.run.ExpectedSelectedControl != "" || r.run.ExpectedVisibleText != "" || r.run.ExpectedForegroundPackage != "" || r.run.ExpectedScreenState != ""
}

func (r *agentExecution) verifyOutcome(snapshot *strategy.SemanticSnapshot) error {
	return verifyAgentGoalOutcome(r.run.Goal, snapshot, r.state, r.run.ExpectedSelectedControl, r.run.ExpectedForegroundPackage, r.run.ExpectedScreenState, r.run.ExpectedVisibleText)
}

func (t *agentIteration) recordVerifiedGoal(ctx context.Context, snapshot *strategy.SemanticSnapshot) {
	t.run.GoalVerified, t.completed = true, true
	if t.run.ExpectedSelectedControl != "" {
		t.terminalObserved = selectedSemanticControlLabel(snapshot)
	}
	message := "action independently satisfied the operator-specified terminal assertion"
	switch {
	case t.run.ExpectedSelectedControl != "":
		message = fmt.Sprintf("operator-specified selected control %q independently observed", t.run.ExpectedSelectedControl)
	case t.run.ExpectedVisibleText != "":
		message = fmt.Sprintf("operator-specified visible text %q independently observed", t.run.ExpectedVisibleText)
	case t.run.ExpectedForegroundPackage != "":
		message = fmt.Sprintf("operator-specified foreground package %q independently observed", t.run.ExpectedForegroundPackage)
	case t.run.ExpectedScreenState != "":
		message = fmt.Sprintf("operator-specified screen state %q independently observed", t.run.ExpectedScreenState)
	}
	if snapshot != nil && !snapshot.Truncated {
		if err := t.service.RememberVerifiedGoal(ctx, t.run.DeviceID, t.goalKey, *snapshot, t.run.Result.RunID, time.Now().UTC()); err == nil {
			t.appendChapter(fmt.Sprintf("navigation-memory-goal-%d", t.iteration), "passed", "associated the independently verified goal with the current screen")
		}
	}
	t.appendChapter(fmt.Sprintf("goal-%d", t.iteration), "passed", message)
}

func verifyAgentForegroundPackage(state strategy.DeviceState, expected string) error {
	if unavailable := strings.TrimSpace(state.Unavailable["foreground_package"]); unavailable != "" {
		return fmt.Errorf("foreground package could not be independently observed: %s", unavailable)
	}
	observed := strings.TrimSpace(state.ForegroundPackage)
	if observed == "" {
		return fmt.Errorf("foreground package could not be independently observed")
	}
	if observed != expected {
		return fmt.Errorf("foreground package %q does not match expected package %q", observed, expected)
	}
	return nil
}

func shouldBlockRepeatedSemanticAction(history []internalflows.AgentHistory, plan internalflows.AgentPlan) bool {
	if len(history) == 0 || plan.StepKind != "semantic-target" {
		return false
	}
	last := history[len(history)-1]
	return last.StepKind == plan.StepKind && last.Target == plan.Action && last.SnapshotChanged != nil && !*last.SnapshotChanged
}

func validateAgentSemanticTarget(snapshot *strategy.SemanticSnapshot, target string) error {
	if snapshot == nil || snapshot.Truncated {
		return fmt.Errorf("complete semantic observation is unavailable")
	}
	matches := 0
	for _, item := range snapshot.Elements {
		if (item.Text == target || item.Description == target || item.ResourceID == target) && item.Enabled && (item.Clickable || item.Focusable) {
			matches++
		}
	}
	if matches != 1 {
		return fmt.Errorf("semantic target must match exactly one enabled actionable control")
	}
	return nil
}

func verifySelectedSemanticControl(snapshot *strategy.SemanticSnapshot, target string) error {
	if snapshot == nil || snapshot.Truncated {
		return fmt.Errorf("selected-control outcome cannot be verified without a complete semantic observation")
	}
	var matched *strategy.SemanticElement
	for i := range snapshot.Elements {
		item := &snapshot.Elements[i]
		if item.Text == target || item.Description == target || item.ResourceID == target {
			if matched != nil {
				return fmt.Errorf("selected-control outcome is ambiguous")
			}
			matched = item
		}
	}
	if matched == nil || matched.Selected == nil || !*matched.Selected {
		return fmt.Errorf("selected-control outcome was not observed")
	}
	return nil
}

func selectedSemanticControlLabel(snapshot *strategy.SemanticSnapshot) string {
	if snapshot == nil || snapshot.Truncated {
		return ""
	}
	labels := map[string]struct{}{}
	for _, item := range snapshot.Elements {
		if item.Selected == nil || !*item.Selected || !item.Enabled || item.Editable || (!item.Clickable && !item.Focusable) || item.TextRedacted {
			continue
		}
		label := strings.TrimSpace(item.Text)
		if label == "" {
			label = strings.TrimSpace(item.Description)
		}
		if label == "" {
			label = strings.TrimSpace(item.ResourceID)
		}
		if label != "" {
			labels[label] = struct{}{}
		}
	}
	if len(labels) != 1 {
		return ""
	}
	for label := range labels {
		return label
	}
	return ""
}

// Check every visible identifier on the selected control: a harmless resource
// ID must not hide an explicitly destructive or sensitive label.
func semanticTargetPolicyViolation(policy internalflows.AgentPolicy, snapshot *strategy.SemanticSnapshot, target string, confirmed bool) error {
	if err := validateAgentSemanticTarget(snapshot, target); err != nil {
		return err
	}
	for _, item := range snapshot.Elements {
		if (item.Text == target || item.Description == target || item.ResourceID == target) && item.Enabled && (item.Clickable || item.Focusable) {
			for _, label := range []string{item.Text, item.Description, item.ResourceID} {
				if err := internalflows.AgentPolicyViolation(policy, internalflows.AgentPlan{StepKind: "semantic-target", Action: label}, confirmed); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func verifyAgentOutcomeAssertions(snapshot *strategy.SemanticSnapshot, state strategy.DeviceState, selected, foreground, screen, visibleText string) error {
	switch {
	case selected != "":
		return verifySelectedSemanticControl(snapshot, selected)
	case visibleText != "":
		return verifyVisibleSemanticText(snapshot, visibleText)
	case foreground != "":
		return verifyAgentForegroundPackage(state, foreground)
	case screen != "":
		if state.ScreenState == "" || state.Unavailable["screen_state"] != "" || state.ScreenState != screen {
			return fmt.Errorf("observed screen state %q does not match required %q", state.ScreenState, screen)
		}
		return nil
	default:
		return fmt.Errorf("no independent terminal assertion is available")
	}
}

func verifyVisibleSemanticText(snapshot *strategy.SemanticSnapshot, expected string) error {
	if snapshot == nil || snapshot.Truncated {
		return fmt.Errorf("visible-text outcome cannot be verified without a complete semantic observation")
	}
	normalize := func(value string) string { return strings.Join(strings.Fields(value), " ") }
	wanted := normalize(expected)
	if wanted == "" {
		return fmt.Errorf("visible-text outcome requires a non-empty expected value")
	}
	matches := 0
	for _, item := range snapshot.Elements {
		if item.TextRedacted {
			continue
		}
		if normalize(item.Text) == wanted {
			matches++
		}
	}
	if matches == 0 {
		return fmt.Errorf("visible-text outcome was not observed")
	}
	if matches > 1 {
		return fmt.Errorf("visible-text outcome is ambiguous")
	}
	return nil
}

func verifyAgentGoalOutcome(goal string, snapshot *strategy.SemanticSnapshot, state strategy.DeviceState, selected, foreground, screen, visibleText string) error {
	if err := verifyAgentOutcomeAssertions(snapshot, state, selected, foreground, screen, visibleText); err != nil {
		return err
	}
	if proof, ok := agentSettingsSurfaceProofForGoal(goal); ok && strings.TrimSpace(foreground) == proof.Package {
		return verifyAgentSettingsSurface(snapshot, state, proof)
	}
	return nil
}

type agentSettingsSurfaceProof struct {
	Name    string
	Labels  []string
	Package string
}

func agentSettingsSurfaceProofForGoal(goal string) (agentSettingsSurfaceProof, bool) {
	switch strings.ToLower(strings.TrimSpace(goal)) {
	case "open_wifi_settings":
		return agentSettingsSurfaceProof{
			Name: "Wi-Fi settings", Package: "com.android.settings",
			Labels: []string{"wi-fi", "wifi", "wi-fi settings", "wifi settings"},
		}, true
	case "open_display_settings":
		return agentSettingsSurfaceProof{
			Name: "Display settings", Package: "com.android.settings",
			Labels: []string{"display", "display settings"},
		}, true
	case "open_accessibility", "open_accessibility_settings":
		return agentSettingsSurfaceProof{
			Name: "Accessibility settings", Package: "com.android.settings",
			Labels: []string{"accessibility", "accessibility settings"},
		}, true
	case "open_sound_settings":
		return agentSettingsSurfaceProof{
			Name: "Sound settings", Package: "com.android.settings",
			Labels: []string{"sound", "sound settings"},
		}, true
	case "open_battery_settings":
		return agentSettingsSurfaceProof{
			Name: "Battery settings", Package: "com.android.settings",
			Labels: []string{"battery saver", "battery settings", "battery"},
		}, true
	case "open_storage_settings":
		return agentSettingsSurfaceProof{
			Name: "Storage settings", Package: "com.android.settings",
			Labels: []string{"storage", "storage settings", "device storage", "internal storage"},
		}, true
	case "open_app_settings":
		return agentSettingsSurfaceProof{
			Name: "App info settings", Package: "com.android.settings",
			Labels: []string{"app info", "apps", "apps & notifications", "applications", "app settings"},
		}, true
	case "open_security_settings":
		return agentSettingsSurfaceProof{
			Name: "Security settings", Package: "com.android.settings",
			Labels: []string{"security", "security settings"},
		}, true
	case "open_location_settings":
		return agentSettingsSurfaceProof{
			Name: "Location settings", Package: "com.android.settings",
			Labels: []string{"location", "location settings"},
		}, true
	case "open_about_settings":
		return agentSettingsSurfaceProof{
			Name: "About phone settings", Package: "com.android.settings",
			Labels: []string{"about phone", "about device", "about settings"},
		}, true
	default:
		return agentSettingsSurfaceProof{}, false
	}
}

// verifyAgentSettingsSurface requires independent evidence that the intended
// Settings page—not just the Settings app or a same-named menu row—is visible.
// When bounds are present, the page title must sit in the top action-bar region;
// a menu item below it (for example "Display" on the Settings root) cannot
// satisfy the claim.
func verifyAgentSettingsSurface(snapshot *strategy.SemanticSnapshot, state strategy.DeviceState, proof agentSettingsSurfaceProof) error {
	if err := verifyAgentForegroundPackage(state, proof.Package); err != nil {
		return err
	}
	if snapshot == nil {
		return fmt.Errorf("%s semantics were not independently observed: observation returned no snapshot", proof.Name)
	}
	if len(snapshot.Elements) == 0 {
		return fmt.Errorf("%s semantics were not independently observed: snapshot had no elements", proof.Name)
	}
	// A long unrelated label or later list row can set snapshot.Truncated while
	// the early action-bar title evidence remains complete. Require the title
	// in the top region below; do not reject the whole page for unrelated
	// clipping. A missing title on a truncated snapshot still fails closed.
	screenHeight := state.DisplayHeight
	if screenHeight <= 0 {
		for _, element := range snapshot.Elements {
			if element.Bounds[3] > screenHeight && element.Bounds[3] > element.Bounds[1] {
				screenHeight = element.Bounds[3]
			}
		}
	}
	for _, element := range snapshot.Elements {
		if element.TextRedacted {
			continue
		}
		label := normalizeAgentSettingsLabel(element.Text)
		if label == "" {
			label = normalizeAgentSettingsLabel(element.Description)
		}
		matched := false
		for _, want := range proof.Labels {
			if label == want {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		if element.Bounds[3] > element.Bounds[1] && screenHeight > 0 && element.Bounds[1] > screenHeight/5 {
			continue
		}
		return nil
	}
	if snapshot.Truncated {
		return fmt.Errorf("the foreground app is Settings, but its %s page was not independently identified in a truncated snapshot", proof.Name)
	}
	return fmt.Errorf("the foreground app is Settings, but its %s page was not independently identified", proof.Name)
}

func normalizeAgentSettingsLabel(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.NewReplacer(
		"\u2010", "-", "\u2011", "-", "\u2012", "-", "\u2013", "-",
		"\u2014", "-", "\u2212", "-", "\u00a0", " ", "\u202f", " ",
	).Replace(value)
	return strings.Join(strings.Fields(value), " ")
}

func verifyAgentWiFiSettingsSurface(snapshot *strategy.SemanticSnapshot, state strategy.DeviceState) error {
	proof, _ := agentSettingsSurfaceProofForGoal("open_wifi_settings")
	return verifyAgentSettingsSurface(snapshot, state, proof)
}
