package session

import (
	"context"
	"testing"
	"time"

	"web-console/internal/backend"
	"web-console/internal/pty"
	"web-console/internal/ptyfake"
)

func TestEmptyAttachmentCannotBecomeLive(t *testing.T) {
	for _, attach := range []TmuxAttachFunc{nil, func(string) (pty.PTY, error) { return nil, nil }} {
		if _, err := attach.open("pane"); err == nil {
			t.Fatal("accepted an empty attachment")
		}
	}
}

func TestArchiveAndDeleteRejectLateAttach(t *testing.T) {
	for _, action := range []string{"archive", "delete"} {
		t.Run(action, func(t *testing.T) {
			old := ptyfake.NewFakePTYWithOutput()
			next := ptyfake.NewFakePTYWithOutput()
			defer next.Close()
			entered, release := make(chan struct{}), make(chan struct{})
			mgr := NewManagerWithFactory(func(pty.LaunchSpec) (pty.PTY, error) { return old, nil })
			defer mgr.Shutdown()
			mgr.tmuxAttachFunc = func(string) (pty.PTY, error) { close(entered); <-release; return &next.FakePTY, nil }
			ctx := context.Background()
			pane, err := mgr.Create(ctx, "/bin/bash", 80, 24, backend.Persistent, nil)
			if err != nil {
				t.Fatal(err)
			}
			old.OutW.Close()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				close(release)
				t.Fatal("reader never attempted to attach")
			}
			if action == "archive" {
				err = mgr.Archive(ctx, pane.ID)
			} else {
				err = mgr.Delete(ctx, pane.ID)
			}
			close(release)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-pane.Done():
			case <-time.After(2 * time.Second):
				t.Fatal("reader remained attached after intentional close")
			}
			if pane.currentPTY() != old || !next.Closed {
				t.Fatal("late attachment replaced the terminated client or leaked")
			}
		})
	}
}
