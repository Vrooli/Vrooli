// Package fakecomputer is a small computer for tests: a control plane that
// remembers, a site that is silent, and a person who asks.
package fakecomputer

import (
	"cmp"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

// Recorder takes every change and only writes it down.
type Recorder struct {
	mu     sync.Mutex
	Done   []string
	FailOn string
}

func (e *Recorder) call(kind, name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Done = append(e.Done, kind+":"+name)
	if e.FailOn == kind+":"+name {
		return context.Canceled
	}
	return nil
}

// With changes the fields while something may be at work.
func (e *Recorder) With(change func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	change()
}

func (e *Recorder) Calls() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.Done...)
}

func (e *Recorder) InstallTool(_ context.Context, name string, _ bool) error {
	return e.call("tool", name)
}

func (e *Recorder) ApplySafeguard(_ context.Context, name string, _ bool) error {
	return e.call("safeguard", name)
}

func (e *Recorder) ClearMode(_ context.Context, name string) error {
	return e.call("clear", name)
}

func (e *Recorder) SetMode(_ context.Context, name string, mode operatorstate.Mode) error {
	return e.call(string(mode), name)
}

func (e *Recorder) RestartApp(_ context.Context, name string) error {
	return e.call("restart", name)
}

func (e *Recorder) ChangePackage(_ context.Context, wish appinstall.Wish, _ string) error {
	return e.call(string(wish.Action), wish.App)
}

func (e *Recorder) GiveRoom(_ context.Context, name string) error {
	return e.call("room", name)
}

func (e *Recorder) SetRoom(_ context.Context, name, kind string) error {
	return e.call("room "+kind, name)
}

func (e *Recorder) SetEngine(_ context.Context, name string, _ bool) error {
	return e.call("resource", name)
}

func (e *Recorder) RemoveEngine(_ context.Context, name string) error {
	return e.call("remove part", name)
}

func (e *Recorder) TidyHouse(context.Context) error { return e.call("tidy", "house") }

func (e *Recorder) KeepMine(_ context.Context, name, release string) error {
	return e.call("keep "+release, name)
}

func (e *Recorder) SetRule(_ context.Context, name, value string) error {
	return e.call("rule "+value, name)
}

// Door is a control plane that remembers. It answers from the same state it
// changes, as the real one does.
type Door struct {
	Recorder
	Modes map[string]operatorstate.Mode
	// engine is how the one shared part is. Empty: it runs.
	engine controlplane.State
}

func (d *Door) Apps(context.Context) ([]controlplane.App, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var apps []controlplane.App
	for id, mode := range d.Modes {
		state := controlplane.StateRunning
		if mode == operatorstate.ModePutAway {
			state = controlplane.StateOff
		}
		apps = append(apps, controlplane.App{ID: id, Mode: mode, State: state})
	}
	return apps, nil
}

func (d *Door) Engines(context.Context) ([]controlplane.Engine, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return []controlplane.Engine{{ID: "postgres", Name: "Records", Job: "store", State: cmp.Or(d.engine, controlplane.StateRunning), ObservedAt: time.Now()}}, nil
}

func (d *Door) SetEngine(_ context.Context, engine string, _ bool) error {
	if err := d.call("resource", engine); err != nil {
		return errors.New("Records did not start: its port is taken")
	}
	return nil
}

func (d *Door) Becomes(engine controlplane.State) {
	d.With(func() { d.engine = engine })
}

func (d *Door) Wake(_ context.Context, id string) (controlplane.Woken, error) {
	return controlplane.Woken{App: id, State: controlplane.StateRunning, URL: "http://127.0.0.1:1"}, nil
}

func (d *Door) SetMode(_ context.Context, app string, mode operatorstate.Mode) error {
	if err := d.call(string(mode), app); err != nil {
		return errors.New("it did not answer in time")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Modes[app] = mode
	return nil
}

func (d *Door) ClearMode(_ context.Context, app string) error {
	if err := d.call("clear", app); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.Modes, app)
	return nil
}
