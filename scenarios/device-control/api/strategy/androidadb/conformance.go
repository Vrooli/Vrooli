package androidadb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"

	"device-control/strategy"
)

// ConformanceTarget keeps the structural strategy verifier away from the
// selected Android device. Describe normally runs multiple ADB capability
// probes, including screencap; this clone uses a synthetic device and image.
// Runtime readiness and capture remain the responsibility of live inventory
// and explicitly requested operations.
func (a *Adapter) ConformanceTarget() strategy.Strategy {
	clone := *a
	clone.runner = conformanceRunner{serial: a.serial, endpoint: a.endpoint}
	clone.probes = newProbeCache()
	return &clone
}

type conformanceRunner struct {
	serial   string
	endpoint string
}

func (r conformanceRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "adb" {
		return nil, nil
	}
	command := strings.Join(args, " ")
	switch {
	case strings.Contains(command, "devices"):
		selector := strings.TrimSpace(r.serial)
		if r.endpoint != "" {
			selector = strings.TrimSpace(r.endpoint)
		}
		if selector == "" {
			selector = "conformance-device"
		}
		return []byte("List of devices attached\n" + selector + " device\n"), nil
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
