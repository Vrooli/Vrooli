package workbench

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestRecordingPrivateStoppedHandoffAndRepair(t *testing.T) {
	f := setupStorage(t, ":memory:")
	ctx := context.Background()
	schema, err := os.ReadFile("../surfaces/schema.sql")
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, string(schema))
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, `INSERT INTO surface_recordings (id,owner_key,surface_id,kind,control_id,started_ms,expires_ms)
    VALUES ('timeline','mine','closed-profile','browser','private',1000,90000)`)
	require.NoError(t, err)
	for n, action := range []string{`{"action":"navigate","url":"http://127.0.0.1:8080/fixture"}`,
		`{"action":"click","selector":"#observe","width":640,"height":480}`,
		`{"action":"type","redacted":true,"key":"secret","text":"secret"}`,
		`{"action":"scroll","delta_x":0,"delta_y":124}`} {
		_, err = f.db.ExecContext(ctx, `INSERT INTO surface_actions(recording_id,sequence,at_ms,payload) VALUES ('timeline',?,?,?)`, n+1, 2000+n, action)
		require.NoError(t, err)
	}
	req := recordingDraft{Name: "Observe", RecordingID: "timeline"}
	const path = "recordings/program"
	f.request(t, "POST", path, req, 404, nil)
	_, err = f.db.ExecContext(ctx, "UPDATE surface_recordings SET stopped_ms=10000")
	require.NoError(t, err)
	f.owner = "other"
	f.request(t, "POST", path, req, 404, nil)
	f.owner = "mine"
	f.request(t, "POST", path, map[string]any{"recording_id": "timeline", "events": []any{}}, 400, nil)
	var link struct{ ID string }
	f.request(t, "POST", path, req, 200, &link)
	p, err := f.revision(ctx, f.owner, link.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "timeline", p.RecordingID)
	require.NotContains(t, string(p.Definition), "secret")
	var def browser.WorkflowDefinitionV2
	require.NoError(t, protojson.Unmarshal(p.Definition, &def))
	require.Len(t, def.Nodes, 4)
	require.Len(t, def.Edges, 3)
	require.Equal(t, int32(640), def.Settings.GetViewportWidth())
	require.Equal(t, int32(480), def.Settings.GetViewportHeight())
	require.Equal(t, "#observe", def.Nodes[1].Action.GetClick().GetSelector())
	require.Equal(t, "{{value_3}}", def.Nodes[2].Action.GetInput().GetValue())
	require.Empty(t, def.Nodes[2].Action.GetInput().GetSelector())
	require.NotNil(t, def.Nodes[3].Action.GetScroll().DeltaX)
	require.Equal(t, int32(124), def.Nodes[3].Action.GetScroll().GetDeltaY())
	p.Name = "Repair"
	f.request(t, "POST", "programs", p, 200, &p)
	var again struct{ ID string }
	f.request(t, "POST", path, req, 200, &again)
	require.Equal(t, link, again)
	current, err := f.revision(ctx, f.owner, link.ID, 2)
	require.NoError(t, err)
	require.Equal(t, "Repair", current.Name)
}

func TestRecordingImportRejectsSecretsAndLeavesIncompleteSteps(t *testing.T) {
	stamp := time.Now()
	point := func(n int) *int { return &n }
	events := []recordings.Event{
		{Action: "click", At: &stamp, Seq: 1, Selector: "[value=secret]", X: point(0), Y: point(11)},
		{Action: "key", At: &stamp, Seq: 2, Key: "secret"},
		{Action: "key", At: &stamp, Seq: 3, Key: "Tab"},
		{Action: "navigate", At: &stamp, Seq: 4, URL: "https://example.test/reset/secret"},
		{Action: "type", At: &stamp, Seq: 5, Key: "secret", Selector: "#post", Redacted: true},
		{Action: "type", At: &stamp, Seq: 6, Key: "secret", Selector: "[value=secret]"},
	}
	def, err := recordedDefinition(events, true)
	require.NoError(t, err)
	data, err := json.Marshal(def)
	require.NoError(t, err)
	require.NotContains(t, string(data), "secret")
	require.Len(t, def.Nodes, 8)
	require.Empty(t, def.Nodes[0].Action.GetNavigate().GetUrl())
	require.Equal(t, "click (0, 11)", def.Nodes[1].Action.GetMetadata().GetLabel())
	require.Empty(t, def.Nodes[2].Action.GetKeyboard().GetKey())
	require.Equal(t, "Tab", def.Nodes[3].Action.GetKeyboard().GetKey())
	require.Empty(t, def.Nodes[4].Action.GetNavigate().GetUrl())
	require.Equal(t, "#post", def.Nodes[5].Action.GetInput().GetSelector())
	require.Empty(t, def.Nodes[6].Action.GetInput().GetSelector())
	require.Nil(t, def.Nodes[7].Action)
	events[5].Seq = 5
	_, err = recordedDefinition(events, false)
	require.Error(t, err)
}

