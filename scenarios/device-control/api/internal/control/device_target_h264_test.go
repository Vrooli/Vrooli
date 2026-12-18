package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
)

func TestGuardWorkspaceH264FencesInvalidState(t *testing.T) {
	now := time.Now()
	valid := androidadb.WorkspaceH264Picture{AnnexB: []byte{0, 0, 0, 1, 0x65}, Keyframe: true, ReceivedAt: now}
	for _, tc := range []struct {
		name    string
		picture androidadb.WorkspaceH264Picture
		guard   bool
	}{
		{"locked or changed", valid, false},
		{"stale", androidadb.WorkspaceH264Picture{AnnexB: valid.AnnexB, Keyframe: true, ReceivedAt: now.Add(-time.Second)}, true},
		{"missing keyframe", androidadb.WorkspaceH264Picture{AnnexB: valid.AnnexB, ReceivedAt: now}, true},
		{"missing bytes", androidadb.WorkspaceH264Picture{Keyframe: true, ReceivedAt: now}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			published := false
			err := guardWorkspaceH264(context.Background(), func(_ context.Context, deliver func(androidadb.WorkspaceH264Picture) error) error {
				return deliver(tc.picture)
			}, func() bool { return tc.guard }, func(androidadb.WorkspaceH264Picture) error { published = true; return nil })
			if !errors.Is(err, ErrDeviceTargetUnavailable) || published {
				t.Fatalf("err=%v published=%v", err, published)
			}
		})
	}
}

func TestGuardWorkspaceH264StopsOnPublisherFailure(t *testing.T) {
	want := errors.New("disconnected")
	err := guardWorkspaceH264(context.Background(), func(_ context.Context, deliver func(androidadb.WorkspaceH264Picture) error) error {
		return deliver(androidadb.WorkspaceH264Picture{AnnexB: []byte{1}, Keyframe: true, ReceivedAt: time.Now()})
	}, func() bool { return true }, func(androidadb.WorkspaceH264Picture) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("got %v", err)
	}
}

func TestGuardWorkspaceH264ReportsCancellationDuringGuard(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	err := guardWorkspaceH264(ctx, func(_ context.Context, deliver func(androidadb.WorkspaceH264Picture) error) error {
		return deliver(androidadb.WorkspaceH264Picture{AnnexB: []byte{1}, Keyframe: true, ReceivedAt: time.Now()})
	}, func() bool { cancel(); return false }, func(androidadb.WorkspaceH264Picture) error { t.Fatal("published after cancellation"); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestGuardWorkspaceH264BatchesInOrderAndStopsAfterGuardFailure(t *testing.T) {
	produced := make(chan struct{})
	checks, published := 0, 0
	err := guardWorkspaceH264(context.Background(), func(_ context.Context, deliver func(androidadb.WorkspaceH264Picture) error) error {
		for i := 0; i < 9; i++ {
			if err := deliver(androidadb.WorkspaceH264Picture{AnnexB: []byte{byte(i + 1)}, Keyframe: i == 0, ReceivedAt: time.Now()}); err != nil {
				return err
			}
		}
		close(produced)
		return nil
	}, func() bool {
		checks++
		if checks == 1 {
			<-produced
			return true
		}
		return false
	}, func(p androidadb.WorkspaceH264Picture) error {
		if int(p.AnnexB[0]) != published+1 {
			t.Fatalf("out of order: %d after %d", p.AnnexB[0], published)
		}
		published++
		return nil
	})
	if !errors.Is(err, ErrDeviceTargetUnavailable) || checks != 2 || published < 1 || published > 8 {
		t.Fatalf("err=%v checks=%d published=%d", err, checks, published)
	}
}

func TestGuardWorkspaceH264BoundsAnUnresponsiveViewer(t *testing.T) {
	for _, tc := range []struct {
		name            string
		bytes, capacity int
	}{
		{"picture count", 1, 24},
		{"encoded bytes", 4 << 20, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The downstream viewer is stalled. The producer must reject
			// pressure instead of accumulating work or dropping a prediction.
			viewer := make(chan struct{})
			pressure := make(chan struct{})
			accepted := 0
			frame := make([]byte, tc.bytes)
			capture := func(ctx context.Context, deliver func(androidadb.WorkspaceH264Picture) error) error {
				defer close(pressure)
				if err := deliver(androidadb.WorkspaceH264Picture{AnnexB: frame, Keyframe: true, ReceivedAt: time.Now()}); err != nil {
					return err
				}
				<-viewer
				for i := 0; i <= tc.capacity; i++ {
					if err := deliver(androidadb.WorkspaceH264Picture{AnnexB: frame, ReceivedAt: time.Now()}); err != nil {
						return err
					}
					accepted++
				}
				return nil
			}
			err := guardWorkspaceH264(t.Context(), capture, func() bool { return true }, func(pic androidadb.WorkspaceH264Picture) error {
				if pic.Keyframe {
					close(viewer)
					<-pressure
				}
				return nil
			})
			if !errors.Is(err, ErrDeviceTargetUnavailable) || accepted != tc.capacity {
				t.Fatalf("admitted %d pending pictures, result %v", accepted, err)
			}
		})
	}
}
