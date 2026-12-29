package system

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

// Match the largest placed candidate accepted by candidateartifact. Evidence
// and launch output have separate, much smaller budgets.
const maxValidationArtifactBytes int64 = 8 << 30

func validationSizeOK(n int64) bool { return n > 0 && n <= maxValidationArtifactBytes }

// Keep the checked handle through launch. Use its absolute name as the
// command too, so a bare filename cannot trigger a fresh PATH lookup.
func openValidationArtifact(name string) (*os.File, string, error) {
	path, err := filepath.Abs(name)
	if err != nil {
		return nil, "", err
	}
	if runtime.GOOS == "windows" && (len(filepath.VolumeName(path)) != 2 || !filepath.IsAbs(path) || !filepath.IsLocal(path[3:])) {
		return nil, "", errors.New("expected a drive-local candidate")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || !validationSizeOK(info.Size()) {
		return nil, "", errors.New("expected a nonempty regular file up to 8 GiB")
	}
	file, err := openValidationFile(path)
	if err != nil {
		return nil, "", err
	}
	same := func(current os.FileInfo) bool {
		return current.Mode().IsRegular() && current.Size() == info.Size() &&
			current.ModTime().Equal(info.ModTime()) && os.SameFile(info, current)
	}
	opened, err := file.Stat()
	if err != nil || !same(opened) {
		file.Close()
		return nil, "", errors.New("candidate changed while opening")
	}
	hash := sha256.New()
	count, err := io.Copy(hash, io.LimitReader(file, info.Size()+1))
	if err != nil {
		file.Close()
		return nil, "", err
	}
	current, err := os.Lstat(path)
	if err != nil || count != info.Size() || !same(current) {
		file.Close()
		return nil, "", errors.New("candidate changed during verification")
	}
	return file, fmt.Sprintf("sha256:%x", hash.Sum(nil)), nil
}

const maxSmokeLogBytes = 1 << 20

// Drain both process streams even on overflow. A truncated log cannot
// confirm that the expected AppImage smoke protocol completed.
type smokeLog struct {
	data      []byte
	truncated bool
}

func (s *smokeLog) Write(p []byte) (int, error) {
	n := min(len(p), maxSmokeLogBytes-len(s.data))
	s.data = append(s.data, p[:n]...)
	s.truncated = s.truncated || n < len(p)
	return len(p), nil
}

func (s *smokeLog) passed() bool {
	return !s.truncated && bytes.Contains(s.data, []byte("SMOKE_TEST_RESULT=passed"))
}
