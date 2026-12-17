package agentaccess

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserinteraction"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

// Use the same grant, lease, observation and action accounting as the caller's
// other tasks. A field name is data and never becomes a selector.
type fieldBroker interface {
	AccessibilityTree(context.Context, string) (*driver.AccessibilityTreeResponse, error)
	Act(context.Context, string, ActRequest) (ActionResult, error)
}

type fieldReceipt struct {
	Operation       string `json:"operation"`
	Success         bool   `json:"success"`
	EvidenceWarning string `json:"evidence_warning,omitempty"`
}

func runFieldTask(ctx context.Context, b fieldBroker, session string, req browserinteraction.Task) (fieldReceipt, error) {
	var receipt fieldReceipt
	operation := strings.TrimSpace(req.Operation)
	origin, err := url.Parse(req.Origin)
	name := strings.Join(strings.Fields(req.Field), " ")
	if err != nil || origin.Hostname() == "" || (origin.Scheme != "https" && origin.Scheme != "http") || origin.User != nil ||
		req.Origin != safeOrigin(req.Origin) || name == "" || len(req.Field) > 256 || strings.Contains(name, "[REDACTED]") ||
		req.Selector != "" || req.Ref != "" || req.TestID != "" || req.URL != "" || req.Key != "" || len(req.Modifiers) != 0 ||
		req.X != 0 || req.Y != 0 || req.DeltaX != 0 || req.DeltaY != 0 || req.WaitUntil != "" || req.SettleMs != 0 ||
		(operation != "focus_field" && operation != "dictate") || (operation == "focus_field" && req.Value != "") ||
		(operation == "dictate" && (strings.TrimSpace(req.Value) == "" || len(req.Value) > 16384 || strings.ContainsRune(req.Value, 0))) {
		return receipt, errors.New("provide field and exact page origin, with text only for dictate")
	}
	snapshot, err := b.AccessibilityTree(ctx, session)
	if err != nil {
		return receipt, err
	}
	// Workspace targets strip private page IDs. Their public handle is
	// bound to the current control epoch by the workspace authority.
	if snapshot == nil || snapshot.Tree == nil || snapshot.Tree.Truncated || snapshot.Tree.URL != req.Origin {
		return receipt, errors.New("a complete accessibility observation at the requested origin is required")
	}
	if strings.HasPrefix(session, workspaceHandlePrefix) {
		if snapshot.SessionID != session {
			return receipt, errors.New("workspace control changed")
		}
	} else if snapshot.PageID == "" {
		return receipt, errors.New("missing page identity")
	}
	var matches []driver.AccessibilityTreeNode
	var visit func(driver.AccessibilityTreeNode)
	visit = func(node driver.AccessibilityTreeNode) {
		if (node.Role == "textbox" || node.Role == "searchbox") && strings.EqualFold(strings.Join(strings.Fields(node.Name), " "), name) {
			matches = append(matches, node)
		}
		for _, child := range node.Children {
			visit(child)
		}
	}
	visit(snapshot.Tree.Root)
	if len(matches) != 1 || !browserinteraction.ValidReference(matches[0].Ref) {
		return receipt, errors.New("expected one addressable text field with that accessible name")
	}
	ref := matches[0].Ref
	action := &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_FOCUS, Params: &basactions.ActionDefinition_Focus{Focus: &basactions.FocusParams{Selector: "@bas-field-focus:" + ref}}}
	if operation == "dictate" {
		clearFirst := false
		action = &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_INPUT, Params: &basactions.ActionDefinition_Input{Input: &basactions.InputParams{Selector: "@bas-field-dictate:" + ref, Value: req.Value, ClearFirst: &clearFirst}}}
	}
	if err := ctx.Err(); err != nil {
		return receipt, err
	}
	result, err := b.Act(ctx, session, ActRequest{Instruction: contracts.CompiledInstruction{NodeID: uuid.NewString(), Action: action}})
	if err != nil {
		return receipt, err
	}
	receipt.Operation = operation
	receipt.Success = result.SessionID == session && result.Outcome.Success
	receipt.EvidenceWarning = strings.Join(nonemptyWarnings(snapshot.EvidenceWarning, result.EvidenceWarning), "; ")
	return receipt, nil
}

func nonemptyWarnings(warnings ...string) []string {
	var result []string
	for _, warning := range warnings {
		if warning != "" {
			result = append(result, warning)
		}
	}
	return result
}
