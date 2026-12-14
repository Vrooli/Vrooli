package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"web-console/backends/opencode"
	"web-console/internal/sessionstore"
)

func TestDiscoverOpenCodeCaptureTargetsFindsBothMajors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("OPENCODE_DATA_DIR", home)
	arch := map[string]string{"amd64": "x64", "arm64": "arm64", "386": "ia32"}[runtime.GOARCH]
	if arch == "" {
		t.Skip("unsupported fixture architecture")
	}
	binary := "opencode"
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	write := func(version, packagePath string) {
		path := filepath.Join(home, "cli", version+"-"+runtime.GOOS+"-"+runtime.GOARCH, "node_modules", packagePath, "bin", binary)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("1.19.5", "opencode-"+runtime.GOOS+"-"+arch+"-baseline")
	write("2.3.2", "@opencode/cli-"+runtime.GOOS+"-"+arch+"-baseline")
	targets, _ := discoverOpenCodeCaptureTargets(context.Background())
	if len(targets) != 2 || targets[0].Major != 1 || targets[1].Major != 2 {
		t.Fatalf("targets = %#v", targets)
	}
	if targets[0].Version != "1.19.5" || targets[1].Version != "2.3.2" {
		t.Fatalf("versions = %#v", targets)
	}
}

func TestOpenCodeWatcherGroupRoutesBySession(t *testing.T) {
	srv, _, _ := newOpenCodeWatcherTest(t)
	ctx := context.Background()
	v1Client := &fakeOpenCodeClient{messages: map[string][]opencode.MessageWithParts{"ses_v1": {ocUser(10, "v1")}}}
	v2Client := &fakeOpenCodeClient{messages: map[string][]opencode.MessageWithParts{"ses_v2": {ocUser(20, "v2")}}}
	v1 := &OpenCodeWatcher{server: srv, claimed: map[string]string{"ses_v1": "pane_v1"}, client: v1Client, major: 1}
	v2 := &OpenCodeWatcher{server: srv, claimed: map[string]string{"ses_v2": "pane_v2"}, client: v2Client, major: 2, pendingPermission: map[string]string{"pane_v2": "req_2"}}
	group := &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{v1, v2}}

	messages, err := group.nativeClient().SessionMessages(ctx, "ses_v2")
	if err != nil || len(messages) != 1 {
		t.Fatalf("v2 messages = %#v, %v", messages, err)
	}
	if len(v2Client.messageCalls) != 1 || len(v1Client.messageCalls) != 0 {
		t.Fatalf("routing calls v1=%v v2=%v", v1Client.messageCalls, v2Client.messageCalls)
	}
	if err := group.ReplyPermission(ctx, "pane_v2", "once"); err != nil {
		t.Fatal(err)
	}
	if len(v2Client.replies) != 1 || v2Client.replies[0] != "req_2:once" {
		t.Fatalf("v2 replies = %#v", v2Client.replies)
	}
}

func TestVersionGreaterHandlesMultiDigitComponents(t *testing.T) {
	if !versionGreater("1.19.10", "1.19.9") {
		t.Fatal("1.19.10 should be greater than 1.19.9")
	}
	if versionGreater("1.19.9", "1.19.10") {
		t.Fatal("1.19.9 should not be greater than 1.19.10")
	}
}

