package surfaces

import (
	"slices"

	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
)

// Protected by the recording cursor. Only the final drag is durable. Leaving
// a press without its matching release marks the recording interrupted.
type browserCapture struct {
	documentKey string
	document    int
	drag        *recordings.Event
	dragAfter   int
}

func (c *browserCapture) observe(step *recordings.Event, in browser.InputEvent, receipt *driver.ForwardInputResponse, committed int) {
	if receipt.Replayed {
		*step = recordings.Event{}
		return
	}
	if in.Type != "pointer" && in.Type != "touch" {
		return
	}
	if in.RecordingHint {
		if receipt.Width > 0 && receipt.Height > 0 && receipt.Width <= 8192 && receipt.Height <= 8192 {
			step.Width, step.Height = receipt.Width, receipt.Height
		}
		if receipt.DocumentKey != "" && len(receipt.DocumentKey) <= 64 {
			if c.documentKey != receipt.DocumentKey {
				c.document++
				c.documentKey = receipt.DocumentKey
			}
			step.Document = c.document
		}
		if len(receipt.FramePath) <= 8 && recordings.SafeSelector(receipt.Selector) && !slices.ContainsFunc(receipt.FramePath, func(s string) bool { return !recordings.SafeSelector(s) }) {
			step.Selector = receipt.Selector
			step.FramePath = slices.Clone(receipt.FramePath)
			if (step.Action == "click" || step.Action == "tap") && step.Document != 0 && receipt.ClickCount >= 1 && receipt.ClickCount <= 3 {
				step.ClickCount = receipt.ClickCount
			}
		}
	}
	if step.Action != "drag" {
		return
	}
	if in.Action == "down" {
		start := *step
		c.drag = &start
		c.dragAfter = committed
		*step = recordings.Event{}
		return
	}
	start := c.drag
	c.drag = nil
	if start == nil || start.Redacted || step.Redacted || c.dragAfter != committed || start.Selector == "" || step.Selector == "" ||
		step.Document == 0 || start.Document != step.Document || !slices.Equal(start.FramePath, step.FramePath) ||
		start.Width != step.Width || start.Height != step.Height || !safeOffset(receipt.TargetOffsetX) || !safeOffset(receipt.TargetOffsetY) {
		*step = recordings.Event{Action: "drag", Redacted: true}
		return
	}
	step.TargetSelector, step.Selector = step.Selector, start.Selector
	step.X2, step.Y2, step.X, step.Y = step.X, step.Y, start.X, start.Y
	step.TargetOffsetX, step.TargetOffsetY = receipt.TargetOffsetX, receipt.TargetOffsetY
}

func safeOffset(v *int) bool { return v == nil || (*v >= -8192 && *v <= 8192) }
