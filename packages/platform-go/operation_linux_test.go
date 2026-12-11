//go:build linux

package platform

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestProcessStatUnavailable(t *testing.T) {
	for name, err := range map[string]error{
		"missing proc entry":         os.ErrNotExist,
		"process exited during read": syscall.ESRCH,
	} {
		t.Run(name, func(t *testing.T) {
			if !processStatUnavailable(err) {
				t.Fatalf("process stat error %v should mean the process is gone", err)
			}
		})
	}
	if processStatUnavailable(errors.New("permission denied")) {
		t.Fatal("unrelated inspection errors must remain fatal")
	}
}
