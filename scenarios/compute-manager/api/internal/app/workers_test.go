package app

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func newPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestABrokenJobStartsAgainAndLeavesTheOthersAlone(t *testing.T) {
	var broken, steady atomic.Int32
	w := workers{again: time.Millisecond}
	w.add("broken", func(context.Context) { broken.Add(1); panic("oops") })
	w.add("failing", every("failing", time.Millisecond, nil, func(context.Context) error { steady.Add(1); return errors.New("not now") }))
	w.Start(t.Context())
	eventually(t, "both went round again", func() bool { return broken.Load() > 2 && steady.Load() > 2 })
	if err := w.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := steady.Load()
	time.Sleep(10 * time.Millisecond)
	if steady.Load() != after {
		t.Fatal("a job went on after the end")
	}
}

func TestStopSaysWhenAJobDoesNotEnd(t *testing.T) {
	running, release := make(chan struct{}), make(chan struct{})
	w := workers{}
	w.add("stuck", func(context.Context) { close(running); <-release })
	w.Start(t.Context())
	<-running
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if err := w.Stop(ctx); err == nil {
		t.Fatal("called a job that is still running ended")
	}
	close(release)
}

func TestARoundStartsWhenWoken(t *testing.T) {
	var rounds atomic.Int32
	woken := make(chan struct{})
	w := workers{}
	w.add("woken", every("woken", time.Hour, woken, func(context.Context) error { rounds.Add(1); return nil }))
	w.Start(t.Context())
	woken <- struct{}{}
	eventually(t, "a second round", func() bool { return rounds.Load() == 2 })
	if err := w.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
