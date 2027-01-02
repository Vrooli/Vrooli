package workflows

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	workflowv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

// ObserverAssessment is static evidence from one catalog scan. It grants no
// execution authority and says nothing about live readiness.
type ObserverAssessment struct {
	Eligible    bool
	UnsafeNodes []string
}

// Only action variants with a matching parameter oneof are observers.
func observerParameter(kind string, performance bool) string {
	if performance && kind == "ACTION_TYPE_SCROLL" {
		return "scroll"
	}
	switch kind {
	case "ACTION_TYPE_NAVIGATE", "ACTION_TYPE_SCREENSHOT", "ACTION_TYPE_ASSERT", "ACTION_TYPE_EXTRACT", "ACTION_TYPE_WAIT":
		return strings.ToLower(strings.TrimPrefix(kind, "ACTION_TYPE_"))
	}
	return ""
}

// inspectActions retains node-specific diagnostics even for invalid documents.
// Eligibility still requires a complete, strict decode and typed inspection.
func (a *WorkflowAsset) inspectActions(definition map[string]any) {
	nodes, _ := definition["nodes"].([]any)
	performance := a.Type == AssetTypeFlow && getString(definition, "metadata", "labels", "intent") == "performance"
	for _, raw := range nodes {
		node, _ := raw.(map[string]any)
		action, _ := node["action"].(map[string]any)
		kind, _ := action["type"].(string)
		name := observerParameter(kind, performance)
		if _, ok := action[name].(map[string]any); ok && name != "" {
			continue
		}
		a.unsafeNodes = append(a.unsafeNodes, fmt.Sprintf("%s (%s)", firstNonEmpty(getString(node, "id"), "<unnamed>"), kind))
	}
}

func needsApproval(labels map[string]string, safety SafetyProfile) bool {
	return strings.TrimSpace(labels["seed"]) != "" || safety.Mutating || safety.RequiresConfirmation || safety.RequiresIsolation
}

// CheckObserverDefinition checks a native project workflow before unattended
// dispatch. Native projects may omit mode. Authored catalogs separately require
// an explicit observer declaration and verify all source dependencies.
func CheckObserverDefinition(def *workflowv1.WorkflowDefinitionV2) error {
	return checkObserver(def, false)
}

func checkObserver(def *workflowv1.WorkflowDefinitionV2, performance bool) error {
	if len(def.GetNodes()) == 0 {
		return errors.New("an observer must contain at least one action")
	}
	if err := CheckGraph(def); err != nil {
		return err
	}
	metadata := def.GetMetadata()
	switch metadata.GetExecutionMode() {
	case workflowv1.ExecutionMode_EXECUTION_MODE_OBSERVER, workflowv1.ExecutionMode_EXECUTION_MODE_UNSPECIFIED:
	default:
		return errors.New("execution mode requires supervised execution")
	}
	labels := metadata.GetLabels()
	if needsApproval(labels, safetyProfile(labels["execution_mode"], labels["reset"], labels)) {
		return errors.New("workflow requires seed, mutation, confirmation or isolation handling")
	}
	profile := def.GetSettings().GetBrowserProfile()
	if profile.GetProxy() != nil || len(profile.GetExtraHeaders()) != 0 || def.GetSettings().GetFakeMedia() != nil {
		return errors.New("observer cannot supply a proxy, custom headers or media")
	}
	for _, node := range def.GetNodes() {
		action := node.GetAction()
		name := observerParameter(action.GetType().String(), performance)
		if name == "" || action == nil {
			return fmt.Errorf("node %q is not a read-only action", node.GetId())
		}
		message := action.ProtoReflect()
		params := message.WhichOneof(message.Descriptor().Oneofs().ByName("params"))
		if params == nil || string(params.Name()) != name || !message.Get(params).Message().IsValid() {
			return fmt.Errorf("node %q has mismatched read-only action parameters", node.GetId())
		}
		if nav := action.GetNavigate(); nav != nil {
			raw := strings.TrimSpace(nav.GetUrl())
			if strings.Contains(raw, ":") {
				parsed, err := url.Parse(raw)
				if err != nil || parsed.User != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
					return fmt.Errorf("node %q has a non-web navigation target", node.GetId())
				}
			}
		}
	}
	return nil
}

