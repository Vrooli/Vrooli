package androidadb

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

type coordinatedCaptureProbe struct {
	base            *scriptedRunner
	recorderStarted chan struct{}
	once            sync.Once
	frame           []byte
}

func (r *coordinatedCaptureProbe) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := strings.Join(args, " ")
	if strings.Contains(command, "exec-out screencap -p") {
		select {
		case <-r.recorderStarted:
			return r.frame, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if strings.Contains(command, "shell screenrecord --help") {
		r.once.Do(func() { close(r.recorderStarted) })
		return []byte("screenrecord"), nil
	}
	return r.base.Run(ctx, name, args...)
}

func TestDescribeProbesRecorderWhileScreenshotIsSlow(t *testing.T) {
	var frame bytes.Buffer
	if err := png.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	runner := &coordinatedCaptureProbe{base: &scriptedRunner{responses: map[string][]byte{"adb devices -l": []byte("List of devices attached\nserial\tdevice\n")}}, recorderStarted: make(chan struct{}), frame: frame.Bytes()}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	declaration, err := NewWithRunner(runner, "serial").Describe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if declaration.Capabilities[strategy.CapScreenshot].Status != strategy.StatusAvailable || declaration.Capabilities[strategy.CapNativeRecording].Status != strategy.StatusAvailable {
		t.Fatalf("capture capabilities: screenshot=%+v recorder=%+v", declaration.Capabilities[strategy.CapScreenshot], declaration.Capabilities[strategy.CapNativeRecording])
	}
}
