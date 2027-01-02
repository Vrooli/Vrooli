package control

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

type mediaDeviceFixture struct{ *fakes.Strategy }

func (f *mediaDeviceFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{ID: "android-media-1", Serial: "MEDIA1234", Endpoint: "emulator-1", Model: "Fixture phone", StrategyID: f.ID(), Transport: "emulator", Health: strategy.StatusAvailable, ObservedAt: time.Now()}}, nil
}
func (f *mediaDeviceFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
}
func (f *mediaDeviceFixture) ScopeWorkspace(context.Context) (strategy.Strategy, error) {
	return f, nil
}
func (f *mediaDeviceFixture) ReadWorkspaceDisplay(context.Context) (strategy.WorkspaceDisplay, error) {
	return strategy.WorkspaceDisplay{Width: 2, Height: 2, Rotation: "0"}, nil
}
func (f *mediaDeviceFixture) ReadWorkspaceTVDisplay(context.Context) (strategy.WorkspaceDisplay, error) {
	return strategy.WorkspaceDisplay{Width: 2, Height: 2, Rotation: "0"}, nil
}
func (f *mediaDeviceFixture) Observe(context.Context) (strategy.Frame, error) {
	return strategy.Frame{Width: 2, Height: 2, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/png", Bytes: pngBytes()}, nil
}
func pngBytes() []byte {
	var out bytes.Buffer
	_ = png.Encode(&out, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	return out.Bytes()
}
func (f *mediaDeviceFixture) CaptureWorkspaceLive(ctx context.Context, _ strategy.WorkspaceDisplay, _ bool, publish func(strategy.Frame)) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			publish(strategy.Frame{Width: 2, Height: 2, Scale: 1, Timestamp: time.Now().UTC(), MediaType: "image/png", Bytes: pngBytes()})
		}
	}
}
func (f *mediaDeviceFixture) CaptureWorkspaceH264Pictures(ctx context.Context, _ strategy.WorkspaceDisplay, publish func(strategy.WorkspaceH264Picture) error) error {
	if err := publish(strategy.WorkspaceH264Picture{AnnexB: []byte{0, 0, 0, 1, 0x67}, Keyframe: true, ReceivedAt: time.Now().UTC(), Width: 2, Height: 2}); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestRoutedMediaHandlersOpenPullAndClose(t *testing.T) {
	fixture := &mediaDeviceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)}
	service := internal.New(strategyregistry.New(fixture))
	t.Cleanup(func() { _ = service.QuiesceObservers(context.Background()) })
	ctx := t.Context()
	rows := service.Devices(ctx)
	require.Len(t, rows, 1)
	lease, err := service.AcquireObservationContext(ctx, rows[0].ID, "viewer", time.Minute)
	require.NoError(t, err)
	router := mux.NewRouter()
	Module(service).Mount(router)
	post := func(path string, body any) *httptest.ResponseRecorder {
		encoded, err := json.Marshal(body)
		require.NoError(t, err)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded)))
		return response
	}
	open := post("/api/v1/devices/"+rows[0].ID+"/media-sessions", map[string]any{
		"actor": "viewer", "lease_token": lease.LeaseToken, "mode": "frames",
	})
	require.Equal(t, http.StatusOK, open.Code, open.Body.String())
	var info struct {
		SessionID string `json:"session_id"`
		Mode      string `json:"mode"`
	}
	require.NoError(t, json.Unmarshal(open.Body.Bytes(), &info))
	require.NotEmpty(t, info.SessionID)
	require.Equal(t, "frames", info.Mode)

	pull := post("/api/v1/devices/"+rows[0].ID+"/media-sessions/"+info.SessionID+"/pull", map[string]any{
		"actor": "viewer", "lease_token": lease.LeaseToken, "after": 0, "max_ms": 1000,
	})
	require.Equal(t, http.StatusOK, pull.Code, pull.Body.String())
	require.Equal(t, "application/vnd.vrooli.media-bundle", pull.Header().Get("Content-Type"))
	bundle, err := mediabundle.Read(bytes.NewReader(pull.Body.Bytes()))
	require.NoError(t, err)
	require.Equal(t, mediabundle.StatusFrames, bundle.Status)
	require.Len(t, bundle.Frames, 1)

	closeResp := post("/api/v1/devices/"+rows[0].ID+"/media-sessions/"+info.SessionID+"/close", map[string]any{
		"actor": "viewer", "lease_token": lease.LeaseToken,
	})
	require.Equal(t, http.StatusOK, closeResp.Code, closeResp.Body.String())
	missing := post("/api/v1/devices/"+rows[0].ID+"/media-sessions/"+info.SessionID+"/pull", map[string]any{
		"actor": "viewer", "lease_token": lease.LeaseToken, "after": bundle.NextSeq, "max_ms": 100,
	})
	require.NotEqual(t, http.StatusOK, missing.Code)

	bad := post("/api/v1/devices/"+rows[0].ID+"/media-sessions", map[string]any{"mode": "frames", "unknown": true})
	require.Equal(t, http.StatusBadRequest, bad.Code)
}
