//go:build !linux

package fswatch

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Non-Linux targets use a bounded metadata backstop. This keeps the package
// portable where the platform-native event APIs differ; the production Linux
// path uses inotify and the five-minute code-facts audit remains the final
// missed-event backstop on every platform.
type Watcher struct {
	roots    []string
	interval time.Duration
	events   chan struct{}
	done     chan struct{}
	once     sync.Once
	wg       sync.WaitGroup
	mu       sync.Mutex
	fullScan bool
}

func New(roots []string) (*Watcher, error) {
	return newWithInterval(roots, 5*time.Minute)
}

// newWithInterval exists for deterministic package tests. Production callers
// use New, whose metadata backstop is deliberately no faster than the
// five-minute repository audit.
func newWithInterval(roots []string, interval time.Duration) (*Watcher, error) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	w := &Watcher{roots: append([]string(nil), roots...), interval: interval, events: make(chan struct{}, 1), done: make(chan struct{})}
	w.wg.Add(1)
	go w.loop()
	return w, nil
}

func (w *Watcher) Events() <-chan struct{} { return w.events }

// DrainChanges asks callers to reconcile the full manifest. Portable targets
// use a bounded metadata fingerprint instead of path-level OS events.
func (w *Watcher) DrainChanges() ([]string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	fullScan := w.fullScan
	w.fullScan = false
	return nil, fullScan
}

func (w *Watcher) RequestFullScan() {
	w.mu.Lock()
	w.fullScan = true
	w.mu.Unlock()
	select {
	case w.events <- struct{}{}:
	default:
	}
}

// RequestRefresh wakes the index loop to continue already discovered work
// without turning that continuation into another whole-repository scan.
func (w *Watcher) RequestRefresh() {
	select {
	case w.events <- struct{}{}:
	default:
	}
}

func (w *Watcher) loop() {
	defer w.wg.Done()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	var previous string
	for {
		select {
		case <-w.done:
			return
		case <-ticker.C:
			current := metadataFingerprint(w.roots)
			if previous != "" && current != previous {
				w.mu.Lock()
				w.fullScan = true
				w.mu.Unlock()
				select {
				case w.events <- struct{}{}:
				default:
				}
			}
			previous = current
		}
	}
}

func metadataFingerprint(roots []string) string {
	var latest time.Time
	var count int
	for _, root := range roots {
		root = filepath.Clean(root)
		base := filepath.Dir(root)
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err == nil && info != nil && path != root && Ignored(relativeTo(base, path)) {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if err == nil && info != nil {
				count++
				if info.ModTime().After(latest) {
					latest = info.ModTime()
				}
			}
			return nil
		})
	}
	return latest.UTC().Format(time.RFC3339Nano) + ":" + strconv.Itoa(count)
}

func relativeTo(base, path string) string {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return path
	}
	return rel
}

func (w *Watcher) Close() error {
	if w == nil {
		return nil
	}
	w.once.Do(func() {
		close(w.done)
		w.wg.Wait()
		close(w.events)
	})
	return nil
}