func TestLoadExistingClaimsForClientOnlyClaimsServedSessions(t *testing.T) {
	srv, w, paneID := newOpenCodeWatcherTest(t)
	ctx := context.Background()
	if err := srv.sessionStore.UpdateAgentInfo(ctx, paneID, sessionstore.AgentInfo{AgentSessionID: "ses_v1"}); err != nil {
		t.Fatal(err)
	}
	if err := srv.sessionStore.Save(ctx, sessionstore.Metadata{ID: "pane_v2", AgentType: sessionstore.AgentOpenCode, AgentSessionID: "ses_v2", CWD: "/work", Created: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	client := &fakeOpenCodeClient{
		messages:      map[string][]opencode.MessageWithParts{"ses_v1": {ocUser(10, "v1")}},
		messageErrors: map[string]error{"ses_v2": errors.New("session not found")},
	}
	w.reconcileAll(ctx, client)
	if w.claimed["ses_v1"] != paneID {
		t.Fatalf("served session was not claimed: %#v", w.claimed)
	}
	if _, ok := w.claimed["ses_v2"]; ok {
		t.Fatalf("unserved session was claimed: %#v", w.claimed)
	}
}

func TestOpenCodeSessionMatchesResumedPane(t *testing.T) {
	now := time.Now().UTC()
	pane := sessionstore.Metadata{Created: now, CWD: "/work"}
	session := opencode.Session{Directory: "/work"}
	session.Time.Created = now.Add(-time.Hour).UnixMilli()
	session.Time.Updated = now.Add(time.Minute).UnixMilli()
	if !opencodeSessionMatchesPane(session, pane) {
		t.Fatal("a session resumed by the pane should match")
	}
	session.Time.Updated = now.Add(-time.Hour).UnixMilli()
	if opencodeSessionMatchesPane(session, pane) {
		t.Fatal("an old idle session must not match a fresh pane")
	}
}

func TestDiscoverOpenCodeCaptureTargetsIncludesUnmanagedMajor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell version fixture")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OPENCODE_DATA_DIR", home)
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("PATH", home)
	native := filepath.Join(home, "opencode")
	managed := filepath.Join(home, "cli", "stable", "1.19.5-"+runtime.GOOS+"-"+runtime.GOARCH, "node_modules", "opencode-host", "bin", "opencode")
	if err := os.MkdirAll(filepath.Dir(managed), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managed, []byte("#!/bin/sh\necho 1.19.5\n"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"2.3.2", "updating", "1.19.5"} {
		if err := os.WriteFile(native, []byte("#!/bin/sh\necho "+v+"\n"), 0755); err != nil {
			t.Fatal(err)
		}
		got, err := discoverOpenCodeCaptureTargets(context.Background())
		if (err != nil) != (v == "updating") {
			t.Fatalf("probe %s: %v", v, err)
		}
		if len(got) == 0 || got[0].Path != managed {
			t.Fatalf("managed capture missing: %+v", got)
		}
		if v == "2.3.2" && (len(got) != 2 || got[1].Path != native || got[1].Major != 2) {
			t.Fatalf("PATH capture missing: %+v", got)
		}
		if v == "1.19.5" && len(got) != 1 {
			t.Fatalf("duplicate capture: %+v", got)
		}
	}
}

func TestOpenCodeWatcherGroupHotInstallAndUpgrade(t *testing.T) {
	g := NewOpenCodeWatcherGroup(&Server{})
	scans := make(chan []openCodeCaptureTarget)
	g.discover = func(ctx context.Context) ([]openCodeCaptureTarget, error) {
		select {
		case targets := <-scans:
			return targets, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	starts := make(chan openCodeCaptureTarget, 8)
	exitFirst := make(chan struct{})
	g.spawn = func(ctx context.Context, path string, major int) (opencode.Server, func(), error) {
		select {
		case starts <- openCodeCaptureTarget{Path: path, Major: major}:
		case <-ctx.Done():
		}
		if path == "first" {
			select {
			case <-exitFirst:
			case <-ctx.Done():
			}
		} else {
			<-ctx.Done()
		}
		return opencode.Server{}, nil, errors.New("fixture exit")
	}
	g.Start()
	defer g.Stop()
	g.Start()
	scan := func(targets ...openCodeCaptureTarget) {
		t.Helper()
		select {
		case scans <- targets:
		case <-time.After(3 * time.Second):
			t.Fatal("scan stalled")
		}
		g.requestRefresh()
	}
	expect := func(want openCodeCaptureTarget) {
		t.Helper()
		select {
		case got := <-starts:
			if got != want {
				t.Fatalf("started %+v, want %+v", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("missing launch %+v", want)
		}
	}
	first := openCodeCaptureTarget{Path: "first", Major: 1}
	second := openCodeCaptureTarget{Path: "second", Major: 2}
	upgrade := openCodeCaptureTarget{Path: "upgrade", Major: 1}
	scan()
	scan(first)
	expect(first)
	reader := g.snapshot()[0]
	scan(first, second)
	expect(second)
	scan(second)
	scan(upgrade, second)
	scan(upgrade, second)
	if got := g.snapshot(); len(got) != 2 || got[0] != reader {
		t.Fatalf("readers replaced or duplicated: %v", got)
	}
	close(exitFirst)
	expect(upgrade)
	g.Stop() // Discovery is awaiting the next scan. Both readers must drain.
	if len(starts) != 0 {
		t.Fatal("unexpected extra launches")
	}
}

func TestOpenCodeCaptureRejectsRepointedExecutable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	dir := t.TempDir()
	binary := filepath.Join(dir, "opencode")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nif [ \"$1\" = --version ]; then echo 2.1.0; else touch served; fi\n"), 0700); err != nil {
		t.Fatal(err)
	}
	_, stop, err := startOpenCodeCapture(context.Background(), binary, dir, nil, 1)
	if stop != nil {
		stop()
	}
	if err == nil || err.Error() != "expected OpenCode 1, found 2" {
		t.Fatalf("wrong mismatch error: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "served")); !os.IsNotExist(err) {
		t.Fatal("launched wrong major")
	}
}

func TestOpenCodeWatcherGroupDisconnectedOwner(t *testing.T) {
	other := &fakeOpenCodeClient{}
	group := &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{
		{major: 1, claimed: map[string]string{"ses_owned": "pane"}},
		{major: 2, client: other},
	}}
	client := group.nativeClient()
	if _, err := client.SessionMessages(context.Background(), "ses_owned"); err == nil || len(other.messageCalls) > 0 {
		t.Fatal("read fell through to another store")
	}
	if err := client.AbortSession(context.Background(), "ses_owned"); err == nil {
		t.Fatal("abort fell through to another store")
	}
	if err := client.RevertMessage(context.Background(), "ses_owned", "msg", ""); err == nil {
		t.Fatal("rewind fell through to another store")
	}
}

func TestDesktopOpenCodeInventoryTracksDiscovery(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	s := &Server{}
	g := NewOpenCodeWatcherGroup(s)
	s.opencodeWatcher = g
	if s.installedOpenCodeMajors() != nil {
		t.Fatal("premature empty inventory")
	}
	g.captures = []*OpenCodeWatcher{{major: 1}, {major: 2}}
	g.refreshTargets([]openCodeCaptureTarget{{Path: "active", Major: 2}}, true)
	got := s.installedOpenCodeMajors()
	if got[1] || !got[2] {
		t.Fatal(got)
	}
	g.requestRefresh()
	if s.installedOpenCodeMajors() != nil {
		t.Fatal("install kept a stale version list")
	}
	g.refreshTargets(nil, true)
	if s.installedOpenCodeMajors() != nil {
		t.Fatal("in-flight scan restored an obsolete list")
	}
	<-g.refresh
	g.refreshTargets(nil, false)
	if s.installedOpenCodeMajors() != nil {
		t.Fatal("probe failure ruled out installation")
	}
	g.refreshTargets(nil, true)
	if got := s.installedOpenCodeMajors(); got == nil || len(got) != 0 {
		t.Fatal(got)
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "false")
	if s.installedOpenCodeMajors() != nil {
		t.Fatal("desktop snapshot applied to terminal launch")
	}
}
