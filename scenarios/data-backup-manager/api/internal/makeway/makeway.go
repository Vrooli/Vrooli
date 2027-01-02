// Package makeway puts backups before everything else that reads their disks.
//
// One disk can hold several destinations, so work is counted per disk. A backup
// never waits here. What reads in the background, such as a verification or a
// measurement, runs under a context that ends when a backup takes the disk or the
// app has to stop, and is tried again when the disk is free. It keeps nothing of what it had read:
// stopping a process half-way and waking it later does not work everywhere, and
// a process nobody remembers to wake would hold the disk's locks for good.
package makeway

import (
	"context"
	"errors"
	"sync"
)

var (
	// ErrGaveWay is the cause of a context that ended for a backup.
	ErrGaveWay = errors.New("stopped because a backup needed the disk")
	// ErrStopping is the cause of a context that ended because the app has to stop.
	ErrStopping = errors.New("stopped because Data Backup Manager restarts")
)

// Disks knows which disks backups use now. For a nil *Disks there are none.
type Disks struct {
	mu    sync.Mutex
	disks map[string]*disk
	// paused counts who wants no background work on any disk.
	paused int
}

type disk struct {
	backups    int
	free       chan struct{} // Closed when the last backup is over.
	background map[*context.CancelCauseFunc]struct{}
}

func New() *Disks { return &Disks{disks: map[string]*disk{}} }

func (d *Disks) at(key string) *disk {
	found := d.disks[key]
	if found == nil {
		found = &disk{background: map[*context.CancelCauseFunc]struct{}{}}
		d.disks[key] = found
	}
	return found
}

func (d *Disks) forget(key string) {
	if found := d.disks[key]; found != nil && found.backups == 0 && len(found.background) == 0 {
		delete(d.disks, key)
	}
}

// Backup takes these disks until release is called and ends the background work
// on them.
func (d *Disks) Backup(keys ...string) (release func()) {
	if d == nil {
		return func() {}
	}
	unique := map[string]struct{}{}
	for _, key := range keys {
		unique[key] = struct{}{}
	}
	d.mu.Lock()
	for key := range unique {
		found := d.at(key)
		if found.backups == 0 {
			found.free = make(chan struct{})
		}
		found.backups++
		for end := range found.background {
			(*end)(ErrGaveWay)
		}
	}
	d.mu.Unlock()
	return sync.OnceFunc(func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		for key := range unique {
			found := d.at(key)
			found.backups--
			if found.backups == 0 {
				close(found.free)
			}
			d.forget(key)
		}
	})
}

// Pause ends the background work on all disks, and no more begins until resume is
// called. The app calls it before it stops, so that a restart never waits for
// reading that is repeated anyway.
func (d *Disks) Pause() (resume func()) {
	if d == nil {
		return func() {}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.paused++
	for _, found := range d.disks {
		for end := range found.background {
			(*end)(ErrStopping)
		}
	}
	return sync.OnceFunc(func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.paused--
	})
}

// InBackup reports whether a backup has the disk now.
func (d *Disks) InBackup(key string) bool { return d.taken(key) != nil }

// taken returns a channel that is closed when the backups that have the disk
// now are over, or nil when there are none.
func (d *Disks) taken(key string) <-chan struct{} {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if found := d.disks[key]; found != nil && found.backups > 0 {
		return found.free
	}
	return nil
}

// Wait returns when no backup has the disk, or with ctx's error.
func (d *Disks) Wait(ctx context.Context, key string) error {
	for ctx.Err() == nil {
		free := d.taken(key)
		if free == nil {
			return nil
		}
		select {
		case <-free:
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}

// Background returns the context for work that reads the disk. It ends with
// ErrGaveWay as its cause when a backup takes the disk, with ErrStopping when the
// app has to stop, and has ended already when that is so now. The caller calls end when the work is over.
func (d *Disks) Background(ctx context.Context, key string) (reading context.Context, end func()) {
	reading, cancel := context.WithCancelCause(ctx)
	if d == nil {
		return reading, func() { cancel(nil) }
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	found := d.at(key)
	found.background[&cancel] = struct{}{}
	switch {
	case found.backups > 0:
		cancel(ErrGaveWay)
	case d.paused > 0:
		cancel(ErrStopping)
	}
	return reading, func() {
		cancel(nil)
		d.mu.Lock()
		defer d.mu.Unlock()
		delete(found.background, &cancel)
		d.forget(key)
	}
}

// GaveWay reports whether ctx ended for a backup or a restart.
func GaveWay(ctx context.Context) bool {
	cause := context.Cause(ctx)
	return errors.Is(cause, ErrGaveWay) || errors.Is(cause, ErrStopping)
}
