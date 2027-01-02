package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
)

// workspaceOnlyAdapter implements the optional workspace interfaces without
// embedding or naming the ADB adapter type. Control must accept it on contract
// alone, proving the boundary no longer depends on concrete adapter assertions.
type workspaceOnlyAdapter struct {
	*fakes.Strategy
	display strategy.WorkspaceDisplay
	frames  []strategy.Frame
}

func (a *workspaceOnlyAdapter) ScopeWorkspace(context.Context) (strategy.Strategy, error) {
	return a, nil
}
func (a *workspaceOnlyAdapter) ReadWorkspaceDisplay(context.Context) (strategy.WorkspaceDisplay, error) {
	return a.display, nil
}
func (a *workspaceOnlyAdapter) ReadWorkspaceTVDisplay(context.Context) (strategy.WorkspaceDisplay, error) {
	return a.display, nil
}
func (a *workspaceOnlyAdapter) CaptureWorkspaceLive(ctx context.Context, _ strategy.WorkspaceDisplay, _ bool, publish func(strategy.Frame)) error {
	for _, frame := range a.frames {
		publish(frame)
	}
	<-ctx.Done()
	return ctx.Err()
}

func (a *workspaceOnlyAdapter) Observe(context.Context) (strategy.Frame, error) {
	return strategy.Frame{Width: 100, Height: 50, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/png", Bytes: []byte{0x89, 'P', 'N', 'G'}}, nil
}

func TestWorkspaceControlUsesOptionalInterfacesNotConcreteAdapters(t *testing.T) {
	adapter := &workspaceOnlyAdapter{
		Strategy: fakes.New("future-workspace", strategy.StatusAvailable, strategy.CapScreenshot),
		display:  strategy.WorkspaceDisplay{Width: 100, Height: 50, Rotation: "0"},
	}
	require.NoError(t, requireDeviceTargetScreen(t.Context(), adapter, false))
	require.NoError(t, requireDeviceTargetScreen(t.Context(), adapter, true))
	display, err := readNativeDeviceTargetDisplay(t.Context(), adapter, true)
	require.NoError(t, err)
	require.Equal(t, adapter.display, display)

	var contract strategy.Strategy = adapter
	_, scoped := contract.(strategy.WorkspaceScoper)
	require.True(t, scoped)
	_, live := contract.(strategy.WorkspaceLiveCapturer)
	require.True(t, live)
}
