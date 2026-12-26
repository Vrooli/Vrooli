package browsertargets

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

type streamedFrameBrowser struct {
	browser
	frames *bytes.Buffer
}

func (b streamedFrameBrowser) OpenFrameStream(context.Context) (io.ReadCloser, error) {
	return io.NopCloser(b.frames), nil
}

func TestLiveFrameStreamKeepsTheCurrentDocumentAndOwner(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	state := svc.lookup(ownerA, target.ID)
	stream := streamedFrameBrowser{browser: state.browser, frames: new(bytes.Buffer)}
	state.browser = stream
	now := time.Now()
	state.observeURL("https://committed.test/", now)
	execution, leaseID := stream.OwnerIdentity()
	source := driver.FrameSource{
		StreamKind: "recording", SessionID: stream.ID(), ExecutionID: execution,
		LeaseID: leaseID, PageID: stream.InitialDriverPageID(),
	}
	writeDriverFrame := func(address string, capturedAt time.Time, source driver.FrameSource) {
		t.Helper()
		header, err := json.Marshal(map[string]any{
			"version": 1, "source": source, "page_url": address, "captured_at": capturedAt,
			"viewport_width": 1280, "viewport_height": 720,
		})
		require.NoError(t, err)
		jpeg := []byte{0xff, 0xd8, 0xff, 0xd9}
		require.NoError(t, binary.Write(stream.frames, binary.BigEndian, uint32(4+len(header)+len(jpeg))))
		require.NoError(t, binary.Write(stream.frames, binary.BigEndian, uint32(len(header))))
		stream.frames.Write(header)
		stream.frames.Write(jpeg)
	}
	writeDriverFrame("https://previous.test/", now.Add(-time.Second), source)
	writeDriverFrame("https://committed.test/next", now.Add(time.Second), source)
	source.LeaseID = "other-lease"
	writeDriverFrame("https://other.test/", now.Add(time.Second), source)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/targets/"+target.ID.String()+"/frame-stream", nil)
	req.Header.Set(OwnerHeader, ownerA)
	res := httptest.NewRecorder()
	PrivateHandler(svc, nil).ServeHTTP(res, req)
	require.True(t, res.Flushed)
	require.Len(t, res.Body.Bytes(), 16, "only the authorized current JPEG should cross the gateway")
	require.Equal(t, "https://committed.test/next", state.currentURL)
}

type blockingFrameBrowser struct {
	browser
	captured chan struct{}
	proceed  chan struct{}
}

func (b *blockingFrameBrowser) GetFrame(ctx context.Context, query string) (*driver.GetFrameResponse, error) {
	frame, err := b.browser.GetFrame(ctx, query)
	close(b.captured)
	select {
	case <-b.proceed:
		return frame, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestLiveFrameDoesNotBlockInputOrOverwriteNavigation(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	claim, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	state := svc.lookup(ownerA, target.ID)
	blocked := &blockingFrameBrowser{browser: state.browser, captured: make(chan struct{}), proceed: make(chan struct{})}
	state.browser = blocked
	frameDone := make(chan error, 1)
	go func() {
		_, err := svc.Frame(ctx, ownerA, target.ID)
		frameDone <- err
	}()
	select {
	case <-blocked.captured:
	case <-ctx.Done():
		t.Fatal("capture did not start")
	}
	// Input and navigation must complete while the first screenshot is still
	// held by the driver. The response from the prior document must be dropped.
	_, err = svc.Input(ctx, ownerA, target.ID, "", InputEvent{Type: "keyboard", Key: "Enter"})
	require.ErrorIs(t, err, ErrLease)
	_, err = svc.Input(ctx, ownerA, target.ID, claim.LeaseID, InputEvent{Type: "keyboard", Key: "Enter"})
	require.NoError(t, err)
	_, err = svc.Navigate(ctx, ownerA, target.ID, claim.LeaseID, "https://example.test/")
	require.NoError(t, err)
	close(blocked.proceed)
	require.ErrorIs(t, <-frameDone, ErrUnavailable)
	require.Equal(t, "https://example.test/", state.currentURL)
}

func TestLiveFrameConditionalReadRequiresTheTargetOwner(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	target, err := svc.OpenDefault(t.Context(), ownerA)
	require.NoError(t, err)
	handler := PrivateHandler(svc, nil)
	read := func(owner, tag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/browser/targets/"+target.ID.String()+"/frame", nil)
		req.Header.Set(OwnerHeader, owner)
		req.Header.Set("If-None-Match", tag)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	first := read(ownerA, "")
	require.Equal(t, http.StatusOK, first.Code)
	require.NotEmpty(t, first.Body.Bytes())
	tag := first.Header().Get("ETag")
	require.NotEmpty(t, tag)
	second := read(ownerA, tag)
	require.Equal(t, http.StatusNotModified, second.Code)
	require.Equal(t, tag, second.Header().Get("ETag"))
	require.Empty(t, second.Body.Bytes())
	denied := read(ownerB, tag)
	require.Equal(t, http.StatusConflict, denied.Code)
	require.Empty(t, denied.Header().Get("ETag"))
}
