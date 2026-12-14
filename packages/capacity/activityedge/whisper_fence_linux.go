//go:build linux

package activityedge

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
)

// VerifyListener checks that the exact observed worker still owns the unique
// private loopback listen socket. Procfs is scoped to the worker's namespace.
func (o WhisperInferenceOwner) VerifyListener() error {
	for _, expected := range []cliutil.ProcessBinding{o.Owner, o.Bridge, o.Worker} {
		current, err := cliutil.ObserveProcessBinding(expected.PID)
		if err != nil || current != expected {
			return errWhisperWorkerChanged
		}
	}
	base := filepath.Join("/proc", strconv.Itoa(o.Worker.PID))
	table, err := os.ReadFile(filepath.Join(base, "net/tcp"))
	if err != nil {
		return err
	}
	listener := ""
	address := fmt.Sprintf("0100007F:%04X", o.Port)
	for _, line := range strings.Split(string(table), "\n") {
		fields := strings.Fields(line)
		if len(fields) <= 9 || fields[3] != "0A" || fields[1] != address {
			continue
		}
		if listener != "" {
			return errWhisperWorkerChanged
		}
		listener = "socket:[" + fields[9] + "]"
	}
	files, err := os.ReadDir(filepath.Join(base, "fd"))
	if err != nil {
		return err
	}
	for _, file := range files {
		target, _ := os.Readlink(filepath.Join(base, "fd", file.Name()))
		if listener != "" && target == listener {
			return nil
		}
	}
	return errWhisperWorkerChanged
}
