package whispercpu

import (
	"os"
	"testing"
)

func TestEnvironmentAloneCannotOpenWorker(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs an unprivileged host")
	}
	t.Setenv("WHISPER_ISOLATED_CPU", "1")
	_, err := RunCPU(t.Context(), "small-model", func(CPUWorker) (any, error) {
		t.Fatal("ran callback outside the isolated namespace")
		return nil, nil
	})
	if err == nil {
		t.Fatal("unverified namespace accepted")
	}
}

func TestUnknownModelDoesNotLoadOrDownload(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := installedCPU(t.Context(), "unknown-model"); err == nil {
		t.Fatal("unknown artifact accepted")
	}
}
