package agentaccess

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/api-core/browserinteraction"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

// The personal browser sends control labels only. No field values, DOM paths,
// browser node IDs, private tab identifiers or target URLs enter the tree.
type tabControls struct {
	Viewport  driver.AccessibilityTreeViewport `json:"viewport"`
	Truncated bool                             `json:"truncated"`
	Nodes     []struct {
		Ref      string `json:"ref,omitempty"`
		Name     string `json:"name,omitempty"`
		Role     string `json:"role"`
		Disabled bool   `json:"disabled,omitempty"`
	} `json:"nodes"`
}

func tabSupportsControls(tab AttachedTab) bool {
	t, ok := tab.(*webSocketTab)
	if !ok || t == nil || !t.semanticControls || t.Revoked() {
		return false
	}
	select {
	case <-t.Done():
		return false
	default:
		return true
	}
}

func (t *webSocketTab) hasReference(ref string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.refs[ref]
	return ok && t.semanticControls && time.Now().Before(t.refsExpire)
}

func (t *webSocketTab) clearReferences() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.refs = nil
	t.refsExpire = time.Time{}
}

func (b *Broker) observeSelectedControls(ctx context.Context, e *entry) (*driver.AccessibilityTreeResponse, error) {
	if e.backend != string(sessionpermission.BackendUserAttached) || !tabSupportsControls(e.attachedTab) {
		return nil, errors.New("connect the current Device Control extension to inspect this tab")
	}
	caller, err := b.caller.BrowserCallerID(ctx)
	if err != nil || caller == "" || caller != e.callerID {
		return nil, ErrSessionNotOwned
	}
	tab := e.attachedTab.(*webSocketTab)
	current, err := tab.CurrentURL(ctx)
	if err != nil {
		return nil, err
	}
	if !e.profile.AllowsURL(current) {
		return nil, sessionpermission.ErrDenied
	}
	if err := b.authorize(ctx, e, sessionpermission.ActionRequest{Kind: "observe", CurrentURL: current, TargetURL: current}); err != nil {
		return nil, err
	}
	if err := ensureAttachedTabActive(e); err != nil {
		return nil, err
	}
	tab.clearReferences()
	started := time.Now()
	msg, err := tab.request(ctx, map[string]any{"type": "accessibility_tree"}, "accessibility_tree")
	if err != nil {
		return nil, err
	}
	if msg.URL != current || !e.profile.AllowsURL(msg.URL) || msg.Controls == nil {
		return nil, sessionpermission.ErrDenied
	}
	tree, refs, err := msg.Controls.checkedTree(current)
	if err != nil {
		return nil, err
	}
	if err := b.verifySelectedTabObservationResult(ctx, e, current); err != nil {
		return nil, err
	}
	if err := ensureAttachedTabActive(e); err != nil {
		return nil, err
	}
	if ctx.Err() != nil || !tabSupportsControls(tab) {
		return nil, sessionpermission.ErrDenied
	}
	tab.mu.Lock()
	tab.refs, tab.refsExpire = refs, started.Add(time.Minute)
	tab.mu.Unlock()
	e.tabURL = current
	return &driver.AccessibilityTreeResponse{SessionID: e.sessionID, Tree: tree}, nil
}

func (c *tabControls) checkedTree(current string) (*driver.AccessibilityTree, map[string]struct{}, error) {
	v := c.Viewport
	if c.Nodes == nil || len(c.Nodes) > 160 || v.Width < 1 || v.Width > 32768 || v.Height < 1 || v.Height > 32768 || v.DeviceScaleFactor < 1 || v.DeviceScaleFactor > 16 {
		return nil, nil, sessionpermission.ErrDenied
	}
	root := driver.AccessibilityTreeNode{Role: "RootWebArea", Children: make([]driver.AccessibilityTreeNode, 0, len(c.Nodes))}
	refs := make(map[string]struct{}, len(c.Nodes))
	for _, node := range c.Nodes {
		switch node.Role {
		case "button", "link", "textbox", "searchbox":
		default:
			return nil, nil, sessionpermission.ErrDenied
		}
		if utf8.RuneCountInString(node.Name) > 128 || strings.IndexFunc(node.Name, unicode.IsControl) != -1 {
			return nil, nil, sessionpermission.ErrDenied
		}
		item := driver.AccessibilityTreeNode{Ref: node.Ref, Role: node.Role, Name: node.Name, Children: []driver.AccessibilityTreeNode{}}
		if node.Disabled {
			if node.Ref != "" || node.Role != "button" || strings.TrimSpace(node.Name) == "" {
				return nil, nil, sessionpermission.ErrDenied
			}
			item.States = []string{"disabled"}
		} else if node.Ref != "" {
			if _, duplicate := refs[node.Ref]; duplicate || !browserinteraction.ValidReference(node.Ref) {
				return nil, nil, sessionpermission.ErrDenied
			}
			refs[node.Ref] = struct{}{}
		}
		root.Children = append(root.Children, item)
	}
	return &driver.AccessibilityTree{
		Contract: "bas-accessibility-tree-observation/v1", URL: safeOrigin(current), Viewport: v,
		Root: root, CapturedAt: time.Now().UTC().Format(time.RFC3339Nano),
		NodeCount: len(c.Nodes) + 1, Truncated: c.Truncated,
	}, refs, nil
}
