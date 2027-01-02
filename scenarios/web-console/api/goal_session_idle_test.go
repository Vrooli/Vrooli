//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"web-console/internal/backend"
	"web-console/internal/ptyfake"
	"web-console/internal/sessionstore"
	"web-console/session"
	"web-console/terminal"
)

func TestGoalOpenCodeSidebar(t *testing.T) {
	v := terminal.ScreenView{Cursor: terminal.CursorPos{X: 5, Y: 1}, Cells: make([][]terminal.Cell, 5)}
	for i, line := range []string{"  ┃", "  ┃" + strings.Repeat(" ", 134) + "Connect provider", "  ┃", "  ┃  Build · loop fixture", "  ╹" + strings.Repeat("▀", 130)} {
		v.Cells[i] = make([]terminal.Cell, 176)
		for j, r := range []rune(line) {
			v.Cells[i][j].Rune = r
		}
	}
	empty := func() bool { return goalEmptyComposer(v, sessionstore.AgentOpenCode) }
	if !empty() {
		t.Fatal("sidebar counted as a draft")
	}
	v.Cells[1][132].Rune = 'd'
	if empty() {
		t.Fatal("draft at right edge ignored")
	}
	v.Cells[1][132].Rune = ' '
	v.Cells[4][51].Rune = 'x'
	if empty() {
		t.Fatal("broken border treated as sidebar")
	}
}

func TestGoalOpenCodeRedraw(t *testing.T) {
	useIsolatedSessionState(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte("#!/bin/sh\necho opencode\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	p := ptyfake.NewFakePTYWithOutput()
	defer p.Close()
	s := newFakeTestServerWithFactory(ptyfake.Factory(p))
	s.sessions.SetActivityFactory(s.newActivityDetector)
	sess, err := s.sessions.Create(t.Context(), "", 112, 42, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sessions.Delete(t.Context(), sess.ID)
	s.sessionStore = sessionstore.NewInMemory()
	m := sessionstore.Metadata{ID: sess.ID, AgentType: sessionstore.AgentOpenCode, AgentSessionID: "thread", Backend: backend.Persistent, Status: sessionstore.StatusLive}
	if err := s.sessionStore.Save(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	s.opencodeWatcher = &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{{claimed: map[string]string{"thread": sess.ID}, client: &fakeOpenCodeClient{}}}}
	if _, err := p.OutW.Write([]byte("  ┃  ")); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(time.Second); ; {
		v, _ := sess.ScreenWithText(false)
		if v.Cursor.X == 5 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("no composer")
		}
		time.Sleep(time.Millisecond)
	}
	d := sess.ActivityDetector()
	d.OnHarnessState(session.ActivityIdle)
	d.OnFrame()
	o, err := s.goalObserve(t.Context(), sess.ID)
	if err != nil || !o.Idle {
		t.Fatalf("idle redraw blocked: %+v %v", o, err)
	}
	d.OnFrame()
	timer := time.AfterFunc(100*time.Millisecond, func() { d.OnHarnessState(session.ActivityWorking) })
	defer timer.Stop()
	o, err = s.goalObserve(t.Context(), sess.ID)
	if err != nil || o.Idle {
		t.Fatalf("working during redraw: %+v %v", o, err)
	}
}

func TestGoalOpenCodeFirstMobileRedraw(t *testing.T) {
	useIsolatedSessionState(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte("#!/bin/sh\necho opencode\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	p := ptyfake.NewFakePTYWithOutput()
	defer p.Close()
	s := newFakeTestServerWithFactory(ptyfake.Factory(p))
	s.sessions.SetActivityFactory(s.newActivityDetector)
	sess, err := s.sessions.Create(t.Context(), "", 44, 26, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.sessions.Delete(t.Context(), sess.ID)
	s.sessionStore = sessionstore.NewInMemory()
	m := sessionstore.Metadata{ID: sess.ID, AgentType: sessionstore.AgentOpenCode, Backend: backend.Persistent, Status: sessionstore.StatusLive}
	if err := s.sessionStore.Save(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	// The 44-column welcome screen clips the sample before its closing quote.
	if _, err := p.OutW.Write([]byte("  ┃  \x1b[38;2;128;128;128mAsk anything… \"What is the tech sta\x1b[0m\r\x1b[5C")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); ; {
		v, _ := sess.ScreenWithText(false)
		if v.Cursor.X == 5 && v.Cells[0][5].Rune == 'A' {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("welcome screen missing")
		}
		time.Sleep(time.Millisecond)
	}
	sess.ActivityDetector().OnFrame()
	o, err := s.goalObserve(t.Context(), sess.ID)
	if err != nil || !o.WelcomePending || o.Idle {
		t.Fatalf("expected transient redraw: %+v %v", o, err)
	}
	o, err = waitGoalWelcome(t.Context(), sess.ID, o, s.goalObserve)
	if err != nil || !o.Idle || o.ThreadID != "" {
		t.Fatalf("first turn blocked: %+v %v", o, err)
	}
	sess.ActivityDetector().OnHarnessState(session.ActivityWorking)
	o, err = s.goalObserve(t.Context(), sess.ID)
	if err != nil || o.Idle || o.WelcomePending {
		t.Fatalf("active turn mistaken for redraw: %+v %v", o, err)
	}
}

func TestGoalStartHiddenWelcome(t *testing.T) {
	for _, changed := range []bool{false, true} {
		f := fixtureGoal(t)
		f.o = goalObservation{Binding: "chat/thread", Managed: true, OpenCode: true, WelcomePending: true}
		calls := 0
		f.observe = func(_ context.Context, _ string) (goalObservation, error) {
			calls++
			if calls == 2 {
				f.o.WelcomePending = false
				f.o.Idle = true
				if changed {
					f.o.InputRevision++
				}
			}
			return f.o, nil
		}
		_, err := f.process(t.Context(), "chat", goalRequest{Action: "start", Mode: "managed", Objective: "ship"}, false)
		if changed && (err == nil || len(f.sent) != 0) {
			t.Fatal("submitted after input changed")
		}
		if !changed && (err != nil || len(f.sent) != 1) {
			t.Fatalf("send count %d: %v", len(f.sent), err)
		}
	}
}

func TestGoalOpenCodeNarrowWelcomePreservesDraft(t *testing.T) {
	row := make([]terminal.Cell, 44)
	for i, r := range []rune("  ┃  Ask anything… \"What is the tech sta") {
		row[i].Rune = r
	}
	v := terminal.ScreenView{Cursor: terminal.CursorPos{X: 5}, Cells: [][]terminal.Cell{row}}
	if goalEmptyComposer(v, sessionstore.AgentOpenCode) {
		t.Fatal("unstyled draft treated as clipped hint")
	}
	row[5].SGR.Faint = true
	if !goalEmptyComposer(v, sessionstore.AgentOpenCode) {
		t.Fatal("clipped welcome hint rejected")
	}
	row[39].Rune = ' '
	if goalEmptyComposer(v, sessionstore.AgentOpenCode) {
		t.Fatal("incomplete draft before the inset treated as clipped hint")
	}
}
