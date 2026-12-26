package control

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

func intPointer(value int) *int { return &value }

func TestDesktopFrameActionsBuildTypedGestures(t *testing.T) {
	frame := desktopFrame{revision: "revision", geometry: "geometry", display: "wayland-gnome-portal", width: 1280, height: 720}
	tap := func(kind, button string) DesktopInput {
		return DesktopInput{Kind: kind, X: intPointer(100), Y: intPointer(200), Width: 1280, Height: 720, Button: button}
	}

	text, err := frame.actions(DesktopInput{Kind: "text", Text: "a\n日"})
	require.NoError(t, err)
	require.Len(t, text, 3)
	require.Equal(t, "a", text[0].GetKey().Key)
	require.Equal(t, "Enter", text[1].GetKey().Key)
	require.Equal(t, "日", text[2].GetKey().Key)
	require.Equal(t, desktopv1.KeyAction_KIND_PRESS, text[0].GetKey().Kind)

	chord, err := frame.actions(DesktopInput{Kind: "key", Key: "Ctrl+Shift+L"})
	require.NoError(t, err)
	require.Len(t, chord, 5)
	require.Equal(t, "CTRL", chord[0].GetKey().Key)
	require.Equal(t, desktopv1.KeyAction_KIND_DOWN, chord[0].GetKey().Kind)
	require.Equal(t, "SHIFT", chord[1].GetKey().Key)
	require.Equal(t, "L", chord[2].GetKey().Key)
	require.Equal(t, desktopv1.KeyAction_KIND_PRESS, chord[2].GetKey().Kind)
	require.Equal(t, "SHIFT", chord[3].GetKey().Key)
	require.Equal(t, desktopv1.KeyAction_KIND_UP, chord[3].GetKey().Kind)
	require.Equal(t, "CTRL", chord[4].GetKey().Key)
	require.Equal(t, desktopv1.KeyAction_KIND_UP, chord[4].GetKey().Kind)

	primary, err := frame.actions(tap("tap", ""))
	require.NoError(t, err)
	require.Len(t, primary, 1)
	require.Equal(t, desktopv1.PointerAction_KIND_CLICK, primary[0].GetPointer().Kind)
	require.Equal(t, desktopv1.PointerAction_BUTTON_PRIMARY, primary[0].GetPointer().Button)
	require.Equal(t, "wayland-gnome-portal", primary[0].GetPointer().DisplayId)
	require.Equal(t, 100.0, primary[0].GetPointer().X)
	require.Equal(t, 200.0, primary[0].GetPointer().Y)

	secondary, err := frame.actions(tap("tap", "right"))
	require.NoError(t, err)
	require.Equal(t, desktopv1.PointerAction_BUTTON_SECONDARY, secondary[0].GetPointer().Button)

	double, err := frame.actions(tap("double_tap", ""))
	require.NoError(t, err)
	require.Len(t, double, 2)
	require.Equal(t, desktopv1.PointerAction_KIND_CLICK, double[1].GetPointer().Kind)

	drag := tap("swipe", "primary")
	drag.EndX, drag.EndY, drag.DurationMS = intPointer(400), intPointer(500), 250
	swipe, err := frame.actions(drag)
	require.NoError(t, err)
	require.Len(t, swipe, 3)
	require.Equal(t, desktopv1.PointerAction_KIND_DOWN, swipe[0].GetPointer().Kind)
	require.Equal(t, desktopv1.PointerAction_KIND_MOVE, swipe[1].GetPointer().Kind)
	require.Equal(t, desktopv1.PointerAction_KIND_UP, swipe[2].GetPointer().Kind)
	require.Equal(t, 400.0, swipe[2].GetPointer().X)
	require.Equal(t, 500.0, swipe[2].GetPointer().Y)

	scroll := tap("scroll", "")
	scroll.VerticalTicks, scroll.HorizontalTicks = -3, 1
	wheel, err := frame.actions(scroll)
	require.NoError(t, err)
	require.Len(t, wheel, 1)
	require.Equal(t, int32(-3), wheel[0].GetWheel().VerticalTicks)
	require.Equal(t, int32(1), wheel[0].GetWheel().HorizontalTicks)

	for _, invalid := range []DesktopInput{
		{Kind: "tap", Width: 1280, Height: 720, X: intPointer(5000), Y: intPointer(0)},
		{Kind: "tap", Width: 640, Height: 720, X: intPointer(1), Y: intPointer(1)},
		{Kind: "tap", Width: 1280, Height: 720, X: intPointer(1), Y: intPointer(1), Button: "back"},
		{Kind: "scroll", Width: 1280, Height: 720, X: intPointer(1), Y: intPointer(1)},
		{Kind: "scroll", Width: 1280, Height: 720, X: intPointer(1), Y: intPointer(1), VerticalTicks: 21},
		{Kind: "text", Text: "private\x01value"},
		{Kind: "text", Text: strings.Repeat("a", maxDesktopTextRunes+1)},
		{Kind: "key", Key: "Ctrl+"},
		{Kind: "key", Key: "Hyper+L"},
		{Kind: "swipe", Width: 1280, Height: 720, X: intPointer(1), Y: intPointer(1), EndX: intPointer(2), EndY: intPointer(2), DurationMS: maxDesktopSwipeMS + 1},
	} {
		_, err := frame.actions(invalid)
		require.Error(t, err, "input %#v must be refused", invalid)
	}
}
