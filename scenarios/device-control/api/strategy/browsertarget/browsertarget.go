// Package browsertarget adapts one managed browser target to the shared
// Device Control strategy contract. The browser target service remains the
// owner of authority, frames, input and lifecycle; this adapter only maps the
// typed strategy operations (observe, state, tap/key/text) to that service.
package browsertarget

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	// ID is the strategy identity used by synthetic browser target device
	// records and their per-device strategy override.
	ID = "browser-target"
	// DevicePrefix names a browser target when it is addressed as a Device
	// Control device for an agent session or live graph.
	DevicePrefix = "browser:"
)

type controlLeaseKey struct{}

// TargetService is the narrow managed-browser target contract this adapter
// consumes. *browsertargets.Service satisfies it in production.
type TargetService interface {
	Get(owner string, id uuid.UUID) (browsertargets.Target, error)
	Open(ctx context.Context, owner string, id uuid.UUID) (browsertargets.Target, error)
	Frame(ctx context.Context, owner string, id uuid.UUID) (*driver.GetFrameResponse, error)
	AccessibilityTree(ctx context.Context, owner string, id uuid.UUID) (*driver.AccessibilityTreeResponse, error)
	Claim(ctx context.Context, owner string, id uuid.UUID, token string) (browsertargets.Target, error)
	Release(ctx context.Context, owner string, id uuid.UUID, token string) error
	Input(ctx context.Context, owner string, id uuid.UUID, token string, event browsertargets.InputEvent) (*driver.ForwardInputResponse, error)
	ActivateSemanticRef(ctx context.Context, owner string, id uuid.UUID, token, ref string) error
}

var _ TargetService = (*browsertargets.Service)(nil)

// Adapter exposes one managed browser target as a Device Control strategy.
// It holds no authority of its own: each actuation claims and releases the
// browser target's own human-control lease, and each observation reads the
// target service frame directly.
type Adapter struct {
	service  TargetService
	owner    string
	targetID uuid.UUID

	mu            sync.Mutex
	width, height int
}

// New returns a strategy adapter for one managed browser target owned by
// owner.
func New(service TargetService, owner string, targetID uuid.UUID) *Adapter {
	return &Adapter{service: service, owner: strings.TrimSpace(owner), targetID: targetID}
}

func (a *Adapter) ID() string { return ID }

// TargetID returns the managed browser target UUID this adapter drives.
func (a *Adapter) TargetID() uuid.UUID { return a.targetID }

// DeviceID is the canonical synthetic device identity for this browser target.
func (a *Adapter) DeviceID() string { return DevicePrefix + a.targetID.String() }

func unavailableDeclaration(reason, next string) strategy.Declaration {
	return strategy.UnavailableDeclaration(ID, "Managed browser target", []strategy.Capability{
		{Name: strategy.CapScreenshot, Reason: reason, NextAction: next},
		{Name: strategy.CapInput, Reason: reason, NextAction: next},
	}, next)
}

// Describe reports only the modalities this adapter actually maps: the
// managed target frame and pointer/keyboard/text input into the focused page.
func (a *Adapter) Describe(context.Context) (strategy.Declaration, error) {
	if a == nil || a.service == nil || a.targetID == uuid.Nil || a.owner == "" {
		return unavailableDeclaration("managed browser target adapter is not configured", "Open a managed browser target owned by this operator."), nil
	}
	target, err := a.service.Get(a.owner, a.targetID)
	if err != nil {
		reason := "managed browser target is unavailable"
		if errors.Is(err, browsertargets.ErrNotFound) {
			reason = "managed browser target was not found for this operator"
		}
		return unavailableDeclaration(reason, "Open the managed browser target from Device Control first."), nil
	}
	if target.Availability != "ready" {
		return unavailableDeclaration("managed browser target is "+target.Availability, "Open the managed browser target again before using it from an agent session."), nil
	}
	d := strategy.Declaration{
		StrategyID:       ID,
		Description:      "Managed browser target",
		Status:           strategy.StatusAvailable,
		Promotable:       false,
		EvidenceClass:    "managed-browser",
		MinimumUsefulFPS: 5,
		Capabilities: map[string]strategy.Capability{
			strategy.CapScreenshot: {
				Name: strategy.CapScreenshot, Status: strategy.StatusAvailable,
				StateClass: strategy.StateBearing, ProbeEvidence: "managed browser target frame",
			},
			strategy.CapInput: {
				Name: strategy.CapInput, Status: strategy.StatusAvailable,
				StateClass:    strategy.EventBearing,
				InputSteps:    []string{"tap", "key", "text", "semantic-target"},
				KeySupport:    &strategy.KeySupport{Mode: "any", Note: "browser keyboard key names or text forwarded to the focused page"},
				ProbeEvidence: "managed browser target claim + forward input",
			},
			strategy.CapSemanticTree: {
				Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable,
				StateClass: strategy.StateBearing, ProbeEvidence: "managed browser target accessibility tree",
			},
		},
	}
	d.Tiers = strategy.Tiers(d)
	return d, nil
}

