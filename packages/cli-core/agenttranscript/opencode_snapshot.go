package agenttranscript

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// OpenCodeSnapshot compares a projection to the existing private cache in
// bounded chunks. An unrelated database write should not cause every session
// to be written and synced again. Callers serialize updates and retain their
// own commit policy (stable inode for tailers or atomic rename for imports).
type OpenCodeSnapshot struct {
	path, pattern string
	original      os.FileInfo
	old, stage    *os.File
	matched       int64
	buf           [64 * 1024]byte
	done          bool
}

// NewOpenCodeSnapshot requires a private parent directory. Always defer Close
// to discard a partial file on cancellation or a failed projection.
func NewOpenCodeSnapshot(path, pattern string) (*OpenCodeSnapshot, error) {
	w := &OpenCodeSnapshot{path: path, pattern: pattern}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return w, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("expected a regular OpenCode cache file")
	}
	w.original = st
	w.old, err = os.Open(path)
	if err != nil {
		return nil, err
	}
	return w, nil
}
func (w *OpenCodeSnapshot) materialize() error {
	f, err := os.CreateTemp(filepath.Dir(w.path), w.pattern)
	if err != nil {
		return err
	}
	w.stage = f
	if w.matched != 0 {
		_, err = io.CopyN(f, io.NewSectionReader(w.old, 0, w.matched), w.matched)
	}
	return err
}
func (w *OpenCodeSnapshot) Write(p []byte) (int, error) {
	if w.done {
		return 0, os.ErrClosed
	}
	n := 0
	for len(p) > 0 && w.stage == nil {
		chunk := min(len(p), len(w.buf))
		if w.old != nil && w.matched+int64(chunk) <= w.original.Size() {
			if _, err := w.old.ReadAt(w.buf[:chunk], w.matched); err != nil {
				return n, err
			}
			if bytes.Equal(p[:chunk], w.buf[:chunk]) {
				n += chunk
				w.matched += int64(chunk)
				p = p[chunk:]
				continue
			}
		}
		if err := w.materialize(); err != nil {
			return n, err
		}
	}
	if len(p) == 0 {
		return n, nil
	}
	count, err := w.stage.Write(p)
	return n + count, err
}

// Finish returns an empty path for unchanged bytes. A changed projection
// is synced and closed before the caller can publish it.
func (w *OpenCodeSnapshot) Finish() (string, int64, error) {
	if w.done {
		return "", 0, os.ErrClosed
	}
	w.done = true
	if w.stage == nil && (w.old == nil || w.matched != w.original.Size()) {
		if err := w.materialize(); err != nil {
			return "", 0, err
		}
	}
	if w.old != nil {
		if err := w.old.Close(); err != nil {
			return "", 0, err
		}
		w.old = nil
		now, err := os.Lstat(w.path)
		if err != nil || !os.SameFile(now, w.original) || now.Size() != w.original.Size() || !now.ModTime().Equal(w.original.ModTime()) {
			return "", 0, errors.New("OpenCode cache changed during projection")
		}
	} else if _, err := os.Lstat(w.path); !os.IsNotExist(err) {
		return "", 0, errors.New("OpenCode cache appeared during projection")
	}
	if w.stage == nil {
		return "", w.matched, nil
	}
	if err := w.stage.Sync(); err != nil {
		return "", 0, err
	}
	st, err := w.stage.Stat()
	if err != nil {
		return "", 0, err
	}
	if err := w.stage.Close(); err != nil {
		return "", 0, err
	}
	return w.stage.Name(), st.Size(), nil
}

func (w *OpenCodeSnapshot) Close() {
	w.done = true
	if w.old != nil {
		_ = w.old.Close()
		w.old = nil
	}
	if w.stage != nil {
		_ = w.stage.Close()
		_ = os.Remove(w.stage.Name())
		w.stage = nil
	}
}
