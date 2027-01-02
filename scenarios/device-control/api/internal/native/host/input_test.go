package host

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

func TestDesktopNativeMoveNeverClicks(t *testing.T) {
	for _, platform := range []string{"darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			var scripts []string
			b := newBackendForPlatform(platform, nil, func(_ context.Context, _ string, args ...string) error {
				scripts = append(scripts, strings.Join(args, " "))
				return nil
			})
			var events []quartzEvent
			b.quartz = func(e quartzEvent) error { events = append(events, e); return nil }
			b.width, b.height, b.revision = 800, 600, "view"
			pointer := func(kind desktopv1.PointerAction_Kind, button desktopv1.PointerAction_Button, x float64) error {
				a := &desktopv1.Action{Action: &desktopv1.Action_Pointer{Pointer: &desktopv1.PointerAction{Kind: kind, Button: button, DisplayId: b.display, X: x, Y: 21}}}
				return b.Apply(t.Context(), sessions.DesktopCommand{Payload: actionPayload(t, a), GeometryRevision: b.revision})
			}
			require.NoError(t, pointer(desktopv1.PointerAction_KIND_MOVE, 0, 12))
			if platform == "darwin" {
				require.Len(t, events, 1)
				require.Equal(t, desktopv1.PointerAction_KIND_MOVE, events[0].pointer.Kind)
				require.Zero(t, events[0].pointer.Button)
				require.Empty(t, scripts)
			} else {
				require.Len(t, scripts, 1)
				require.NotContains(t, scripts[0], "::mouse_event(")
			}
			for _, button := range []desktopv1.PointerAction_Button{desktopv1.PointerAction_BUTTON_PRIMARY, desktopv1.PointerAction_BUTTON_SECONDARY, desktopv1.PointerAction_BUTTON_MIDDLE} {
				scripts, events = nil, nil
				require.NoError(t, pointer(desktopv1.PointerAction_KIND_CLICK, button, 18))
				require.Empty(t, b.heldButtons)
				if platform == "darwin" {
					require.Len(t, events, 2)
					require.Equal(t, desktopv1.PointerAction_KIND_DOWN, events[0].pointer.Kind)
					require.Equal(t, desktopv1.PointerAction_KIND_UP, events[1].pointer.Kind)
					for _, event := range events {
						require.Equal(t, button, event.pointer.Button)
					}
				} else {
					command := strings.Join(scripts, " ")
					require.Contains(t, command, "$v.Left")
					require.Contains(t, command, "$v.Top")
					require.Contains(t, command, "if(-not [VrooliInput]::SetCursorPos")
					require.NotContains(t, command, "Bypass")
					require.Equal(t, 2, strings.Count(command, "::mouse_event("))
				}
			}
			scripts, events = nil, nil
			require.Error(t, pointer(desktopv1.PointerAction_KIND_MOVE, 0, math.NaN()))
			require.Empty(t, events)
			require.Empty(t, scripts)
		})
	}
}

func TestDesktopNativePrintableKeysAndControlAliases(t *testing.T) {
	for _, platform := range []string{"windows", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			var presses []string
			var motions int
			b := newBackendForPlatform(platform, nil, func(context.Context, string, ...string) error { motions++; return nil })
			b.input = func(_ context.Context, args []string, value string) error {
				require.Contains(t, strings.Join(args, " "), "[Console]::OpenStandardInput()")
				require.NotContains(t, strings.Join(args, " "), "Bypass")
				require.NotContains(t, strings.Join(args, " "), "東")
				presses = append(presses, value)
				return nil
			}
			b.quartz = func(event quartzEvent) error {
				if event.character != 0 {
					if event.down {
						presses = append(presses, string(event.character))
					}
				} else {
					motions++
				}
				return nil
			}
			b.revision = "v1"
			dispatch := func(kind desktopv1.KeyAction_Kind, key string) error {
				a := &desktopv1.Action{Action: &desktopv1.Action_Key{Key: &desktopv1.KeyAction{Kind: kind, Key: key}}}
				return b.Apply(t.Context(), sessions.DesktopCommand{Payload: actionPayload(t, a), GeometryRevision: b.revision})
			}
			for _, key := range []string{"CTRL+L", "{ENTER}", "%{TAB}", " Enter", "Unknown", "\x00", "\r"} {
				require.Error(t, dispatch(desktopv1.KeyAction_KIND_PRESS, key), key)
			}
			require.Empty(t, presses)
			for _, key := range []string{"+", "{", "}", "'", " ", "東"} {
				require.NoError(t, dispatch(desktopv1.KeyAction_KIND_PRESS, key))
			}
			if platform == "darwin" {
				require.Equal(t, []string{"+", "{", "}", "'", " ", "東"}, presses)
			} else {
				require.Equal(t, []string{"{+}", "{{}", "{}}", "'", " ", "東"}, presses)
			}
			require.NoError(t, dispatch(desktopv1.KeyAction_KIND_DOWN, "Ctrl"))
			require.NoError(t, dispatch(desktopv1.KeyAction_KIND_DOWN, "Control"))
			require.Error(t, dispatch(desktopv1.KeyAction_KIND_PRESS, "Control"))
			require.NoError(t, dispatch(desktopv1.KeyAction_KIND_UP, "Control"))
			require.Equal(t, 2, motions)
			require.Empty(t, b.heldKeys)
		})
	}
}

func TestDesktopNativeTextTravelsOnlyOnStdin(t *testing.T) { // [REQ:DEVICECONTROL-EVERYWHERE-NAT-08]
	const private = "quoted ’+%{TAB}'; Exit; 東京"
	for _, platform := range []string{"darwin", "windows"} {
		t.Run(platform, func(t *testing.T) {
			b := newBackendForPlatform(platform, nil, nil)
			b.semanticProcessID = 3
			calls := 0
			b.input = func(ctx context.Context, args []string, value string) error {
				calls++
				_, deadline := ctx.Deadline()
				require.True(t, deadline)
				require.Equal(t, private, value)
				require.NotContains(t, strings.Join(args, " "), "quoted")
				require.NotContains(t, strings.Join(args, " "), "東京")
				require.NotContains(t, strings.Join(args, " "), "Bypass")
				return nil
			}
			e := windowsElement{runtimeID: "1,2", windowRuntimeID: "1,1"}
			if platform == "darwin" {
				e.runtimeID = "pid:3:0:1"
			}
			require.NoError(t, b.setSemanticText(t.Context(), e, private))
			e.runtimeID = "1,2); Exit"
			require.Error(t, b.setSemanticText(t.Context(), e, private))
			require.Equal(t, 1, calls)
		})
	}
}

func TestQuartzDragAndReleaseAfterPartialClick(t *testing.T) {
	b := newBackendForPlatform("darwin", nil, nil)
	var events []quartzEvent
	b.quartz = func(event quartzEvent) error {
		events = append(events, event)
		if len(events) == 2 {
			return ErrUnavailable
		}
		return nil
	}
	pointer := desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_CLICK, Button: desktopv1.PointerAction_BUTTON_SECONDARY}
	require.Error(t, b.applyPointer(t.Context(), &pointer))
	require.True(t, b.heldButtons[pointer.Button])
	require.NoError(t, b.applyPointer(t.Context(), &desktopv1.PointerAction{Kind: desktopv1.PointerAction_KIND_MOVE}))
	require.Equal(t, pointer.Button, events[2].pointer.Button)
	require.NoError(t, b.ReleaseHeld(t.Context()))
	require.True(t, events[3].releaseHere)
	require.Empty(t, b.heldButtons)
}
