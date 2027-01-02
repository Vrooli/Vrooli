package platform

import (
	"errors"
	"io"
	"math"
	"os"
)

var (
	ErrNotRegular = errors.New("expected an unchanged regular file")
	ErrSizeLimit  = errors.New("file exceeds its byte limit")
)

// ReadRegular refuses links and verifies the opened file is the one we
// checked. A positive limit also bounds reads if the file grows after Stat.
func ReadRegular(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	if limit > 0 && info.Size() > limit {
		return nil, ErrSizeLimit
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if current, err := f.Stat(); err != nil || !os.SameFile(info, current) {
		return nil, ErrNotRegular
	}
	if limit <= 0 || limit == math.MaxInt64 {
		return io.ReadAll(f)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, ErrSizeLimit
	}
	return data, err
}
