//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecoveryInventoryDistinguishesMissingAndUnreadable(t *testing.T) {
	requireIsolatedTmux(t)
	// A unique short socket also isolates parallel runs of this exact test.
	dir, err := os.MkdirTemp("", "wci-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("WC_TMUX_SOCKET", filepath.Join(dir, "server.sock"))
	if ids, err := DiscoverTmuxSessions(); err != nil || len(ids) != 0 {
		t.Fatalf("absent server: %v, %v", ids, err)
	}
	if out, err := tmuxCmd("new-session", "-d", "-s", tmuxSessionPrefix+"survivor", "/bin/sh").CombinedOutput(); err != nil {
		t.Fatalf("create isolated server: %v %s", err, out)
	}
	t.Cleanup(func() { _ = tmuxCmd("kill-server").Run() })
	t.Run("client unavailable", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if _, err := DiscoverTmuxSessions(); err == nil {
			t.Fatal("unreadable live inventory reported as empty")
		}
	})
	ids, err := DiscoverTmuxSessions()
	if err != nil || len(ids) != 1 || ids[0] != "survivor" {
		t.Fatalf("survivor lost: %v, %v", ids, err)
	}

	refreshTmuxOptions("wc-survivor")
	if out, err := tmuxCmd("show-options", "-v", "-t", "wc-survivor", "set-titles-string").Output(); err != nil || string(out) != "#{pane_title}\n" {
		t.Fatalf("refresh: %q %v", out, err)
	}
	for _, args := range [][]string{
		{"new-session", "-d", "-s", "wc-exited", "/bin/sh"},
		{"set-option", "-t", "wc-exited", "remain-on-exit", "on"},
		{"send-keys", "-t", "wc-exited", "exit 7", "Enter"},
	} {
		if out, err := tmuxCmd(args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s %v", args, out, err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		out, err := tmuxCmd("display-message", "-p", "-t", "wc-exited", "#{pane_dead}").Output()
		if string(out) == "1\n" {
			break
		}
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("expected retained pane: %q %v", out, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	ids, err = DiscoverTmuxSessions()
	if err != nil || len(ids) != 1 || ids[0] != "survivor" {
		t.Errorf("recovery inventory: %v %v", ids, err)
	}
	if all, err := discoverHostTmuxSessions(context.Background()); err != nil || len(all) != 2 {
		t.Errorf("maintenance inventory: %v %v", all, err)
	}
	if client, err := tmuxAttach("wc-exited"); err == nil {
		client.Close()
		t.Error("attached to dead pane")
	}

	if err := tmuxCmd("kill-server").Run(); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		ids, err = DiscoverTmuxSessions()
		if err == nil && len(ids) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stopped server: %v %v", ids, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
