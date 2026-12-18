// Package inputfile opens explicit Planner CLI inputs as finite regular files.
package inputfile

import (
	"fmt"
	"os"
	"path/filepath"
)

func Open(path string) (*os.File, int64, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, 0, err
	}
	dir, name := filepath.Split(resolved)
	if dir == "" {
		dir = "."
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, 0, err
	}
	defer root.Close()

	// A FIFO can block in open itself. Check before opening and use the
	// opened handle for the final type and size.
	info, err := root.Lstat(name)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, fmt.Errorf("choose a regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, 0, err
	}
	info, err = file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, 0, fmt.Errorf("choose a regular file")
	}
	return file, info.Size(), nil
}
