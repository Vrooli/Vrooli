package server

import (
	"os"
	"testing"
	"time"

	"github.com/vrooli/api-core/parentlifetime"
)

func TestDesktopParentCloseUsesExistingShutdownPath(t *testing.T) {
	t.Setenv(parentlifetime.Env, parentlifetime.Pipe)
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	cfg := withDefaults(Config{signalChan: make(chan os.Signal, 1)})
	if done, err := desktopLifetime(cfg, false, in); done != nil || err != nil {
		t.Fatal("ordinary server bound to desktop supervisor")
	}
	cfg.parentDone, err = desktopLifetime(cfg, true, in)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- waitForShutdown(cfg, nil) }()
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("app did not receive a graceful shutdown")
	}
}
