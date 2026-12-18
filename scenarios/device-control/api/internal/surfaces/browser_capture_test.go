package surfaces

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
)

func TestBrowserCapturePairsOnlyUninterruptedDrag(t *testing.T) {
	x, y, dx, dy := 12.0, 43.0, -11, 0
	start := browser.InputEvent{Type: "pointer", Action: "down", X: &x, Y: &y, RecordingHint: true}
	end := browser.InputEvent{Type: "pointer", Action: "up", X: &y, Y: &x, RecordingHint: true}
	hint := driver.ForwardInputResponse{Selector: "#source", FramePath: []string{"#station"}, DocumentKey: "private", Width: 950, Height: 510}
	finish := hint
	finish.Selector = "#bucket"
	finish.TargetOffsetX, finish.TargetOffsetY = &dx, &dy
	for _, test := range []struct {
		name   string
		mutate func(*driver.ForwardInputResponse)
	}{
		{"same", nil},
		{"different document", func(h *driver.ForwardInputResponse) { h.DocumentKey = "other" }},
		{"missing identity", func(h *driver.ForwardInputResponse) { h.DocumentKey = "" }},
		{"other frame", func(h *driver.ForwardInputResponse) { h.FramePath = []string{"#other"} }},
		{"unsafe frame", func(h *driver.ForwardInputResponse) { h.FramePath = []string{"[value='private']"} }},
		{"unsafe selector", func(h *driver.ForwardInputResponse) { h.Selector = "[value='private']" }},
		{"unsafe offset", func(h *driver.ForwardInputResponse) { n := 8193; h.TargetOffsetY = &n }},
		{"resize", func(h *driver.ForwardInputResponse) { h.Width++ }},
		{"interrupted", func(h *driver.ForwardInputResponse) {}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var capture browserCapture
			down := browserEvent(start)
			capture.observe(&down, start, &hint, 4)
			require.Empty(t, down.Action)
			require.NotNil(t, capture.drag)
			up := browserEvent(end)
			next := finish
			if test.mutate != nil {
				test.mutate(&next)
			}
			count := 4
			if test.name == "interrupted" {
				count++
			}
			capture.observe(&up, end, &next, count)
			require.Nil(t, capture.drag)
			require.Equal(t, "drag", up.Action)
			if test.mutate == nil {
				require.Equal(t, "#source", up.Selector)
				require.Equal(t, "#bucket", up.TargetSelector)
				require.Equal(t, []string{"#station"}, up.FramePath)
				require.Equal(t, -11, *up.TargetOffsetX)
				require.Equal(t, 0, *up.TargetOffsetY)
				require.Equal(t, []int{12, 43, 43, 12}, []int{*up.X, *up.Y, *up.X2, *up.Y2})
				data, err := json.Marshal(up)
				require.NoError(t, err)
				require.NotContains(t, string(data), "private")
			} else {
				require.Equal(t, recordings.Event{Action: "drag", Redacted: true}, up)
			}
		})
	}
}

func TestBrowserCaptureRequiresObservedOrdinalsAndHidesHints(t *testing.T) {
	var c browserCapture
	n := 2
	in := browser.InputEvent{Type: "pointer", Action: "click", ClickCount: &n, RecordingHint: true}
	r := driver.ForwardInputResponse{Selector: "#safe", DocumentKey: "private", Width: 500, Height: 520, Status: "applied", ClickCount: 1}
	step := browserEvent(in)
	c.observe(&step, in, &r, 0)
	require.Equal(t, 1, step.ClickCount)
	require.Equal(t, 1, step.Document)
	r.DocumentKey = "another"
	r.ClickCount = 0
	step = browserEvent(in)
	c.observe(&step, in, &r, 1)
	require.Equal(t, 2, step.Document)
	require.Equal(t, 0, step.ClickCount) // Missing evidence cannot manufacture ordinal 2.
	require.Equal(t, &driver.ForwardInputResponse{Status: "applied"}, r.Public())
	r.Replayed = true
	c.observe(&step, in, &r, 2)
	require.Empty(t, step.Action)
	require.True(t, r.Public().Replayed)
}