func (a *Adapter) rememberSize(width, height int) {
	if width <= 0 || height <= 0 {
		return
	}
	a.mu.Lock()
	a.width, a.height = width, height
	a.mu.Unlock()
}

func (a *Adapter) frameSize() (int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.width, a.height
}

// Observe returns the current managed target frame as a Device Control frame.
func (a *Adapter) Observe(ctx context.Context) (strategy.Frame, error) {
	if a == nil || a.service == nil {
		return strategy.Frame{}, fmt.Errorf("managed browser target adapter is not configured")
	}
	if err := ctx.Err(); err != nil {
		return strategy.Frame{}, err
	}
	frame, err := a.service.Frame(ctx, a.owner, a.targetID)
	if err != nil {
		return strategy.Frame{}, fmt.Errorf("observe managed browser target: %w", err)
	}
	if frame == nil || frame.Width <= 0 || frame.Height <= 0 {
		return strategy.Frame{}, fmt.Errorf("observe managed browser target: empty or invalid frame")
	}
	encoded, ok := strings.CutPrefix(frame.Image, "data:image/jpeg;base64,")
	if !ok {
		return strategy.Frame{}, fmt.Errorf("observe managed browser target: frame is not a JPEG data URL")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return strategy.Frame{}, fmt.Errorf("observe managed browser target: decode frame: %w", err)
	}
	mediaType := frame.Mime
	if mediaType == "" {
		mediaType = "image/jpeg"
	}
	capturedAt := time.Now().UTC()
	if parsed, parseErr := time.Parse(time.RFC3339Nano, frame.CapturedAt); parseErr == nil {
		capturedAt = parsed
	}
	a.rememberSize(frame.Width, frame.Height)
	return strategy.Frame{
		Width: frame.Width, Height: frame.Height, Scale: 1, Timestamp: capturedAt,
		MediaType: mediaType, Bytes: raw,
	}, nil
}

// ReadState reports the browser page as an awake, unlocked screen. Browser
// page identity is not a device foreground package; callers use screen-state
// assertions or frame/OCR evidence instead of inventing one.
func (a *Adapter) ReadState(context.Context) (strategy.DeviceState, error) {
	width, height := a.frameSize()
	return strategy.DeviceState{
		ScreenState: "on", LockState: "unlocked",
		DisplayWidth: width, DisplayHeight: height,
	}, nil
}

// ObserveSemantics projects the target's normalized accessibility tree into
// the shared semantic snapshot. Elements carry opaque browser refs instead of
// pixel bounds; activation uses the same ref under a fresh claim/release.
func (a *Adapter) ObserveSemantics(ctx context.Context) (strategy.SemanticSnapshot, error) {
	if a == nil || a.service == nil {
		return strategy.SemanticSnapshot{}, fmt.Errorf("managed browser target adapter is not configured")
	}
	if err := ctx.Err(); err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	response, err := a.service.AccessibilityTree(ctx, a.owner, a.targetID)
	if err != nil {
		return strategy.SemanticSnapshot{}, fmt.Errorf("observe managed browser target accessibility: %w", err)
	}
	if response == nil || response.Tree == nil {
		return strategy.SemanticSnapshot{}, fmt.Errorf("observe managed browser target accessibility: empty tree")
	}
	return accessibilitySnapshot(response.Tree), nil
}

