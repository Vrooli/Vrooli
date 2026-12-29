package windowsguest

import (
	"fmt"
	"io"
	"os"
)

func lstatRegular(path string, max int64) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("file must be a regular file (links and reparse points are refused)")
	}
	if info.Size() <= 0 || info.Size() > max {
		return nil, fmt.Errorf("file size %d is outside the allowed bound", info.Size())
	}
	return info, nil
}

func readRegular(path string, max int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open file: %w", err)
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	if int64(len(raw)) > max {
		return nil, fmt.Errorf("file exceeds the allowed bound")
	}
	return raw, nil
}
