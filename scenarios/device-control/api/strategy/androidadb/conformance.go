package androidadb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const conformanceSerial = "conformance-device"

// Structural checks get fresh registries, capture buffers and a synthetic
// device. They never inherit a live controller, ADB route or recording.
func (*Adapter) ConformanceTarget() strategy.Strategy {
	return newAdapter(conformanceRunner{}, conformanceSerial)
}

type conformanceRunner struct{}

func (conformanceRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "adb" {
		return nil, nil
	}
	command := strings.Join(args, " ")
	switch {
	case strings.Contains(command, "devices"):
		return []byte("List of devices attached\n" + conformanceSerial + " device\n"), nil
	case strings.Contains(command, "exec-out screencap -p"):
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
			return nil, err
		}
		return encoded.Bytes(), nil
	case strings.Contains(command, "getprop sys.boot_completed"):
		return []byte("1\n"), nil
	case strings.Contains(command, "shell input --help"):
		return []byte("Android input usage\n"), nil
	case strings.Contains(command, "getprop ro.build.version.sdk"):
		return []byte("34\n"), nil
	case strings.Contains(command, "getprop ro.build.characteristics"):
		return []byte("phone\n"), nil
	case strings.Contains(command, "getprop service.adb.tcp.port"):
		return []byte("-1\n"), nil
	case strings.Contains(command, "settings get global adb_wifi_enabled"):
		return []byte("0\n"), nil
	default:
		// Unknown probes must fail closed. A permissive empty success would make
		// synthetic structural verification advertise real device readiness.
		return nil, errors.New("probe is not part of the synthetic conformance fixture")
	}
}
