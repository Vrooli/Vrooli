package browsertargets

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// A stream rechecks the same grant after the driver produces each frame. It
// must not keep sending frames merely because the first one was authorized.
type revokeAfterFrame struct {
	*httptest.ResponseRecorder
	withdraw func()
}

func (r *revokeAfterFrame) Flush() {
	r.ResponseRecorder.Flush()
	if r.withdraw != nil {
		r.withdraw()
		r.withdraw = nil
	}
}

func TestBrowserbaseGrantWithdrawnSinceLastFrame(t *testing.T) { // [REQ:DVC-HOSTED]
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	root := t.TempDir()
	store, err := credentialauthority.OpenEncryptedFile(filepath.Join(root, "fixture-store"), uuid.NewString())
	require.NoError(t, err)
	id, err := credentialauthority.ParseIdentity("vrooli/fixture")
	require.NoError(t, err)
	require.NoError(t, store.Put(id, "api-key", "fixture"))
	version, err := store.ActiveReferenceVersion(id, "api-key")
	require.NoError(t, err)
	authorized := func(context.Context) bool {
		active, err := store.ActiveReferenceVersion(id, "api-key")
		return err == nil && active == version
	}
	svc, browsers := newTestService(t, root)
	releases := 0
	launch := func(key string) Target {
		offer := &hostedProvider{generation: "fixture", current: authorized, purchase: func(context.Context) (*allocation, error) {
			return &allocation{endpoint: "wss://connect.browserbase.com/?fixture", until: time.Now().Add(time.Minute), release: func(context.Context) error { releases++; return nil }}, nil
		}}
		target, err := svc.createTarget(ctx, ownerA, createRequest{Name: "Cloud"}, key, offer)
		require.NoError(t, err)
		return target
	}
	target := launch("stream")
	state := svc.lookup(ownerA, target.ID)
	stream := streamedFrameBrowser{browser: state.browser, frames: new(bytes.Buffer)}
	state.browser = stream
	execution, leaseID := stream.OwnerIdentity()
	source := driver.FrameSource{StreamKind: "recording", SessionID: stream.ID(), ExecutionID: execution, LeaseID: leaseID, PageID: stream.InitialDriverPageID()}
	header, err := json.Marshal(map[string]any{"version": 1, "source": source, "page_url": "about:blank", "captured_at": time.Now(), "viewport_width": 1280, "viewport_height": 720})
	require.NoError(t, err)
	for range 2 {
		jpeg := []byte{0xff, 0xd8, 0xff, 0xd9}
		require.NoError(t, binary.Write(stream.frames, binary.BigEndian, uint32(4+len(header)+len(jpeg))))
		require.NoError(t, binary.Write(stream.frames, binary.BigEndian, uint32(len(header))))
		stream.frames.Write(header)
		stream.frames.Write(jpeg)
	}
	w := &revokeAfterFrame{ResponseRecorder: httptest.NewRecorder(), withdraw: func() {
		require.NoError(t, store.Delete(id, "api-key"))
	}}
	svc.ServeFrameStream(w, httptest.NewRequestWithContext(ctx, http.MethodGet, "/frame-stream", nil), ownerA, target.ID)
	require.True(t, w.Flushed)
	require.Len(t, w.Body.Bytes(), 16, "a second valid JPEG was buffered before withdrawal")
	require.True(t, (*browsers)[0].missing)
	require.Equal(t, 1, releases)

	require.NoError(t, store.Put(id, "api-key", "second"))
	version, err = store.ActiveReferenceVersion(id, "api-key")
	require.NoError(t, err)
	target = launch("single")
	state = svc.lookup(ownerA, target.ID)
	blocked := &blockingFrameBrowser{browser: state.browser, captured: make(chan struct{}), proceed: make(chan struct{})}
	state.browser = blocked
	type result struct {
		frame *driver.GetFrameResponse
		err   error
	}
	done := make(chan result, 1)
	go func() { frame, err := svc.Frame(ctx, ownerA, target.ID); done <- result{frame, err} }()
	select {
	case <-blocked.captured:
	case <-ctx.Done():
		t.Fatal("no driver frame")
	}
	require.NoError(t, store.Put(id, "api-key", "replacement"))
	close(blocked.proceed)
	select {
	case response := <-done:
		require.ErrorIs(t, response.err, ErrOffline)
		require.Nil(t, response.frame)
	case <-ctx.Done():
		t.Fatal("capture did not stop")
	}
	require.True(t, (*browsers)[1].missing)
	require.Equal(t, 2, releases)
}
