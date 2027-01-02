package androidadb

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestGuestVideoDeliversCompleteIdleAndPredictedPictures(t *testing.T) {
	data := []byte{'A', 'V', 'C', '1', 1, 64, 2, 128, 1}
	key := []byte{0, 0, 0, 1, 0x67, 0x42, 0, 0, 0, 1, 0x68, 0xee, 0, 0, 1, 0x65, 0x80}
	next := []byte{0, 0, 1, 0x41, 0x80}
	data = binary.BigEndian.AppendUint32(data, 1<<31|uint32(len(key)))
	data = append(data, key...)
	data = binary.BigEndian.AppendUint32(data, uint32(len(next)))
	data = append(data, next...)
	screen := WorkspaceDisplay{Width: 320, Height: 640, Rotation: "1"}
	var frames []WorkspaceH264Picture
	stopped := errors.New("viewer left")
	err := readGuestVideo(t.Context(), bytes.NewReader(data), screen, func(frame WorkspaceH264Picture) error {
		frames = append(frames, frame)
		if len(frames) == 2 {
			return stopped
		}
		return nil
	})
	require.ErrorIs(t, err, stopped)
	require.Len(t, frames, 2)
	require.True(t, frames[0].Keyframe)
	require.False(t, frames[1].Keyframe)
	require.Equal(t, key, frames[0].AnnexB)
	require.Equal(t, next, frames[1].AnnexB)
	require.Equal(t, 320, frames[0].Width)
	require.Equal(t, 640, frames[0].Height)
	require.False(t, frames[0].ReceivedAt.IsZero())
}

func TestGuestVideoRejectsStaleDisplayInvalidLengthAndClosedViewer(t *testing.T) {
	screen := WorkspaceDisplay{Width: 320, Height: 640, Rotation: "0"}
	data := []byte{'A', 'V', 'C', '1', 1, 64, 2, 128, 0, 0x80, 0, 0, 5, 0, 0, 1, 0x65, 0x80}
	reject := func(WorkspaceH264Picture) error { t.Fatal("published an unverified frame"); return nil }
	for _, index := range []int{0, 4, 7, 8, 9, 10, 12, 14} {
		bad := bytes.Clone(data)
		bad[index] ^= 0x80
		require.ErrorIs(t, readGuestVideo(t.Context(), bytes.NewReader(bad), screen, reject), ErrWorkspaceLiveCaptureUnavailable, index)
	}
	for n := 0; n < len(data); n++ {
		require.ErrorIs(t, readGuestVideo(t.Context(), bytes.NewReader(data[:n]), screen, reject), ErrWorkspaceLiveCaptureUnavailable, n)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, readGuestVideo(ctx, bytes.NewReader(data), screen, reject), context.Canceled)
	physical := NewWithRunner(&scriptedRunner{}, "fake-device")
	require.ErrorIs(t, physical.captureGuestVideo(t.Context(), screen, reject), ErrWorkspaceLiveCaptureUnavailable)
}

func TestGuestVideoStandbyWaitsForViewerAndNeverSharesAProjection(t *testing.T) {
	const id = "emulator-avd-0123456789abcdef0123456789abcdef"
	const home = "/tmp/agent-avd-fixture"
	base := NewIsolatedGuest("40561", home, "emulator-5586")
	guest := runnerGuest(base.runner)
	require.True(t, guest.bind("agent-avd-fixture", home+"/agent-avd-fixture.avd", id, "2"))
	adapter, err := base.ForDevice(id).(*Adapter).ForWorkspaceOperation(t.Context())
	require.NoError(t, err)
	require.Equal(t, guest, adapter.pinnedGuest())
	testPipe := func() (*workspaceInputWire, net.Conn, chan struct{}) {
		host, peer := net.Pipe()
		t.Cleanup(func() { _ = host.Close(); _ = peer.Close() })
		require.NoError(t, host.SetDeadline(time.Now().Add(3*time.Second)))
		require.NoError(t, peer.SetDeadline(time.Now().Add(3*time.Second)))
		done := make(chan struct{})
		cancel := func() { _ = host.Close() }
		return &workspaceInputWire{stdin: host, stdout: host, done: done, cancel: cancel}, peer, done
	}
	control, _, controlDone := testPipe()
	video, output, videoDone := testPipe()
	close(controlDone)
	guest.display.wire, guest.display.video = control, video
	defer base.CloseGuestDisplay()
	ticket := make(chan error, 1)
	display := WorkspaceDisplay{Width: 320, Height: 640, Rotation: "0"}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.Error(t, adapter.captureGuestVideo(ctx, display, nil))
	require.False(t, guest.display.watching)
	stop := errors.New("one picture was enough")
	go func() {
		ticket <- adapter.captureGuestVideo(t.Context(), display, func(frame WorkspaceH264Picture) error {
			if frame.Keyframe {
				return stop
			}
			return errors.New("missing initial keyframe")
		})
	}()
	var command [1]byte
	_, err = io.ReadFull(output, command[:])
	require.NoError(t, err)
	require.Equal(t, byte('V'), command[0])
	require.ErrorIs(t, adapter.captureGuestVideo(t.Context(), display, nil), ErrWorkspaceLiveCaptureUnavailable)
	close(videoDone)
	_, err = output.Write([]byte{'A', 'V', 'C', '1', 1, 64, 2, 128, 0, 0x80, 0, 0, 5, 0, 0, 1, 0x65, 0x80})
	require.NoError(t, err)
	require.ErrorIs(t, <-ticket, stop)
	_, err = output.Read(command[:])
	require.ErrorIs(t, err, io.EOF)
	require.False(t, guest.display.watching)
	require.Nil(t, guest.display.video)
}
