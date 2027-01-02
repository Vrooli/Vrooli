package androidadb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidinput"
)

// Android runtime startup can take longer than encoding the first picture.
// Keep one capture-inactive child alongside the verified guest display pipe.
// It reuses that pipe's read-only archive, rechecking its digest before exec.
// No projection or codec is created until this exact viewer sends 'V'.
// d.mu must be held here and through selection of the active viewer.
func (d *guestDisplay) prepareVideo(a *Adapter) {
	if d.closed || d.wire == nil || d.wire.archive == "" || a.pinnedGuest() == nil {
		return
	}
	remote := d.wire.archive
	command := fmt.Sprintf(`sum=$(sha256sum %s) && [ "${sum%%%% *}" = "%x" ] && CLASSPATH=%s exec app_process /system/bin GuestDisplay video`, remote, sha256.Sum256(androidinput.BridgeJar()), remote)
	d.video, _ = a.startWorkspaceProcess(command, nil)
}

func (d *guestDisplay) claimVideo(a *Adapter) *workspaceInputWire {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.watching || d.closed || d.wire == nil {
		return nil
	}
	if d.video != nil {
		select {
		case <-d.video.done:
			_ = d.video.Close()
			d.video = nil
		default:
		}
	}
	if d.video == nil {
		d.prepareVideo(a)
	}
	d.watching = d.video != nil
	return d.video
}

func (d *guestDisplay) releaseVideo(a *Adapter, wire *workspaceInputWire) {
	_ = wire.Close()
	d.mu.Lock()
	defer d.mu.Unlock()
	if wire == d.video {
		d.video, d.watching = nil, false
		d.prepareVideo(a)
	}
}

// Unlike screenrecord's raw byte stream, MediaCodec supplies a complete
// picture immediately, even when the launcher is stationary. If this encoder
// is unavailable the viewer can retry using the regular framed JPEG source.
func (a *Adapter) captureGuestVideo(ctx context.Context, display WorkspaceDisplay, publish func(WorkspaceH264Picture) error) error {
	guest := a.pinnedGuest()
	if guest == nil || ctx.Err() != nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	wire := guest.display.claimVideo(a)
	if wire == nil {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	defer guest.display.releaseVideo(a, wire)
	stop := context.AfterFunc(ctx, func() {
		_ = wire.stdin.Close()
		_ = wire.stdout.Close()
	})
	defer stop()
	if n, err := wire.Write([]byte{'V'}); err != nil || n != 1 {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	return readGuestVideo(ctx, wire, display, publish)
}

func readGuestVideo(ctx context.Context, input io.Reader, display WorkspaceDisplay, publish func(WorkspaceH264Picture) error) error {
	var header [9]byte
	if _, err := io.ReadFull(input, header[:]); err != nil || string(header[:4]) != "AVC1" ||
		int(binary.BigEndian.Uint16(header[4:6])) != display.Width ||
		int(binary.BigEndian.Uint16(header[6:8])) != display.Height ||
		header[8] > 3 || display.Rotation != string('0'+header[8]) {
		return ErrWorkspaceLiveCaptureUnavailable
	}
	for first := true; ; first = false {
		if _, err := io.ReadFull(input, header[:4]); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return ErrWorkspaceLiveCaptureUnavailable
		}
		word := binary.BigEndian.Uint32(header[:4])
		key := word>>31 != 0
		size := word & 0x7fffffff
		if size < 5 || size > 8<<20 || (first && !key) {
			return ErrWorkspaceLiveCaptureUnavailable
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(input, data); err != nil ||
			(!bytes.HasPrefix(data, []byte{0, 0, 0, 1}) && !bytes.HasPrefix(data, []byte{0, 0, 1})) {
			return ErrWorkspaceLiveCaptureUnavailable
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := publish(WorkspaceH264Picture{AnnexB: data, Keyframe: key, ReceivedAt: time.Now().UTC(), Width: display.Width, Height: display.Height}); err != nil {
			return err
		}
	}
}