func accessibilitySnapshot(tree *driver.AccessibilityTree) strategy.SemanticSnapshot {
	snapshot := strategy.SemanticSnapshot{
		Elements: []strategy.SemanticElement{}, Truncated: tree.Truncated,
		ObservedAt: time.Now().UTC(), Source: "browser_accessibility_tree", FreshnessMS: 0,
	}
	const maxElements = 400
	var walk func(node driver.AccessibilityTreeNode)
	walk = func(node driver.AccessibilityTreeNode) {
		if len(snapshot.Elements) >= maxElements {
			snapshot.Truncated = true
			return
		}
		role := strings.ToLower(strings.TrimSpace(node.Role))
		name := strings.TrimSpace(node.Name)
		description := strings.TrimSpace(node.Description)
		interactive := browserInteractiveRole(role)
		if role != "" && role != "rootwebarea" && role != "webarea" && role != "generic" && role != "none" && role != "presentation" && role != "inlinetextbox" &&
			(name != "" || description != "" || interactive) {
			states := map[string]bool{}
			for _, state := range node.States {
				states[strings.ToLower(strings.TrimSpace(state))] = true
			}
			item := strategy.SemanticElement{
				Text: name, Description: description, Class: role, Ref: strings.TrimSpace(node.Ref),
				Clickable: interactive, Focusable: interactive,
				Focused: states["focused"], Scrollable: states["scrollable"] || role == "scrollbar",
				Enabled:  !states["disabled"] && !states["unavailable"],
				Editable: browserEditableRole(role),
			}
			if states["selected"] {
				selected := true
				item.Selected = &selected
			}
			if states["checked"] {
				checked := true
				item.Checked = &checked
			}
			snapshot.Elements = append(snapshot.Elements, item)
		}
		for _, child := range node.Children {
			walk(child)
		}
	}
	walk(tree.Root)
	return snapshot
}

func browserEditableRole(role string) bool {
	switch role {
	case "textbox", "searchbox":
		return true
	}
	return false
}

func browserInteractiveRole(role string) bool {
	switch role {
	case "button", "link", "checkbox", "radio", "switch", "menuitem", "menuitemcheckbox", "menuitemradio",
		"tab", "option", "textbox", "searchbox", "combobox", "slider", "spinbutton", "treeitem", "gridcell":
		return true
	}
	return false
}

// ActuateSemanticRef activates one opaque reference from a current semantic
// snapshot under the target's own claimed control lease.
func (a *Adapter) ActuateSemanticRef(ctx context.Context, ref string) error {
	if a == nil || a.service == nil {
		return fmt.Errorf("managed browser target adapter is not configured")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return fmt.Errorf("managed browser target semantic reference is required")
	}
	return a.withControl(ctx, func(token string) error {
		if err := a.service.ActivateSemanticRef(ctx, a.owner, a.targetID, token, ref); err != nil {
			return fmt.Errorf("activate managed browser target semantic reference: %w", err)
		}
		return nil
	})
}

// BeginControlBatch claims one exclusive control turn for the whole batch and
// carries its token in the returned context, so per-step actions reuse one
// claim instead of claiming, checkpointing and releasing around every action.
func (a *Adapter) BeginControlBatch(ctx context.Context) (context.Context, func(), error) {
	if a == nil || a.service == nil {
		return ctx, nil, fmt.Errorf("managed browser target adapter is not configured")
	}
	if err := ctx.Err(); err != nil {
		return ctx, nil, err
	}
	claimed, err := a.service.Claim(ctx, a.owner, a.targetID, "")
	if err != nil {
		return ctx, nil, fmt.Errorf("claim managed browser target: %w", err)
	}
	token := strings.TrimSpace(claimed.LeaseID)
	if token == "" {
		return ctx, nil, fmt.Errorf("claim managed browser target: no control lease returned")
	}
	releaseBase := context.WithoutCancel(ctx)
	var once sync.Once
	release := func() {
		once.Do(func() {
			releaseCtx, cancel := context.WithTimeout(releaseBase, 5*time.Second)
			defer cancel()
			_ = a.service.Release(releaseCtx, a.owner, a.targetID, token)
		})
	}
	return context.WithValue(ctx, controlLeaseKey{}, token), release, nil
}

