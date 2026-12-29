package fsx

import (
	"fmt"
	"io"
	"os"
)

// OpenBoundedRegular opens a nonempty regular file without accepting a
// final symlink or a different file substituted between Lstat and Open.
// Callers also limit the read in case the file grows after opening.
func OpenBoundedRegular(path string, limit int64) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > limit {
		return nil, fmt.Errorf("%s must be a nonempty regular file of at most %d bytes", path, limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		_ = f.Close()
		return nil, fmt.Errorf("%s changed while opening", path)
	}
	return f, nil
}

// ReadBoundedRegular also enforces the limit if the file grows during the read.
func ReadBoundedRegular(path string, limit int64) ([]byte, error) {
	f, err := OpenBoundedRegular(path, limit)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || int64(len(data)) > limit {
		return nil, fmt.Errorf("%s changed size during read", path)
	}
	return data, nil
}
