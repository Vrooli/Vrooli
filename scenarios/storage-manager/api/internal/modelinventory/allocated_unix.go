//go:build unix

package modelinventory

import (
	"fmt"
	"io/fs"
	"math"
	"syscall"
)

func allocated(info fs.FileInfo) (fileIdentity, int64, error) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileIdentity{}, 0, fmt.Errorf("%s has no filesystem allocation metadata", info.Name())
	}
	if stat.Blocks < 0 || stat.Blocks > math.MaxInt64/512 {
		return fileIdentity{}, 0, fmt.Errorf("%s has an invalid allocated-block count", info.Name())
	}
	return fileIdentity{device: uint64(stat.Dev), inode: uint64(stat.Ino)}, int64(stat.Blocks) * 512, nil
}
