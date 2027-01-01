package server

import (
	"io"
	"os"
	"strings"
	"sync"

	"video-studio/internal/library"
	"video-studio/internal/store"
)

// Players issue many range requests for one master. Hash the opened file once
// per revision, never a separate path that might resolve to a different file.
type streamChecks struct {
	mu    sync.Mutex
	files map[string]os.FileInfo
}

func (c *streamChecks) check(f *os.File, stat os.FileInfo, want string) error {
	if want == "" {
		return nil
	}
	c.mu.Lock()
	cached := c.files[want]
	c.mu.Unlock()
	if cached != nil && os.SameFile(cached, stat) && cached.ModTime().Equal(stat.ModTime()) && cached.Size() == stat.Size() {
		return nil
	}
	sum, _, err := library.HashReader(io.NewSectionReader(f, 0, stat.Size()))
	if err != nil {
		return err
	}
	if !strings.EqualFold(sum, want) {
		return store.ErrDifferentCut
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.files == nil || len(c.files) >= 128 {
		c.files = make(map[string]os.FileInfo)
	}
	c.files[want] = stat
	return nil
}
