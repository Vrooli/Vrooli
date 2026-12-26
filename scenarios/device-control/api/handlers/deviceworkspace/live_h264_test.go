package deviceworkspace

import (
	"context"
	"encoding/binary"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
)

func TestH264StreamWritesBoundedPictureRecords(t *testing.T) {
	timestamp := time.Unix(1700000000, 123000)
	hub := Viewers{streams: make(map[string]*workspaceFrameCapture), produceH264: func(_ context.Context, _ string, publish func(androidadb.WorkspaceH264Picture) error) error {
		return publish(androidadb.WorkspaceH264Picture{AnnexB: []byte{0, 0, 0, 1, 0x65}, Keyframe: true, ReceivedAt: timestamp, Width: 1080, Height: 2270})
	}}
	w := httptest.NewRecorder()
	hub.ServeH264(w, httptest.NewRequest("GET", "/", nil), "phone")
	data := w.Body.Bytes()
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/vnd.vrooli.h264-pictures" || len(data) != 26 || binary.BigEndian.Uint32(data[:4]) != 5 || data[4] != 1 || binary.BigEndian.Uint64(data[5:13]) != uint64(timestamp.UnixMicro()) || binary.BigEndian.Uint32(data[13:17]) != 1080 || binary.BigEndian.Uint32(data[17:21]) != 2270 {
		t.Fatalf("code=%d type=%s body=%x", w.Code, w.Header().Get("Content-Type"), data)
	}
	if hub.encoded["phone"] {
		t.Fatal("encoder admission was not released")
	}
}

func TestH264StreamDoesNotShareTargetWithJPEG(t *testing.T) {
	hub := Viewers{streams: map[string]*workspaceFrameCapture{"phone": {}}, produceH264: func(context.Context, string, func(androidadb.WorkspaceH264Picture) error) error {
		t.Fatal("unexpected capture")
		return nil
	}}
	w := httptest.NewRecorder()
	hub.ServeH264(w, httptest.NewRequest("GET", "/", nil), "phone")
	if w.Code != 503 {
		t.Fatalf("status=%d", w.Code)
	}
	hub.encoded = map[string]bool{"other": true}
	if _, _, _, err := hub.subscribe("other", nil); err == nil {
		t.Fatal("JPEG admitted during H264 capture")
	}
}

func TestH264IdleHeartbeatFollowsTheFirstPicture(t *testing.T) {
	for _, started := range []bool{false, true} {
		hub := Viewers{streams: map[string]*workspaceFrameCapture{}, produceH264: func(ctx context.Context, id string, send func(androidadb.WorkspaceH264Picture) error) error {
			if started {
				if err := send(androidadb.WorkspaceH264Picture{AnnexB: []byte{0x65}, Keyframe: true, ReceivedAt: time.Now(), Width: 320, Height: 640}); err != nil {
					return err
				}
			}
			return send(androidadb.WorkspaceH264Picture{Heartbeat: true})
		}}
		w := httptest.NewRecorder()
		hub.ServeH264(w, httptest.NewRequest("GET", "/", nil), "guest")
		if !started {
			if w.Code != 503 {
				t.Fatalf("heartbeat opened an empty stream: HTTP %d", w.Code)
			}
			continue
		}
		if w.Code != 200 || len(w.Body.Bytes()) != 43 || binary.BigEndian.Uint32(w.Body.Bytes()[22:]) != 0 {
			t.Fatalf("invalid heartbeat record: %x", w.Body.Bytes())
		}
	}
}

// A viewer that gives up on H.264 asks for JPEG while the device is still
// closing that encoder. The JPEG stream waits for it instead of refusing.
func TestJPEGViewerWaitsForTheH264EncoderItReplaces(t *testing.T) {
	hub := Viewers{streams: map[string]*workspaceFrameCapture{}, encoded: map[string]bool{"phone": true},
		produce: func(ctx context.Context, _ string, publish func(strategy.Frame)) error {
			time.Sleep(20 * time.Millisecond)
			publish(strategy.Frame{Bytes: []byte("jpeg"), Width: 2, Height: 3, Timestamp: time.Now()})
			<-ctx.Done()
			return nil
		}}
	go func() {
		time.Sleep(120 * time.Millisecond)
		hub.mu.Lock()
		delete(hub.encoded, "phone")
		hub.mu.Unlock()
	}()
	watching, leave := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer leave()
	w := httptest.NewRecorder()
	hub.ServeFrames(w, httptest.NewRequest("GET", "/", nil).WithContext(watching), "phone")
	if w.Code != 200 || w.Body.Len() == 0 {
		t.Fatalf("JPEG viewer was refused during the handover: HTTP %d", w.Code)
	}
	// An encoder another viewer is still using is not waited on past the bound.
	hub.encoded = map[string]bool{"phone": true}
	started := time.Now()
	w = httptest.NewRecorder()
	hub.ServeFrames(w, httptest.NewRequest("GET", "/", nil), "phone")
	if waited := time.Since(started); w.Code != 503 || waited < encoderHandover || waited > encoderHandover+time.Second {
		t.Fatalf("HTTP %d after %s", w.Code, waited)
	}
}