func (a *Adapter) withControl(ctx context.Context, action func(token string) error) (err error) {
	if token, ok := ctx.Value(controlLeaseKey{}).(string); ok && token != "" {
		return action(token)
	}
	claimed, claimErr := a.service.Claim(ctx, a.owner, a.targetID, "")
	if claimErr != nil {
		return fmt.Errorf("claim managed browser target: %w", claimErr)
	}
	token := strings.TrimSpace(claimed.LeaseID)
	if token == "" {
		return fmt.Errorf("claim managed browser target: no control lease returned")
	}
	actionErr := action(token)
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	releaseErr := a.service.Release(releaseCtx, a.owner, a.targetID, token)
	if actionErr != nil && releaseErr != nil {
		return errors.Join(actionErr, fmt.Errorf("release managed browser target: %w", releaseErr))
	}
	if actionErr != nil {
		return actionErr
	}
	if releaseErr != nil {
		return fmt.Errorf("release managed browser target: %w", releaseErr)
	}
	return nil
}

func (a *Adapter) pixelPoint(ctx context.Context, event *strategy.PointerEvent) (float64, float64, error) {
	width, height := a.frameSize()
	if width <= 0 || height <= 0 {
		frame, err := a.Observe(ctx)
		if err != nil {
			return 0, 0, err
		}
		width, height = frame.Width, frame.Height
	}
	x, y := event.X, event.Y
	if event.Normalized {
		x *= float64(width)
		y *= float64(height)
	}
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) || x < 0 || y < 0 || x >= float64(width) || y >= float64(height) {
		return 0, 0, fmt.Errorf("browser pointer coordinates are outside the current %dx%d frame", width, height)
	}
	return x, y, nil
}

// Actuate maps one typed Device Control input to the managed browser target's
// own leased input. It refuses steps the declaration does not advertise.
func (a *Adapter) Actuate(ctx context.Context, action strategy.Actuation) error {
	if a == nil || a.service == nil {
		return fmt.Errorf("managed browser target adapter is not configured")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var event browsertargets.InputEvent
	switch {
	case action.Pointer != nil:
		if strings.ToLower(strings.TrimSpace(action.Pointer.Kind)) != "tap" {
			return fmt.Errorf("managed browser target does not support pointer action %q", action.Pointer.Kind)
		}
		x, y, err := a.pixelPoint(ctx, action.Pointer)
		if err != nil {
			return err
		}
		event = browsertargets.InputEvent{Type: "pointer", Action: "click", Button: "left", X: &x, Y: &y}
	case action.Key != nil:
		key := strings.TrimSpace(action.Key.Key)
		if key == "" {
			return fmt.Errorf("managed browser target key input requires a key")
		}
		event = browsertargets.InputEvent{Type: "keyboard", Key: key}
	case action.Text != "":
		if len(action.Text) > 8192 {
			return fmt.Errorf("managed browser target text input exceeds 8192 characters")
		}
		event = browsertargets.InputEvent{Type: "keyboard", Text: action.Text}
	default:
		return fmt.Errorf("managed browser target does not support this actuation")
	}
	return a.withControl(ctx, func(token string) error {
		receipt, err := a.service.Input(ctx, a.owner, a.targetID, token, event)
		if err != nil {
			return fmt.Errorf("managed browser target input: %w", err)
		}
		if receipt == nil {
			return fmt.Errorf("managed browser target input: empty receipt")
		}
		return nil
	})
}