// CheckPerformanceInteraction admits the actions that can run in an isolated
// capture browser without a target mutation lease. Capture starts on the
// selected UI. A route change can address only that same scenario.
func CheckPerformanceInteraction(def *workflowv1.WorkflowDefinitionV2, scenario string) error {
	if err := checkObserver(def, true); err != nil {
		return err
	}
	if intent := def.GetMetadata().GetLabels()["intent"]; intent != "" && intent != "performance" {
		return errors.New("capture requires a performance interaction")
	}
	if err := CheckLocalNavigation(def, scenario); err != nil {
		return err
	}
	for _, node := range def.GetNodes() {
		action := node.GetAction()
		switch {
		case action.GetWait() != nil, action.GetScroll() != nil:
			if scenario == "" && (strings.Contains(action.GetWait().GetSelector(), "@selector/") || strings.Contains(action.GetScroll().GetSelector(), "@selector/")) {
				return fmt.Errorf("node %q requires a scenario target for selector resolution", node.GetId())
			}
		case action.GetNavigate() != nil:
			continue
		case action.GetAssert() != nil:
			return errors.New("contains an ASSERT node. Move functional assertions to bas/cases/ before recording a performance trace")
		default:
			return fmt.Errorf("node %q is not a performance interaction", node.GetId())
		}
	}
	return nil
}

// CheckLocalNavigation restricts navigations to the selected scenario and
// rejects absolute or cross-origin route overrides. Callers separately
// validate the action set, credentials, graph and intended destination.
func CheckLocalNavigation(def *workflowv1.WorkflowDefinitionV2, scenario string) error {
	for _, node := range def.GetNodes() {
		action := node.GetAction()
		if action.GetNavigate() != nil {
			nav := action.GetNavigate()
			if scenario == "" || nav.GetUrl() != "" || (nav.GetScenario() != "@scenario/self" && nav.GetScenario() != scenario) {
				return fmt.Errorf("node %q must navigate within the selected scenario", node.GetId())
			}
			if route := nav.GetScenarioPath(); route != "" {
				u, err := url.ParseRequestURI(route)
				if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "\\") {
					return fmt.Errorf("node %q must use a scenario-relative route", node.GetId())
				}
			}

		}
	}
	return nil
}

// ObserverAssessments follows dependencies even after a violation so validation
// can identify both the call site and the offending descendant.
func (c *ScenarioWorkflowCatalog) ObserverAssessments() map[string]ObserverAssessment {
	byPath := make(map[string]*WorkflowAsset, len(c.Assets))
	for i := range c.Assets {
		a := &c.Assets[i]
		byPath[a.Path] = a
	}
	result := map[string]ObserverAssessment{}
	for i := range c.Assets {
		a := &c.Assets[i]
		if a.ExecutionMode != "observer" {
			continue
		}
		assessment := ObserverAssessment{Eligible: true}
		seen := map[string]bool{}
		var visit func(*WorkflowAsset)
		visit = func(current *WorkflowAsset) {
			if current == nil {
				assessment.Eligible = false
				return
			}
			if done, ok := seen[current.Path]; ok {
				if !done {
					assessment.Eligible = false
				}
				return
			}
			seen[current.Path] = false
			if !current.checkedObserver || needsApproval(current.Labels, current.Safety) || len(current.unsafeNodes) > 0 {
				assessment.Eligible = false
			}
			assessment.UnsafeNodes = append(assessment.UnsafeNodes, current.unsafeNodes...)
			for _, dep := range current.Dependencies {
				visit(byPath["bas/"+strings.TrimPrefix(filepath.ToSlash(dep.ToPath), "bas/")])
			}
			seen[current.Path] = true
		}
		visit(a)
		sort.Strings(assessment.UnsafeNodes)
		result[a.Path] = assessment
	}
	return result
}

// BindInstanceNavigation pins scenario-local routes on a request-local graph.
// A capture or validation run on a variant must never visit the live owner.
// Source bytes, cross-scenario routes and explicit URLs are left intact.
func BindInstanceNavigation(definition *workflowv1.WorkflowDefinitionV2, runtimeScenario string) {
	_, scenario, variant, err := cliutil.SplitAddress(runtimeScenario)
	if err != nil || variant == "" {
		return
	}
	for _, node := range definition.GetNodes() {
		navigate := node.GetAction().GetNavigate()
		name := navigate.GetScenario()
		if strings.TrimSpace(navigate.GetUrl()) == "" && (name == scenario || name == "@scenario/self") {
			target := strings.TrimSpace(runtimeScenario)
			navigate.Scenario = &target
		}
	}
}
