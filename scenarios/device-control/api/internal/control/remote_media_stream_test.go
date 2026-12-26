package control

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/mediabundle"
)

type fakeRemoteMediaConnection struct {
	mu     sync.Mutex
	reader *bytes.Reader
	closed bool
	code   string
	reason string
}

func (c *fakeRemoteMediaConnection) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func (c *fakeRemoteMediaConnection) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

func (c *fakeRemoteMediaConnection) TerminalStatus() (string, string) {
	return c.code, c.reason
}

func (c *fakeRemoteMediaConnection) wasClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

type fakeRemoteMediaStream struct {
	mu      sync.Mutex
	request RemoteMediaStreamRequest
	opened  int
	conn    *fakeRemoteMediaConnection
	openErr error
}

func (s *fakeRemoteMediaStream) Open(_ context.Context, req RemoteMediaStreamRequest) (RemoteMediaStreamConnection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.request = req
	s.opened++
	if s.openErr != nil {
		return nil, s.openErr
	}
	return s.conn, nil
}

func mediaStreamBytes(t *testing.T, bundles ...mediabundle.Bundle) []byte {
	t.Helper()
	var out bytes.Buffer
	for _, bundle := range bundles {
		if err := mediabundle.WriteRecord(&out, bundle); err != nil {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

func TestPersistentRemoteMediaStreamPublishesFramesWithoutDispatch(t *testing.T) {
	service, dispatcher, leases, _ := remoteFramesService(t)
	payload := fixturePNG(t, 2, 2)
	stream := &fakeRemoteMediaStream{conn: &fakeRemoteMediaConnection{reader: bytes.NewReader(mediaStreamBytes(t,
		mediabundle.Bundle{
			SessionID: "stream-1", Mode: mediabundle.ModeFrames, Status: mediabundle.StatusFrames, NextSeq: 1,
			Frames: []mediabundle.Frame{{Seq: 1, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: payload}},
		},
		mediabundle.Bundle{
			SessionID: "stream-1", Mode: mediabundle.ModeFrames, Status: mediabundle.StatusFrames, NextSeq: 2,
			Frames: []mediabundle.Frame{{Seq: 2, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: payload}},
		},
	))}}
	service.SetRemoteMediaStream(stream)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var frames []strategy.Frame
	err := service.WatchDeviceTargetFrames(ctx, "remote-tv", func(frame strategy.Frame) {
		frames = append(frames, frame)
		if len(frames) == 2 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || len(frames) != 2 {
		t.Fatalf("watch err=%v frames=%d", err, len(frames))
	}
	if len(dispatcher.calls) != 0 {
		t.Fatalf("persistent stream unexpectedly dispatched bounded media jobs: %+v", dispatcher.calls)
	}
	stream.mu.Lock()
	req := stream.request
	stream.mu.Unlock()
	if stream.opened != 1 || req.Mode != mediabundle.ModeFrames || req.DeviceIdentity != "serial-1" ||
		req.NodeID != "mac-mini" || req.Actor != "device-viewer@mac-mini" || req.LeaseToken == "" || req.LeaseID == "" {
		t.Fatalf("stream request = %+v opened=%d", req, stream.opened)
	}
	if !stream.conn.wasClosed() {
		t.Fatal("persistent stream was not closed after viewer exit")
	}
	if len(leases.held) != 1 || len(leases.released) != 1 {
		t.Fatalf("Bridge reach held=%v released=%v", leases.held, leases.released)
	}
}

func TestPersistentRemoteMediaStreamPublishesH264KeyframeAndInter(t *testing.T) {
	service, dispatcher, _, _ := remoteFramesService(t)
	stream := &fakeRemoteMediaStream{conn: &fakeRemoteMediaConnection{reader: bytes.NewReader(mediaStreamBytes(t,
		mediabundle.Bundle{
			SessionID: "h264-stream", Mode: mediabundle.ModeH264, Status: mediabundle.StatusPictures, NextSeq: 2,
			Pictures: []mediabundle.Picture{
				{Seq: 1, Keyframe: true, Width: 4, Height: 4, CapturedAt: time.Now().UTC(), AnnexB: []byte{0, 0, 0, 1, 0x65}},
				{Seq: 2, Width: 4, Height: 4, CapturedAt: time.Now().UTC(), AnnexB: []byte{0, 0, 0, 1, 0x41}},
			},
		},
	))}}
	service.SetRemoteMediaStream(stream)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var pictures []strategy.WorkspaceH264Picture
	err := service.WatchDeviceTargetH264Pictures(ctx, "remote-tv", func(picture strategy.WorkspaceH264Picture) error {
		pictures = append(pictures, picture)
		if len(pictures) == 2 {
			cancel()
		}
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(pictures) != 2 || !pictures[0].Keyframe || pictures[1].Keyframe {
		t.Fatalf("watch err=%v pictures=%+v", err, pictures)
	}
	if len(dispatcher.calls) != 0 {
		t.Fatalf("persistent H.264 stream dispatched bounded jobs: %+v", dispatcher.calls)
	}
}

func TestPersistentRemoteMediaStreamFallsBackWhenNodeLacksAdapter(t *testing.T) {
	service, dispatcher, _, artifacts := remoteFramesService(t)
	payload := fixturePNG(t, 2, 2)
	stream := &fakeRemoteMediaStream{
		conn: &fakeRemoteMediaConnection{reader: bytes.NewReader(nil), code: "device_media_unavailable", reason: "node agent has no device media adapter"},
	}
	service.SetRemoteMediaStream(stream)
	artifact := mediaBundleArtifact(t, mediabundle.Bundle{
		SessionID: "fallback-1", Mode: mediabundle.ModeFrames, Status: mediabundle.StatusFrames, NextSeq: 1,
		Frames: []mediabundle.Frame{{Seq: 1, Width: 2, Height: 2, MediaType: "image/png", CapturedAt: time.Now().UTC(), Bytes: payload}},
	})
	dispatcher.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "device media-open":
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: `{"session_id":"fallback-1","device_id":"remote-tv","mode":"frames"}`}
		case "device media-pull":
			artifacts.art = FleetArtifact{RunID: "pull", Name: "media.bin", Data: artifact}
			return FleetRun{ID: "pull", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/pull/media.bin"}}
		case "device media-close":
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var frames int
	err := service.WatchDeviceTargetFrames(ctx, "remote-tv", func(frame strategy.Frame) {
		frames++
		cancel()
	})
	if !errors.Is(err, context.Canceled) || frames != 1 {
		t.Fatalf("fallback watch err=%v frames=%d", err, frames)
	}
	var verbs []string
	for _, call := range dispatcher.calls {
		verbs = append(verbs, call.Verb)
	}
	joined := strings.Join(verbs, ",")
	if !strings.Contains(joined, "device media-open") || !strings.Contains(joined, "device media-pull") || !strings.Contains(joined, "device media-close") {
		t.Fatalf("fallback verbs = %v", verbs)
	}
}
