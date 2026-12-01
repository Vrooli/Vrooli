package technique

import (
	"os/exec"
	"reflect"
	"runtime"
)

// ChildPeakRSSBytes reads the peak resident set size reported by wait4 for
// this exact completed child. Linux and BSD report Maxrss in KiB; Darwin reports
// bytes. Runners without a supported per-child wait result remain unavailable.
func ChildPeakRSSBytes(cmd *exec.Cmd) (int64, bool) {
	if cmd == nil || cmd.ProcessState == nil {
		return 0, false
	}
	usage := reflect.ValueOf(cmd.ProcessState.SysUsage())
	if !usage.IsValid() {
		return 0, false
	}
	if usage.Kind() == reflect.Pointer {
		if usage.IsNil() {
			return 0, false
		}
		usage = usage.Elem()
	}
	if usage.Kind() != reflect.Struct {
		return 0, false
	}
	field := usage.FieldByName("Maxrss")
	if !field.IsValid() {
		return 0, false
	}
	var maxRSS int64
	switch field.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		maxRSS = field.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v := field.Uint()
		if v > uint64(^uint64(0)>>1) {
			return 0, false
		}
		maxRSS = int64(v)
	default:
		return 0, false
	}
	if maxRSS <= 0 {
		return 0, false
	}
	switch runtime.GOOS {
	case "darwin": // ru_maxrss is already bytes on macOS.
	case "linux", "freebsd", "openbsd", "netbsd", "dragonfly":
		if maxRSS > int64(^uint64(0)>>1)/1024 {
			return 0, false
		}
		maxRSS *= 1024
	default:
		return 0, false
	}
	return maxRSS, true
}
