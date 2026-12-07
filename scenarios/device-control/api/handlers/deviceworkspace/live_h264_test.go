package deviceworkspace

import (
	"context"
	"encoding/binary"
	"net/http/httptest"
	"testing"
	"time"

	"device-control/strategy/androidadb"
)

func TestH264StreamWritesBoundedPictureRecords(t *testing.T) {
	timestamp := time.Unix(1700000000, 123000)
	hub := workspaceFrameHub{streams: make(map[string]*workspaceFrameCapture), produceH264: func(_ context.Context, _ string, publish func(androidadb.WorkspaceH264Picture) error) error {
		return publish(androidadb.WorkspaceH264Picture{AnnexB: []byte{0, 0, 0, 1, 0x65}, Keyframe: true, ReceivedAt: timestamp, Width: 1080, Height: 2270})
	}}
	w := httptest.NewRecorder()
	hub.serveH264(w, httptest.NewRequest("GET", "/", nil), "", "phone", "")
	data := w.Body.Bytes()
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/vnd.vrooli.h264-pictures" || len(data) != 26 || binary.BigEndian.Uint32(data[:4]) != 5 || data[4] != 1 || binary.BigEndian.Uint64(data[5:13]) != uint64(timestamp.UnixMicro()) || binary.BigEndian.Uint32(data[13:17]) != 1080 || binary.BigEndian.Uint32(data[17:21]) != 2270 {
		t.Fatalf("code=%d type=%s body=%x", w.Code, w.Header().Get("Content-Type"), data)
	}
	if hub.encoded["phone"] {
		t.Fatal("encoder admission was not released")
	}
}

func TestH264StreamDoesNotShareTargetWithJPEG(t *testing.T) {
	hub := workspaceFrameHub{streams: map[string]*workspaceFrameCapture{"phone": {}}, produceH264: func(context.Context, string, func(androidadb.WorkspaceH264Picture) error) error {
		t.Fatal("unexpected capture")
		return nil
	}}
	w := httptest.NewRecorder()
	hub.serveH264(w, httptest.NewRequest("GET", "/", nil), "", "phone", "")
	if w.Code != 503 {
		t.Fatalf("status=%d", w.Code)
	}
	hub.encoded = map[string]bool{"other": true}
	if _, _, _, err := hub.subscribe("other"); err == nil {
		t.Fatal("JPEG admitted during H264 capture")
	}
}