func TestRecordedDefinitionOnlyGroupsVerifiedClicks(t *testing.T) {
	at := time.Now()
	later := at.Add(1500 * time.Millisecond)
	last := later.Add(time.Second)
	first := recordings.Event{Seq: 1, At: &at, Action: "click", Selector: "#open", Document: 1, ClickCount: 1, Width: 1280, Height: 720}
	second, third := first, first
	second.Seq, second.At, second.ClickCount = 2, &later, 2
	third.Seq, third.At, third.ClickCount = 3, &last, 3
	raw := []recordings.Event{first, second, third}
	def, err := recordedDefinition(raw, false)
	require.NoError(t, err)
	require.Len(t, def.Nodes, 2)
	require.Equal(t, int32(3), def.Nodes[1].Action.GetClick().GetClickCount())
	require.Equal(t, []recordings.Event{first, second, third}, raw)
	for name, alter := range map[string]func(*recordings.Event){
		"new tab, document or URL": func(e *recordings.Event) { e.Document++ },
		"missing document":         func(e *recordings.Event) { e.Document = 0 },
		"independent":              func(e *recordings.Event) { e.ClickCount = 1 },
		"gap":                      func(e *recordings.Event) { e.Seq++ },
		"other frame":              func(e *recordings.Event) { e.FramePath = []string{"#checkout"} },
		"resize":                   func(e *recordings.Event) { e.Width++ },
		"late":                     func(e *recordings.Event) { v := later.Add(time.Millisecond); e.At = &v },
		"redacted":                 func(e *recordings.Event) { e.Redacted = true },
		"other selector":           func(e *recordings.Event) { e.Selector = "#accept" },
		"other kind":               func(e *recordings.Event) { e.Action = "tap" },
	} {
		t.Run(name, func(t *testing.T) {
			next := second
			alter(&next)
			result, err := recordedDefinition([]recordings.Event{first, next}, false)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(result.Nodes), 3)
			for _, node := range result.Nodes {
				require.Zero(t, node.GetAction().GetClick().GetClickCount())
			}
		})
	}
	// Even a file with convincing event metadata is not an owner-recorded timeline.
	f := setupStorage(t, ":memory:")
	var link struct{ ID string }
	f.request(t, "POST", "recordings/program", recordingDraft{Name: "Imported", Events: raw}, 200, &link)
	rec, err := f.revision(t.Context(), f.owner, link.ID, 1)
	require.NoError(t, err)
	var saved browser.WorkflowDefinitionV2
	require.NoError(t, protojson.Unmarshal(rec.Definition, &saved))
	require.Len(t, saved.Nodes, 4)
	for _, node := range saved.Nodes {
		require.Zero(t, node.GetAction().GetClick().GetClickCount())
	}
}

func TestRecordedDefinitionDragTouchAndScope(t *testing.T) {
	stamp := time.Now()
	p := func(n int) *int { return &n }
	events := []recordings.Event{
		{Action: "navigate", URL: "http://127.0.0.1:1188/desk"},
		{Action: "drag", Selector: "#tile", TargetSelector: "#drop", TargetOffsetX: p(-8), TargetOffsetY: p(0), FramePath: []string{"#shop"}, Width: 390, Height: 844},
		{Action: "key", Key: "Enter"},
		{Action: "tap", Selector: "#tap", ClickCount: 1, Document: 1},
		{Action: "tap", Selector: "#hold", ClickCount: 1, Document: 1},
		{Action: "tap", Selector: "#hold", ClickCount: 2, Document: 1},
		{Action: "long-press", Selector: "#show", DurationMS: 688},
		{Action: "swipe", Selector: "#content", DurationMS: 311, X: p(90), Y: p(332), X2: p(92), Y2: p(132)},
	}
	for i := range events {
		events[i].At = &stamp
		events[i].Seq = i + 1
	}
	def, err := recordedDefinition(events, false)
	require.NoError(t, err)
	require.Len(t, def.Nodes, 9)
	require.Equal(t, int32(390), def.Settings.GetViewportWidth())
	require.Equal(t, "#shop", def.Nodes[1].Action.GetFrameSwitch().GetSelector())
	drag := def.Nodes[2].Action.GetDragDrop()
	require.Equal(t, "#tile", drag.SourceSelector)
	require.Equal(t, "#drop", drag.GetTargetSelector())
	require.Equal(t, int32(-8), *drag.TargetOffsetX)
	require.Equal(t, int32(0), *drag.TargetOffsetY)
	require.Equal(t, "Enter", def.Nodes[3].Action.GetKeyboard().GetKey())
	require.Equal(t, actions.FrameSwitchAction_FRAME_SWITCH_ACTION_PARENT, def.Nodes[4].Action.GetFrameSwitch().GetAction())
	require.Equal(t, "#tap", def.Nodes[5].Action.GetClick().GetSelector())
	require.Equal(t, actions.GestureType_GESTURE_TYPE_DOUBLE_TAP, def.Nodes[6].Action.GetGesture().GetGestureType())
	hold := def.Nodes[7].Action.GetGesture()
	require.Equal(t, "long-press", hold.GetTraceLabel())
	require.Equal(t, int32(688), hold.GetDurationMs())
	swipe := def.Nodes[8].Action.GetGesture()
	require.Equal(t, actions.SwipeDirection_SWIPE_DIRECTION_UP, swipe.GetDirection())
	require.Equal(t, int32(200), swipe.GetDistance())
	require.Equal(t, "swipe", swipe.GetTraceLabel())
	require.NoError(t, releaseBrowserSteps(def))
	*drag.TargetSelector = "{{unsafe}}"
	require.Error(t, releaseBrowserSteps(def))
	*drag.TargetSelector = "#drop"
	*hold.DurationMs = 4001
	require.Error(t, releaseBrowserSteps(def))
	*hold.DurationMs = 688
	swipe.GestureType = actions.GestureType_GESTURE_TYPE_PINCH
	require.Error(t, releaseBrowserSteps(def))
	events[1].FramePath = []string{"[value='private']"}
	_, err = recordedDefinition(events, false)
	require.Error(t, err)
	for _, action := range []recordings.Event{
		{Action: "long-press", Selector: "#btn", DurationMS: 499},
		{Action: "long-press", Selector: "#btn", DurationMS: 701, Redacted: true},
		{Action: "double-tap", Selector: "[value='private']"},
		{Action: "swipe", Selector: "#content", X: p(9), Y: p(9), X2: p(9), Y2: p(9), DurationMS: 31},
	} {
		require.Nil(t, recordedAction(action))
	}
}
