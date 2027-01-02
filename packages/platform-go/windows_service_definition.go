package platform

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// MatchWindowsTaskDefinition checks the retained definition against the
// rendered service before removal. Return the file identity so a later step
// can also detect a replacement with identical contents.
func MatchWindowsTaskDefinition(path, expected string) (os.FileInfo, error) {
	raw, info, err := readWindowsDefinition(path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) != strings.TrimSpace(expected) {
		return nil, ErrOperationIdentity
	}
	return info, nil
}

func readWindowsServiceTask(path string) (windowsTaskDefinition, error) {
	raw, _, err := readWindowsDefinition(path)
	if err != nil {
		return windowsTaskDefinition{}, err
	}
	return parseWindowsTaskDefinition(raw)
}

func readWindowsDefinition(path string) (string, os.FileInfo, error) {
	const max = 256 << 10
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return "", nil, ErrOperationIdentity
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", nil, err
	}
	if !strings.EqualFold(actual, path) {
		return "", nil, ErrOperationIdentity
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > max {
		return "", nil, ErrOperationIdentity
	}
	file, err := os.Open(path)
	if err != nil {
		return "", nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, info) {
		return "", nil, ErrOperationIdentity
	}
	raw, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil || int64(len(raw)) != info.Size() {
		return "", nil, ErrOperationIdentity
	}
	return string(raw), opened, nil
}
